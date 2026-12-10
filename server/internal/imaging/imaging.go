// Package imaging lee metadatos EXIF y genera miniaturas JPEG y WebP en Go puro,
// sin CGO. Es la pieza que usan los workers de ingesta para preparar una foto antes
// de registrarla en el historial del pin.
package imaging

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"strings"
	"time"

	nativewebp "github.com/HugoSmits86/nativewebp"
	"github.com/rwcarlsen/goexif/exif"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registra el decodificador WebP en image

	_ "image/gif"
	_ "image/png"
)

// DefaultJPEGQuality es la calidad usada al codificar la miniatura JPEG.
const DefaultJPEGQuality = 85

// Errores de dominio del paquete.
var (
	// ErrUnsupportedFormat indica que los bytes no son una imagen reconocible.
	ErrUnsupportedFormat = errors.New("formato de imagen no soportado")
	// ErrTooManyPixels indica que la imagen supera el límite configurado.
	ErrTooManyPixels = errors.New("la imagen supera el máximo de megapíxeles permitido")
)

// Info reúne los metadatos que se conservan de una foto.
type Info struct {
	Width       int
	Height      int
	Orientation int       // 1..8 según EXIF; 1 si no hay dato o no es válido
	CapturedAt  time.Time // cero si la imagen no trae fecha EXIF
	Latitude    *float64
	Longitude   *float64
	EXIF        map[string]any
}

// Thumbnails contiene las dos representaciones de la miniatura ya codificadas.
// La miniatura se genera siempre con la orientación EXIF aplicada (imagen ya
// "enderezada"), así que Width y Height son las dimensiones visibles correctas.
type Thumbnails struct {
	JPEG   []byte
	WebP   []byte
	Width  int
	Height int
}

// Result es el producto completo del procesamiento de una imagen.
type Result struct {
	Info  Info
	Thumb Thumbnails
}

// ProcessFile abre el archivo y delega en Process.
func ProcessFile(path string, maxSize, maxMegapixels int) (*Result, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("abriendo la imagen: %w", err)
	}
	defer f.Close()
	return Process(f, maxSize, maxMegapixels)
}

// Process decodifica la imagen de r, valida el límite de megapíxeles, lee el EXIF y
// genera las miniaturas JPEG y WebP con el lado mayor acotado a maxSize (nunca se
// amplía una imagen más pequeña). maxSize se mide sobre la imagen ya orientada.
//
// r debe ser un io.ReadSeeker (un *os.File o un *bytes.Reader lo son) porque el EXIF
// se lee antes y después se rebobina para decodificar los píxeles.
func Process(r io.ReadSeeker, maxSize, maxMegapixels int) (*Result, error) {
	if maxSize < 1 {
		return nil, errors.New("el tamaño máximo de miniatura debe ser positivo")
	}
	if maxMegapixels < 1 {
		return nil, errors.New("el límite de megapíxeles debe ser positivo")
	}

	if err := rewind(r); err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(r)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupportedFormat, err)
	}
	if cfg.Width < 1 || cfg.Height < 1 {
		return nil, fmt.Errorf("%w: dimensiones %dx%d", ErrUnsupportedFormat, cfg.Width, cfg.Height)
	}
	if int64(cfg.Width)*int64(cfg.Height) > int64(maxMegapixels)*1_000_000 {
		return nil, fmt.Errorf("%w: %dx%d", ErrTooManyPixels, cfg.Width, cfg.Height)
	}

	if err := rewind(r); err != nil {
		return nil, err
	}
	info := readEXIF(r)
	info.Width = cfg.Width
	info.Height = cfg.Height
	if info.Orientation < 1 || info.Orientation > 8 {
		info.Orientation = 1
	}

	if err := rewind(r); err != nil {
		return nil, err
	}
	src, _, err := image.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupportedFormat, err)
	}

	uprightW, uprightH := orientedSize(src.Bounds().Dx(), src.Bounds().Dy(), info.Orientation)
	scale := 1.0
	if longest := max(uprightW, uprightH); longest > maxSize {
		scale = float64(maxSize) / float64(longest)
	}
	tw := max(1, int(round(float64(uprightW)*scale)))
	th := max(1, int(round(float64(uprightH)*scale)))

	// Se escala primero en la orientación original (barato y de calidad) y se
	// aplica la orientación EXIF sobre la miniatura ya pequeña.
	scaledW := tw
	scaledH := th
	if isQuarterTurn(info.Orientation) {
		scaledW, scaledH = th, tw
	}
	scaled := image.NewRGBA(image.Rect(0, 0, scaledW, scaledH))
	draw.CatmullRom.Scale(scaled, scaled.Bounds(), src, src.Bounds(), draw.Src, nil)

	upright := applyOrientation(scaled, info.Orientation)
	finalW, finalH := upright.Bounds().Dx(), upright.Bounds().Dy()

	var jpegBuf bytes.Buffer
	if err := jpeg.Encode(&jpegBuf, upright, &jpeg.Options{Quality: DefaultJPEGQuality}); err != nil {
		return nil, fmt.Errorf("codificando la miniatura JPEG: %w", err)
	}
	var webpBuf bytes.Buffer
	if err := nativewebp.Encode(&webpBuf, upright, nil); err != nil {
		return nil, fmt.Errorf("codificando la miniatura WebP: %w", err)
	}

	return &Result{
		Info: info,
		Thumb: Thumbnails{
			JPEG: jpegBuf.Bytes(), WebP: webpBuf.Bytes(), Width: finalW, Height: finalH,
		},
	}, nil
}

func rewind(r io.ReadSeeker) error {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("rebobinando la imagen: %w", err)
	}
	return nil
}

// readEXIF intenta leer los metadatos; una imagen sin EXIF o con un bloque dañado no
// es un error: simplemente se devuelve la información básica.
func readEXIF(r io.ReadSeeker) Info {
	info := Info{Orientation: 1, EXIF: map[string]any{}}
	x, err := exif.Decode(r)
	if err != nil {
		return info
	}
	if orientation, err := x.Get(exif.Orientation); err == nil {
		if v, err := orientation.Int(0); err == nil && v >= 1 && v <= 8 {
			info.Orientation = v
			info.EXIF["orientation"] = v
		}
	}
	if t, ok := exifTime(x); ok {
		info.CapturedAt = t
		info.EXIF["captured_at"] = t.Format(time.RFC3339)
	}
	if lat, lon, err := x.LatLong(); err == nil {
		info.Latitude = &lat
		info.Longitude = &lon
		info.EXIF["latitude"] = lat
		info.EXIF["longitude"] = lon
	}
	for name, field := range map[exif.FieldName]string{
		exif.Make:  "make",
		exif.Model: "model",
	} {
		if tag, err := x.Get(name); err == nil {
			if s, err := tag.StringVal(); err == nil && s != "" {
				info.EXIF[field] = s
			}
		}
	}
	return info
}

func isQuarterTurn(orientation int) bool {
	return orientation >= 5 && orientation <= 8
}

// exifTime lee la fecha EXIF como hora de pared. El estándar EXIF no incluye zona
// horaria, así que se interpreta en UTC para que el valor almacenado no dependa de la
// configuración regional del servidor.
func exifTime(x *exif.Exif) (time.Time, bool) {
	for _, name := range []exif.FieldName{exif.DateTimeOriginal, exif.DateTime} {
		tag, err := x.Get(name)
		if err != nil {
			continue
		}
		s, err := tag.StringVal()
		if err != nil {
			continue
		}
		s = strings.TrimRight(s, "\x00")
		if t, err := time.ParseInLocation("2006:01:02 15:04:05", s, time.UTC); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// orientedSize devuelve las dimensiones visibles después de aplicar la orientación.
func orientedSize(w, h, orientation int) (int, int) {
	if isQuarterTurn(orientation) {
		return h, w
	}
	return w, h
}

// applyOrientation produce una imagen "enderezada" según el valor EXIF 1..8.
//
//	1: sin cambio            2: espejo horizontal
//	3: giro 180°             4: espejo vertical
//	5: espejo + giro 90° CW  6: giro 90° CW
//	7: espejo + giro 270° CW 8: giro 270° CW
func applyOrientation(src image.Image, orientation int) image.Image {
	if orientation <= 1 || orientation > 8 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := w, h
	if isQuarterTurn(orientation) {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			var sx, sy int
			switch orientation {
			case 2:
				sx, sy = w-1-x, y
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sx, sy = x, h-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			dst.Set(x, y, src.At(src.Bounds().Min.X+sx, src.Bounds().Min.Y+sy))
		}
	}
	return dst
}

func round(v float64) float64 {
	if v < 0 {
		return float64(int(v - 0.5))
	}
	return float64(int(v + 0.5))
}
