package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"golang.org/x/image/webp"
)

// decodeWebP decodifica una miniatura WebP con el decodificador de x/image.
func decodeWebP(data []byte) (image.Image, error) {
	return webp.Decode(bytes.NewReader(data))
}

// gradient crea una imagen sintética con un degradado y una marca de color.
func gradient(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{
				R: uint8(255 * x / max(1, w-1)),
				G: uint8(255 * y / max(1, h-1)),
				B: 96,
				A: 255,
			})
		}
	}
	return img
}

func pngBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("codificando PNG sintético: %v", err)
	}
	return buf.Bytes()
}

// jpegWithEXIF codifica img como JPEG y le inyecta un bloque APP1 EXIF con la
// orientación indicada y, opcionalmente, la fecha 0x0132 (DateTime).
func jpegWithEXIF(t *testing.T, img image.Image, orientation uint16, dateTime string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("codificando JPEG sintético: %v", err)
	}
	raw := buf.Bytes()
	if len(raw) < 2 || raw[0] != 0xFF || raw[1] != 0xD8 {
		t.Fatalf("el JPEG sintético no empieza con SOI")
	}

	tiff := buildTIFF(orientation, dateTime)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	segment := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(segment[2:4], uint16(len(payload)+2))

	out := make([]byte, 0, len(raw)+len(segment)+len(payload))
	out = append(out, raw[:2]...)
	out = append(out, segment...)
	out = append(out, payload...)
	out = append(out, raw[2:]...)
	return out
}

// buildTIFF arma un TIFF little-endian con IFD0 que contiene Orientation y,
// si dateTime no está vacío, DateTime (string ASCII de 20 bytes).
func buildTIFF(orientation uint16, dateTime string) []byte {
	entries := 1
	if dateTime != "" {
		entries = 2
	}
	const ifdOffset = 8
	ifdSize := 2 + entries*12 + 4
	extraOffset := uint32(ifdOffset + ifdSize)

	buf := make([]byte, 0, int(extraOffset)+32)
	buf = append(buf, 'I', 'I', 0x2A, 0x00)
	buf = binary.LittleEndian.AppendUint32(buf, ifdOffset)
	buf = binary.LittleEndian.AppendUint16(buf, uint16(entries))

	// Entrada Orientation (0x0112): SHORT (3), count 1, valor en los 4 bytes.
	buf = binary.LittleEndian.AppendUint16(buf, 0x0112)
	buf = binary.LittleEndian.AppendUint16(buf, 3)
	buf = binary.LittleEndian.AppendUint32(buf, 1)
	buf = binary.LittleEndian.AppendUint16(buf, orientation)
	buf = append(buf, 0, 0)

	if dateTime != "" {
		buf = binary.LittleEndian.AppendUint16(buf, 0x0132) // DateTime
		buf = binary.LittleEndian.AppendUint16(buf, 2)      // ASCII
		buf = binary.LittleEndian.AppendUint32(buf, 20)
		buf = binary.LittleEndian.AppendUint32(buf, extraOffset)
	}
	buf = binary.LittleEndian.AppendUint32(buf, 0) // siguiente IFD

	if dateTime != "" {
		value := append([]byte(dateTime), 0)
		for len(value) < 20 {
			value = append(value, 0)
		}
		buf = append(buf, value[:20]...)
	}
	return buf
}

func TestProcessGeneratesDecodableThumbnails(t *testing.T) {
	src := pngBytes(t, gradient(800, 600))
	res, err := Process(bytes.NewReader(src), 200, 60)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if res.Info.Width != 800 || res.Info.Height != 600 {
		t.Fatalf("dimensiones de origen = %dx%d", res.Info.Width, res.Info.Height)
	}
	if res.Thumb.Width != 200 || res.Thumb.Height != 150 {
		t.Fatalf("miniatura = %dx%d, se esperaba 200x150", res.Thumb.Width, res.Thumb.Height)
	}

	// La miniatura JPEG debe decodificarse y conservar el tamaño.
	jimg, err := jpeg.Decode(bytes.NewReader(res.Thumb.JPEG))
	if err != nil {
		t.Fatalf("la miniatura JPEG no decodifica: %v", err)
	}
	if jimg.Bounds().Dx() != 200 || jimg.Bounds().Dy() != 150 {
		t.Fatalf("JPEG decodificado = %v", jimg.Bounds())
	}

	// La miniatura WebP debe decodificarse con el decodificador de x/image.
	wimg, err := decodeWebP(res.Thumb.WebP)
	if err != nil {
		t.Fatalf("la miniatura WebP no decodifica: %v", err)
	}
	if wimg.Bounds().Dx() != 200 || wimg.Bounds().Dy() != 150 {
		t.Fatalf("WebP decodificado = %v", wimg.Bounds())
	}
}

func TestProcessDoesNotUpscale(t *testing.T) {
	src := pngBytes(t, gradient(100, 80))
	res, err := Process(bytes.NewReader(src), 320, 60)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if res.Thumb.Width != 100 || res.Thumb.Height != 80 {
		t.Fatalf("una imagen menor que el máximo no debe ampliarse: %dx%d", res.Thumb.Width, res.Thumb.Height)
	}
}

// TestProcessTinyImage cubre el caso límite de 1x1: el codificador WebP debe
// producir una miniatura válida sin entrar en pánico.
func TestProcessTinyImage(t *testing.T) {
	src := pngBytes(t, gradient(1, 1))
	res, err := Process(bytes.NewReader(src), 320, 60)
	if err != nil {
		t.Fatalf("Process de 1x1: %v", err)
	}
	if res.Thumb.Width != 1 || res.Thumb.Height != 1 {
		t.Fatalf("miniatura 1x1 inesperada: %dx%d", res.Thumb.Width, res.Thumb.Height)
	}
	if _, err := jpeg.Decode(bytes.NewReader(res.Thumb.JPEG)); err != nil {
		t.Fatalf("JPEG 1x1 no decodifica: %v", err)
	}
	if _, err := decodeWebP(res.Thumb.WebP); err != nil {
		t.Fatalf("WebP 1x1 no decodifica: %v", err)
	}
}

func TestProcessAppliesEXIFOrientation(t *testing.T) {
	// Orientación 6 = girar 90° en sentido horario: 800x600 pasa a 600x800.
	data := jpegWithEXIF(t, gradient(800, 600), 6, "")
	res, err := Process(bytes.NewReader(data), 200, 60)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if res.Info.Orientation != 6 {
		t.Fatalf("orientación leída = %d, se esperaba 6", res.Info.Orientation)
	}
	if res.Thumb.Width != 150 || res.Thumb.Height != 200 {
		t.Fatalf("miniatura orientada = %dx%d, se esperaba 150x200", res.Thumb.Width, res.Thumb.Height)
	}
	jimg, err := jpeg.Decode(bytes.NewReader(res.Thumb.JPEG))
	if err != nil {
		t.Fatalf("JPEG orientado no decodifica: %v", err)
	}
	if jimg.Bounds().Dx() != 150 || jimg.Bounds().Dy() != 200 {
		t.Fatalf("JPEG orientado = %v", jimg.Bounds())
	}
}

func TestProcessReadsEXIFDateTime(t *testing.T) {
	data := jpegWithEXIF(t, gradient(320, 240), 1, "2024:05:17 10:20:30")
	res, err := Process(bytes.NewReader(data), 100, 60)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if res.Info.CapturedAt.IsZero() {
		t.Fatalf("no se leyó la fecha EXIF")
	}
	got := res.Info.CapturedAt.UTC().Format("2006-01-02 15:04:05")
	if got != "2024-05-17 10:20:30" {
		t.Fatalf("fecha EXIF = %q", got)
	}
}

func TestProcessRejectsTooManyPixels(t *testing.T) {
	src := pngBytes(t, gradient(1200, 1200)) // 1,44 MP
	_, err := Process(bytes.NewReader(src), 100, 1)
	if err == nil {
		t.Fatalf("se esperaba un error de límite de megapíxeles")
	}
	if !errors.Is(err, ErrTooManyPixels) {
		t.Fatalf("error inesperado: %v", err)
	}
}

func TestProcessRejectsNonImage(t *testing.T) {
	_, err := Process(bytes.NewReader([]byte("esto no es una imagen")), 100, 60)
	if err == nil || !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("se esperaba ErrUnsupportedFormat, obtuvo %v", err)
	}
}
