// Package watcher vigila un directorio con fsnotify y entrega a un handler los
// archivos de imagen nuevos o modificados una vez que han dejado de escribirse.
//
// El objetivo es no ingerir escrituras parciales: los editores y las cámaras suelen
// crear el archivo y escribirlo en varios pasos. El watcher mantiene un conjunto de
// candidatos y solo los entrega cuando su tamaño se mantiene estable durante varias
// comprobaciones. También hace un barrido inicial y añade vigilancia a los
// subdirectorios existentes o creados después.
package watcher

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Handler recibe la ruta absoluta de un archivo listo para ingerir. Se invoca desde
// el bucle del watcher: debe ser rápido y no bloquear (la ingesta real se encola).
type Handler func(path string)

// Options configura un Watcher.
type Options struct {
	// Dir es el directorio a vigilar (se resuelve a ruta absoluta).
	Dir string
	// Handler recibe los archivos estables.
	Handler Handler
	// Logger se usa para errores no fatales; nil usa el logger estándar.
	Logger *log.Logger
	// Interval es el periodo entre comprobaciones de estabilidad (por defecto 120ms).
	Interval time.Duration
	// StableChecks es el número de comprobaciones con el mismo tamaño antes de
	// entregar el archivo (por defecto 2).
	StableChecks int
}

// Watcher vigila un único árbol de directorios.
type Watcher struct {
	dir          string
	handler      Handler
	logger       *log.Logger
	interval     time.Duration
	stableChecks int
	ready        chan struct{}

	pending map[string]*candidate
}

type candidate struct {
	size   int64
	stable int
}

// New valida las opciones y comprueba que el directorio existe.
func New(opts Options) (*Watcher, error) {
	if strings.TrimSpace(opts.Dir) == "" {
		return nil, errors.New("el watcher necesita un directorio")
	}
	if opts.Handler == nil {
		return nil, errors.New("el watcher necesita un handler")
	}
	abs, err := filepath.Abs(opts.Dir)
	if err != nil {
		return nil, fmt.Errorf("resolviendo el directorio vigilado: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("no se puede vigilar %s: %w", abs, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s no es un directorio", abs)
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = 120 * time.Millisecond
	}
	checks := opts.StableChecks
	if checks < 1 {
		checks = 2
	}
	logger := opts.Logger
	if logger == nil {
		logger = log.Default()
	}
	return &Watcher{
		dir:          abs,
		handler:      opts.Handler,
		logger:       logger,
		interval:     interval,
		stableChecks: checks,
		ready:        make(chan struct{}),
		pending:      map[string]*candidate{},
	}, nil
}

// Ready se cierra cuando el watcher ya tiene registrados el directorio y sus
// subdirectorios y ha lanzado el barrido inicial. Útil en pruebas y en el arranque.
func (w *Watcher) Ready() <-chan struct{} { return w.ready }

// Dir devuelve la ruta absoluta vigilada.
func (w *Watcher) Dir() string { return w.dir }

// Run bloquea hasta que ctx se cancela o el watcher falla.
func (w *Watcher) Run(ctx context.Context) error {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("creando el watcher de fsnotify: %w", err)
	}
	defer fsw.Close()

	if err := w.addTree(fsw, w.dir); err != nil {
		return err
	}
	w.initialSweep()
	close(w.ready)

	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case evt, ok := <-fsw.Events:
			if !ok {
				return nil
			}
			w.handleEvent(fsw, evt)
		case err, ok := <-fsw.Errors:
			if !ok {
				return nil
			}
			w.logger.Printf("watcher: %v", err)
		case <-ticker.C:
			w.flushStable()
		}
	}
}

// addTree registra el directorio y todos sus subdirectorios.
func (w *Watcher) addTree(fsw *fsnotify.Watcher, root string) error {
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if addErr := fsw.Add(path); addErr != nil {
				return fmt.Errorf("vigilando %s: %w", path, addErr)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return nil
}

// initialSweep entrega los archivos ya presentes al arrancar, después de comprobar
// que su tamaño es estable.
func (w *Watcher) initialSweep() {
	err := filepath.WalkDir(w.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			w.logger.Printf("watcher: barrido inicial de %s: %v", path, err)
			return nil
		}
		if d.IsDir() || !IsImageFile(path) {
			return nil
		}
		w.markPending(path)
		return nil
	})
	if err != nil {
		w.logger.Printf("watcher: barrido inicial: %v", err)
	}
}

func (w *Watcher) handleEvent(fsw *fsnotify.Watcher, evt fsnotify.Event) {
	if evt.Op&(fsnotify.Create|fsnotify.Write) == 0 {
		return
	}
	info, err := os.Stat(evt.Name)
	if err != nil {
		return
	}
	if info.IsDir() {
		if evt.Op&fsnotify.Create != 0 {
			if addErr := fsw.Add(evt.Name); addErr != nil {
				w.logger.Printf("watcher: no se pudo vigilar el subdirectorio %s: %v", evt.Name, addErr)
			}
			// Un subdirectorio nuevo puede contener archivos ya escritos.
			w.sweepDir(evt.Name)
		}
		return
	}
	if !IsImageFile(evt.Name) {
		return
	}
	w.markPending(evt.Name)
}

func (w *Watcher) sweepDir(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if e.IsDir() {
			w.sweepDir(path)
			continue
		}
		if IsImageFile(path) {
			w.markPending(path)
		}
	}
}

func (w *Watcher) markPending(path string) {
	if _, ok := w.pending[path]; ok {
		return
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return
	}
	w.pending[path] = &candidate{size: info.Size()}
}

// flushStable comprueba los candidatos y entrega los que ya no cambian de tamaño.
func (w *Watcher) flushStable() {
	for path, c := range w.pending {
		info, err := os.Stat(path)
		if err != nil {
			delete(w.pending, path) // desapareció antes de estabilizarse
			continue
		}
		if info.Size() != c.size {
			c.size = info.Size()
			c.stable = 1
			continue
		}
		c.stable++
		if c.stable < w.stableChecks {
			continue
		}
		delete(w.pending, path)
		if info.Size() == 0 {
			continue // un archivo vacío no es una imagen válida
		}
		w.handler(path)
	}
}

// IsImageFile informa si la extensión corresponde a un formato de imagen soportado.
func IsImageFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp":
		return true
	}
	return false
}
