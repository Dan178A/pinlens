package ingest

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/local/pinlens-server/internal/hub"
	"github.com/local/pinlens-server/internal/model"
	"github.com/local/pinlens-server/internal/store"
)

// recorder es un Broadcaster de prueba que guarda los eventos recibidos.
type recorder struct {
	mu     sync.Mutex
	events []hub.Event
}

func (r *recorder) Broadcast(evt hub.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, evt)
}

func (r *recorder) snapshot() []hub.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]hub.Event, len(r.events))
	copy(out, r.events)
	return out
}

// trackingStore envuelve un Store y mide cuántos AddCapture corren a la vez.
type trackingStore struct {
	store.Store
	inFlight    atomic.Int32
	maxInFlight atomic.Int32
	delay       time.Duration
}

func (s *trackingStore) AddCapture(ctx context.Context, in store.NewCapture) (*model.Capture, error) {
	n := s.inFlight.Add(1)
	for {
		cur := s.maxInFlight.Load()
		if n <= cur || s.maxInFlight.CompareAndSwap(cur, n) {
			break
		}
	}
	defer s.inFlight.Add(-1)
	if s.delay > 0 {
		time.Sleep(s.delay)
	}
	return s.Store.AddCapture(ctx, in)
}

func writePNG(t *testing.T, dir, name string, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("creando %s: %v", name, err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatalf("codificando %s: %v", name, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("cerrando %s: %v", name, err)
	}
	return path
}

func newProcessor(t *testing.T, opts Options) (*Processor, *store.Memory, *recorder, *trackingStore) {
	t.Helper()
	mem := store.NewMemory()
	rec := &recorder{}
	tracked := &trackingStore{Store: mem}
	opts.Store = tracked
	opts.Hub = rec
	if opts.DataDir == "" {
		opts.DataDir = t.TempDir()
	}
	if opts.Workers == 0 {
		opts.Workers = 4
	}
	if opts.QueueSize == 0 {
		opts.QueueSize = 128
	}
	if opts.ThumbMaxSize == 0 {
		opts.ThumbMaxSize = 96
	}
	if opts.MaxImageMegapixels == 0 {
		opts.MaxImageMegapixels = 60
	}
	p, err := New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p.Start(opts.Workers)
	t.Cleanup(p.Stop)
	return p, mem, rec, tracked
}

func mkPinFor(t *testing.T, s store.Store) (*model.Blueprint, *model.Pin) {
	t.Helper()
	ctx := context.Background()
	b, err := s.CreateBlueprint(ctx, store.NewBlueprint{Title: "Plano de ingesta", WidthPx: 1000, HeightPx: 800})
	if err != nil {
		t.Fatalf("creando plano: %v", err)
	}
	pin, err := s.CreatePin(ctx, store.NewPin{BlueprintID: b.ID, Label: "Pin", NormX: 0.4, NormY: 0.6})
	if err != nil {
		t.Fatalf("creando pin: %v", err)
	}
	return b, pin
}

func TestWorkerPoolParallelAndComplete(t *testing.T) {
	srcDir := t.TempDir()
	dataDir := t.TempDir()
	p, mem, rec, tracked := newProcessor(t, Options{Workers: 4, DataDir: dataDir})
	_, pin := mkPinFor(t, mem)
	tracked.delay = 30 * time.Millisecond

	const total = 20
	for i := 0; i < total; i++ {
		path := writePNG(t, srcDir, "foto-"+string(rune('a'+i))+".png", 200+i, 150+i)
		if err := p.Enqueue(Job{Path: path, PinID: pin.ID, Source: "upload", OriginalName: filepath.Base(path)}); err != nil {
			t.Fatalf("Enqueue %d: %v", i, err)
		}
	}
	if !p.WaitIdle(20 * time.Second) {
		t.Fatalf("la cola no se vació; pendientes=%d", p.Pending())
	}
	processed, failed := p.Stats()
	if processed != total || failed != 0 {
		t.Fatalf("procesadas=%d fallidas=%d, se esperaban %d y 0", processed, failed, total)
	}
	if max := tracked.maxInFlight.Load(); max < 2 {
		t.Fatalf("los workers no procesaron en paralelo (máximo simultáneo=%d)", max)
	}

	history, err := mem.ListCaptures(context.Background(), pin.ID)
	if err != nil {
		t.Fatalf("ListCaptures: %v", err)
	}
	if len(history) != total {
		t.Fatalf("el historial tiene %d entradas, se esperaban %d", len(history), total)
	}
	for _, c := range history {
		file := filepath.Join(dataDir, filepath.FromSlash(c.FilePath))
		if _, err := os.Stat(file); err != nil {
			t.Fatalf("falta el archivo de la captura %s: %v", c.FilePath, err)
		}
		thumb := filepath.Join(dataDir, filepath.FromSlash(c.ThumbPath))
		f, err := os.Open(thumb)
		if err != nil {
			t.Fatalf("falta la miniatura %s: %v", c.ThumbPath, err)
		}
		if _, err := jpeg.Decode(f); err != nil {
			f.Close()
			t.Fatalf("la miniatura %s no decodifica: %v", c.ThumbPath, err)
		}
		f.Close()
		if c.ThumbWidth <= 0 || c.ThumbHeight <= 0 {
			t.Fatalf("dimensiones de miniatura inválidas: %+v", c)
		}
		if c.Source != "upload" {
			t.Fatalf("origen inesperado: %q", c.Source)
		}
	}

	ready := 0
	for _, evt := range rec.snapshot() {
		if evt.Type == hub.EventPhotoReady {
			ready++
		}
	}
	if ready != total {
		t.Fatalf("se difundieron %d eventos photo_ready, se esperaban %d", ready, total)
	}
}

func TestFailedIngestionBroadcastsAndCleansUp(t *testing.T) {
	srcDir := t.TempDir()
	p, mem, rec, _ := newProcessor(t, Options{Workers: 2, DataDir: t.TempDir()})
	_, pin := mkPinFor(t, mem)

	bad := filepath.Join(srcDir, "roto.png")
	if err := os.WriteFile(bad, []byte("no soy una imagen"), 0o644); err != nil {
		t.Fatalf("escribiendo el archivo inválido: %v", err)
	}
	if err := p.Enqueue(Job{Path: bad, PinID: pin.ID, Source: "upload", RemoveSource: true, OriginalName: "roto.png"}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if !p.WaitIdle(10 * time.Second) {
		t.Fatalf("la cola no se vació")
	}
	processed, failed := p.Stats()
	if processed != 0 || failed != 1 {
		t.Fatalf("procesadas=%d fallidas=%d", processed, failed)
	}
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatalf("el archivo temporal de subida debería haberse eliminado, Stat=%v", err)
	}
	history, err := mem.ListCaptures(context.Background(), pin.ID)
	if err != nil || len(history) != 0 {
		t.Fatalf("no debería haber capturas: %d, err=%v", len(history), err)
	}
	found := false
	for _, evt := range rec.snapshot() {
		if evt.Type == hub.EventPhotoFailed {
			found = true
		}
	}
	if !found {
		t.Fatalf("no se difundió photo_failed")
	}
}

func TestEnqueueRejectsWhenFull(t *testing.T) {
	mem := store.NewMemory()
	rec := &recorder{}
	p, err := New(Options{
		Store: mem, Hub: rec, DataDir: t.TempDir(), Workers: 1, QueueSize: 1,
		ThumbMaxSize: 64, MaxImageMegapixels: 60,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, pin := mkPinFor(t, mem)

	if err := p.Enqueue(Job{Path: "a.png", PinID: pin.ID}); err != nil {
		t.Fatalf("primer Enqueue: %v", err)
	}
	if err := p.Enqueue(Job{Path: "b.png", PinID: pin.ID}); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("el segundo Enqueue debía dar ErrQueueFull, obtuvo %v", err)
	}
	p.Stop()
	if err := p.Enqueue(Job{Path: "c.png", PinID: pin.ID}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Enqueue tras Stop debía dar ErrClosed, obtuvo %v", err)
	}
}

func TestStopIsIdempotent(t *testing.T) {
	mem := store.NewMemory()
	p, err := New(Options{
		Store: mem, Hub: &recorder{}, DataDir: t.TempDir(), Workers: 2, QueueSize: 4,
		ThumbMaxSize: 64, MaxImageMegapixels: 60,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p.Start(2)
	p.Stop()
	p.Stop()
}

func TestNewValidatesOptions(t *testing.T) {
	if _, err := New(Options{}); err == nil {
		t.Fatalf("New sin opciones debería fallar")
	}
	if _, err := New(Options{Store: store.NewMemory(), Hub: &recorder{}, DataDir: t.TempDir(), Workers: 0, QueueSize: 1, ThumbMaxSize: 64, MaxImageMegapixels: 60}); err == nil {
		t.Fatalf("Workers=0 debería fallar")
	}
}
