// Package ingest implementa la ingesta no bloqueante de PinLens: una cola acotada
// alimentada por la API de subida y por el watcher, y un pool de workers que leen
// EXIF, generan miniaturas y registran la captura en el historial del pin.
//
// El productor nunca espera al procesamiento: si la cola está llena devuelve
// ErrQueueFull y la API responde 503. Cuando un worker termina, difunde un evento
// photo_ready (o photo_failed) por el hub WebSocket.
package ingest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/local/pinlens-server/internal/hub"
	"github.com/local/pinlens-server/internal/imaging"
	"github.com/local/pinlens-server/internal/model"
	"github.com/local/pinlens-server/internal/store"
)

// ErrQueueFull indica que la cola de ingesta no tiene capacidad libre.
var ErrQueueFull = errors.New("la cola de ingesta está llena")

// ErrClosed indica que el procesador ya se detuvo.
var ErrClosed = errors.New("el procesador de ingesta está detenido")

// Broadcaster es el contrato mínimo que el procesador necesita del hub.
type Broadcaster interface {
	Broadcast(hub.Event)
}

// Job es una unidad de trabajo de ingesta.
type Job struct {
	// Path es el archivo de origen (temporal de subida o archivo vigilado).
	Path string
	// PinID es el pin al que se adjunta la captura.
	PinID string
	// Source distingue "upload" de "watch" (el esquema solo admite esos valores).
	Source string
	// OriginalName es el nombre original, conservado en las notas y en los eventos.
	OriginalName string
	// CapturedAt, si no es nil, sustituye la fecha EXIF (usado por pruebas y por la
	// API cuando el cliente conoce el momento real de la toma).
	CapturedAt *time.Time
	// RemoveSource borra Path después de copiarlo (subidas temporales).
	RemoveSource bool
}

// Processor es el pool de workers de ingesta.
type Processor struct {
	store     store.Store
	hub       Broadcaster
	dataDir   string
	thumbMax  int
	maxMP     int
	queue     chan Job
	wg        sync.WaitGroup
	closeOnce sync.Once
	mu        sync.Mutex
	closed    bool

	pending   atomic.Int64
	processed atomic.Int64
	failed    atomic.Int64
}

// Options agrupa la configuración del procesador.
type Options struct {
	Store              store.Store
	Hub                Broadcaster
	DataDir            string
	Workers            int
	QueueSize          int
	ThumbMaxSize       int
	MaxImageMegapixels int
}

// New valida las opciones y crea el procesador. Los workers se lanzan con Start.
func New(opts Options) (*Processor, error) {
	if opts.Store == nil {
		return nil, errors.New("el procesador necesita un almacén")
	}
	if opts.Hub == nil {
		return nil, errors.New("el procesador necesita un hub de eventos")
	}
	if strings.TrimSpace(opts.DataDir) == "" {
		return nil, errors.New("el procesador necesita un directorio de datos")
	}
	if opts.Workers < 1 {
		return nil, errors.New("el número de workers debe ser al menos 1")
	}
	if opts.QueueSize < 1 {
		return nil, errors.New("el tamaño de la cola debe ser al menos 1")
	}
	if opts.ThumbMaxSize < 16 {
		return nil, errors.New("el tamaño máximo de miniatura debe ser al menos 16")
	}
	if opts.MaxImageMegapixels < 1 {
		return nil, errors.New("el límite de megapíxeles debe ser al menos 1")
	}
	if err := os.MkdirAll(filepath.Join(opts.DataDir, "captures"), 0o755); err != nil {
		return nil, fmt.Errorf("creando el directorio de capturas: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(opts.DataDir, "thumbs"), 0o755); err != nil {
		return nil, fmt.Errorf("creando el directorio de miniaturas: %w", err)
	}
	return &Processor{
		store:    opts.Store,
		hub:      opts.Hub,
		dataDir:  opts.DataDir,
		thumbMax: opts.ThumbMaxSize,
		maxMP:    opts.MaxImageMegapixels,
		queue:    make(chan Job, opts.QueueSize),
	}, nil
}

// Start lanza el pool de workers. Es idempotente solo en el sentido de que debe
// llamarse una vez; Stop drena la cola y espera a los workers.
func (p *Processor) Start(workers int) {
	for i := 0; i < workers; i++ {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			for job := range p.queue {
				p.process(job)
			}
		}()
	}
}

// Enqueue encola un trabajo sin bloquear. Devuelve ErrQueueFull si no hay hueco y
// ErrClosed si el procesador ya se detuvo.
func (p *Processor) Enqueue(job Job) error {
	if job.Path == "" {
		return errors.New("el trabajo no tiene archivo de origen")
	}
	if job.PinID == "" {
		return errors.New("el trabajo no tiene pin")
	}
	if job.Source == "" {
		job.Source = "upload"
	}
	if job.Source != "upload" && job.Source != "watch" {
		return fmt.Errorf("origen de captura inválido: %q", job.Source)
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ErrClosed
	}
	p.pending.Add(1)
	p.mu.Unlock()

	select {
	case p.queue <- job:
		return nil
	default:
		p.pending.Add(-1)
		return ErrQueueFull
	}
}

// Stop cierra la cola, deja que los workers terminen los trabajos ya encolados y
// espera a que salgan. Es idempotente.
func (p *Processor) Stop() {
	p.closeOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		p.mu.Unlock()
		close(p.queue)
		p.wg.Wait()
	})
}

// Stats devuelve contadores monótonos de trabajos procesados y fallidos.
func (p *Processor) Stats() (processed, failed int64) {
	return p.processed.Load(), p.failed.Load()
}

// Pending devuelve los trabajos encolados o en curso.
func (p *Processor) Pending() int64 { return p.pending.Load() }

// WaitIdle espera hasta que no queden trabajos pendientes o venza el plazo.
func (p *Processor) WaitIdle(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if p.pending.Load() == 0 {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return p.pending.Load() == 0
}

// process ejecuta un trabajo completo. Los errores se difunden como photo_failed y
// nunca detienen a los workers.
func (p *Processor) process(job Job) {
	defer p.pending.Add(-1)

	id := uuid.NewString()
	ext := strings.ToLower(filepath.Ext(job.Path))
	if !validImageExt(ext) {
		ext = ".jpg"
	}
	captureRel := filepath.ToSlash(filepath.Join("captures", id+ext))
	thumbRel := filepath.ToSlash(filepath.Join("thumbs", id+".jpg"))
	webpRel := filepath.ToSlash(filepath.Join("thumbs", id+".webp"))

	// Se trabaja siempre sobre una copia propia: así una subida temporal puede
	// borrarse y un archivo vigilado puede cambiar sin afectar a la captura.
	src, err := os.Open(job.Path)
	if err != nil {
		p.fail(job, id, fmt.Errorf("abriendo el archivo: %w", err))
		return
	}
	captureAbs := filepath.Join(p.dataDir, filepath.FromSlash(captureRel))
	dst, err := os.Create(captureAbs)
	if err != nil {
		src.Close()
		p.fail(job, id, fmt.Errorf("creando la copia de la captura: %w", err))
		return
	}
	_, copyErr := io.Copy(dst, src)
	closeDstErr := dst.Close()
	src.Close()
	if job.RemoveSource {
		_ = os.Remove(job.Path)
	}
	if copyErr != nil || closeDstErr != nil {
		_ = os.Remove(captureAbs)
		p.fail(job, id, fmt.Errorf("copiando la captura: %v %v", copyErr, closeDstErr))
		return
	}

	res, err := safeProcess(captureAbs, p.thumbMax, p.maxMP)
	if err != nil {
		_ = os.Remove(captureAbs)
		p.fail(job, id, err)
		return
	}
	thumbAbs := filepath.Join(p.dataDir, filepath.FromSlash(thumbRel))
	webpAbs := filepath.Join(p.dataDir, filepath.FromSlash(webpRel))
	if err := os.WriteFile(thumbAbs, res.Thumb.JPEG, 0o644); err != nil {
		_ = os.Remove(captureAbs)
		p.fail(job, id, fmt.Errorf("guardando la miniatura JPEG: %w", err))
		return
	}
	if err := os.WriteFile(webpAbs, res.Thumb.WebP, 0o644); err != nil {
		_ = os.Remove(captureAbs)
		_ = os.Remove(thumbAbs)
		p.fail(job, id, fmt.Errorf("guardando la miniatura WebP: %w", err))
		return
	}

	capturedAt := time.Now().UTC()
	if job.CapturedAt != nil {
		capturedAt = job.CapturedAt.UTC()
	} else if !res.Info.CapturedAt.IsZero() {
		capturedAt = res.Info.CapturedAt.UTC()
	}
	width, height := res.Info.Width, res.Info.Height
	capture, err := p.store.AddCapture(context.Background(), store.NewCapture{
		ID: id, PinID: job.PinID, FilePath: captureRel, ThumbPath: thumbRel,
		ThumbWebPPath: webpRel, ThumbWidth: res.Thumb.Width, ThumbHeight: res.Thumb.Height,
		WidthPx: &width, HeightPx: &height, CapturedAt: capturedAt,
		Notes: job.OriginalName, Source: job.Source, Orientation: res.Info.Orientation,
		Latitude: res.Info.Latitude, Longitude: res.Info.Longitude, Exif: res.Info.EXIF,
	})
	if err != nil {
		_ = os.Remove(captureAbs)
		_ = os.Remove(thumbAbs)
		_ = os.Remove(webpAbs)
		p.fail(job, id, err)
		return
	}
	p.processed.Add(1)
	p.hub.Broadcast(hub.Event{Type: hub.EventPhotoReady, Data: captureEvent(capture)})
}

// fail registra el error y lo difunde. El archivo temporal de una subida se elimina.
func (p *Processor) fail(job Job, captureID string, err error) {
	if job.RemoveSource {
		_ = os.Remove(job.Path)
	}
	p.failed.Add(1)
	log.Printf("ingesta: falló %s (pin %s): %v", filepath.Base(job.Path), job.PinID, err)
	p.hub.Broadcast(hub.Event{Type: hub.EventPhotoFailed, Data: map[string]any{
		"capture_id":    captureID,
		"pin_id":        job.PinID,
		"source":        job.Source,
		"original_name": job.OriginalName,
		"error":         err.Error(),
	}})
}

// captureEvent construye el cuerpo del evento photo_ready con URLs listas para el
// navegador, además de la captura completa.
func captureEvent(c *model.Capture) map[string]any {
	media := func(rel string) string {
		if rel == "" {
			return ""
		}
		return "/media/" + strings.TrimPrefix(filepath.ToSlash(rel), "/")
	}
	return map[string]any{
		"capture":   c,
		"file_url":  media(c.FilePath),
		"thumb_url": media(c.ThumbPath),
		"webp_url":  media(c.ThumbWebPPath),
	}
}

func validImageExt(ext string) bool {
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp":
		return true
	}
	return false
}

// safeProcess aísla el procesamiento de imágenes: un pánico en un decodificador o
// codificador de terceros se convierte en un error del trabajo, nunca en la caída del
// servidor. Los archivos parciales los limpia process al recibir el error.
func safeProcess(path string, thumbMax, maxMP int) (result *imaging.Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			result = nil
			err = fmt.Errorf("pánico procesando la imagen: %v", r)
		}
	}()
	return imaging.ProcessFile(path, thumbMax, maxMP)
}
