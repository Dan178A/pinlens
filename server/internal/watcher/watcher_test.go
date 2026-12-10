package watcher

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func start(t *testing.T, opts Options) (*Watcher, context.CancelFunc, <-chan string) {
	t.Helper()
	events := make(chan string, 16)
	opts.Handler = func(path string) { events <- path }
	w, err := New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := w.Run(ctx); err != nil {
			t.Errorf("Run: %v", err)
		}
	}()
	select {
	case <-w.Ready():
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatalf("el watcher no quedó listo")
	}
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Errorf("Run no terminó tras cancelar")
		}
	})
	return w, cancel, events
}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("codificando PNG: %v", err)
	}
	return buf.Bytes()
}

func waitEvent(t *testing.T, events <-chan string) string {
	t.Helper()
	select {
	case p := <-events:
		return p
	case <-time.After(6 * time.Second):
		t.Fatalf("no se recibió ningún evento del watcher")
		return ""
	}
}

func TestDetectsNewFile(t *testing.T) {
	dir := t.TempDir()
	_, _, events := start(t, Options{Dir: dir, Interval: 40 * time.Millisecond})

	path := filepath.Join(dir, "nueva-foto.png")
	if err := os.WriteFile(path, pngBytes(t, 64, 48), 0o644); err != nil {
		t.Fatalf("escribiendo la foto: %v", err)
	}
	got := waitEvent(t, events)
	if filepath.Base(got) != "nueva-foto.png" {
		t.Fatalf("evento inesperado: %s", got)
	}
}

func TestInitialSweepDeliversExistingFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "preexistente.png")
	if err := os.WriteFile(path, pngBytes(t, 32, 32), 0o644); err != nil {
		t.Fatalf("escribiendo la foto: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notas.txt"), []byte("ignorado"), 0o644); err != nil {
		t.Fatalf("escribiendo el archivo de texto: %v", err)
	}

	_, _, events := start(t, Options{Dir: dir, Interval: 40 * time.Millisecond})
	got := waitEvent(t, events)
	if filepath.Base(got) != "preexistente.png" {
		t.Fatalf("evento inesperado: %s", got)
	}
	select {
	case extra := <-events:
		t.Fatalf("el watcher también entregó %s", extra)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestWaitsForStableWrites(t *testing.T) {
	dir := t.TempDir()
	_, _, events := start(t, Options{
		Dir: dir, Interval: 250 * time.Millisecond, StableChecks: 2,
	})

	path := filepath.Join(dir, "grande.png")
	data := pngBytes(t, 256, 256)
	half := len(data) / 2
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("creando el archivo: %v", err)
	}
	if _, err := f.Write(data[:half]); err != nil {
		t.Fatalf("primera escritura: %v", err)
	}
	// Segunda escritura antes de la segunda comprobación de estabilidad.
	time.Sleep(80 * time.Millisecond)
	if _, err := f.Write(data[half:]); err != nil {
		t.Fatalf("segunda escritura: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("cerrando: %v", err)
	}

	got := waitEvent(t, events)
	info, err := os.Stat(got)
	if err != nil {
		t.Fatalf("stat del evento: %v", err)
	}
	if info.Size() != int64(len(data)) {
		t.Fatalf("el watcher entregó el archivo a medias: %d de %d bytes", info.Size(), len(data))
	}
}

func TestIgnoresNonImages(t *testing.T) {
	dir := t.TempDir()
	_, _, events := start(t, Options{Dir: dir, Interval: 30 * time.Millisecond})

	if err := os.WriteFile(filepath.Join(dir, "datos.txt"), []byte("hola"), 0o644); err != nil {
		t.Fatalf("escribiendo: %v", err)
	}
	select {
	case p := <-events:
		t.Fatalf("se entregó un archivo que no es imagen: %s", p)
	case <-time.After(500 * time.Millisecond):
	}
}

func TestWatchesNewSubdirectories(t *testing.T) {
	dir := t.TempDir()
	_, _, events := start(t, Options{Dir: dir, Interval: 40 * time.Millisecond})

	sub := filepath.Join(dir, "obra")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatalf("creando subdirectorio: %v", err)
	}
	// El watcher debe registrar el subdirectorio al recibir el evento Create.
	time.Sleep(150 * time.Millisecond)
	path := filepath.Join(sub, "dentro.png")
	if err := os.WriteFile(path, pngBytes(t, 48, 48), 0o644); err != nil {
		t.Fatalf("escribiendo en el subdirectorio: %v", err)
	}
	got := waitEvent(t, events)
	if filepath.Base(got) != "dentro.png" {
		t.Fatalf("evento inesperado: %s", got)
	}
}

func TestNewValidatesDirectory(t *testing.T) {
	if _, err := New(Options{Dir: filepath.Join(t.TempDir(), "no-existe"), Handler: func(string) {}}); err == nil {
		t.Fatalf("un directorio inexistente debería fallar")
	}
	if _, err := New(Options{Dir: "", Handler: func(string) {}}); err == nil {
		t.Fatalf("un directorio vacío debería fallar")
	}
}
