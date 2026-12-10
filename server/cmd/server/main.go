// Command server arranca la API REST, el WebSocket y la ingesta de PinLens.
//
// El flujo es: la API o el watcher encolan una foto; el worker pool lee su EXIF,
// genera miniaturas y la registra en PostgreSQL; el hub difunde photo_ready. El
// apagado es ordenado: se deja de aceptar HTTP, se drena la cola y se cierran los
// clientes WebSocket.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/local/pinlens-server/internal/api"
	"github.com/local/pinlens-server/internal/config"
	"github.com/local/pinlens-server/internal/db"
	"github.com/local/pinlens-server/internal/hub"
	"github.com/local/pinlens-server/internal/ingest"
	"github.com/local/pinlens-server/internal/store"
	"github.com/local/pinlens-server/internal/watcher"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	if _, err := config.LoadDotEnv(".env", "../.env"); err != nil {
		return fmt.Errorf("leyendo .env: %w", err)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.DatabaseURL == "" {
		return errors.New("DATABASE_URL es obligatoria (copia .env.example a .env y levanta docker compose)")
	}
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return fmt.Errorf("creando DATA_DIR %s: %w", cfg.DataDir, err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL, int32(cfg.Workers*2+4))
	if err != nil {
		return err
	}
	defer pool.Close()

	if cfg.MigrateOnStart {
		applied, err := db.Migrate(ctx, cfg.DatabaseURL, "../migrations")
		if err != nil {
			return fmt.Errorf("aplicando migraciones: %w", err)
		}
		for _, m := range applied {
			log.Printf("migración aplicada: %s", m.Filename)
		}
	}

	st := store.NewPostgres(pool)
	h := hub.New(cfg.CORSAllowedOrigins)
	processor, err := ingest.New(ingest.Options{
		Store: st, Hub: h, DataDir: cfg.DataDir, Workers: cfg.Workers,
		QueueSize: cfg.QueueSize, ThumbMaxSize: cfg.ThumbMaxSize,
		MaxImageMegapixels: cfg.MaxImageMegapixels,
	})
	if err != nil {
		return err
	}
	processor.Start(cfg.Workers)

	apiServer, err := api.New(api.Options{
		Store: st, Ingest: processor, Hub: h, DataDir: cfg.DataDir,
		AllowedOrigins: cfg.CORSAllowedOrigins,
	})
	if err != nil {
		processor.Stop()
		return err
	}

	if cfg.WatchDir != "" {
		handler := watchHandler(ctx, st, h, processor, cfg.WatchDefaultPinID)
		w, err := watcher.New(watcher.Options{Dir: cfg.WatchDir, Handler: handler})
		if err != nil {
			processor.Stop()
			return err
		}
		go func() {
			log.Printf("vigilando %s", w.Dir())
			if err := w.Run(ctx); err != nil {
				log.Printf("watcher: %v", err)
			}
		}()
	} else {
		log.Printf("vigilancia de carpeta deshabilitada (WATCH_DIR vacío)")
	}

	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() {
		log.Printf("PinLens escuchando en http://localhost:%s (WebSocket en /ws)", cfg.Port)
		serveErr <- httpServer.ListenAndServe()
	}()

	var runErr error
	select {
	case <-ctx.Done():
		log.Printf("apagando por señal del sistema")
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			runErr = err
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("apagando HTTP: %v", err)
	}
	processor.Stop() // drena la cola y espera a los workers
	if err := h.Shutdown(shutdownCtx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		log.Printf("cerrando WebSocket: %v", err)
	}
	return runErr
}

// watchHandler traduce un archivo vigilado a un trabajo de ingesta. El pin se deduce
// del subdirectorio (su nombre debe ser el UUID de un pin existente); si no, se usa
// WATCH_DEFAULT_PIN_ID. Sin pin resoluble se difunde photo_failed y no se ingiere.
func watchHandler(ctx context.Context, st store.Store, h *hub.Hub, processor *ingest.Processor, defaultPinID string) watcher.Handler {
	return func(path string) {
		pinID := ""
		candidate := filepath.Base(filepath.Dir(path))
		if _, err := uuid.Parse(candidate); err == nil {
			if _, err := st.GetPin(ctx, candidate); err == nil {
				pinID = candidate
			}
		}
		if pinID == "" {
			pinID = defaultPinID
		}
		if pinID == "" {
			log.Printf("watcher: %s no se puede asignar a un pin (subdirectorio no es un pin y WATCH_DEFAULT_PIN_ID está vacío)", path)
			h.Broadcast(hub.Event{Type: hub.EventPhotoFailed, Data: map[string]any{
				"source": "watch", "file": filepath.Base(path),
				"error": "no hay un pin asociado al archivo vigilado",
			}})
			return
		}
		if err := processor.Enqueue(ingest.Job{
			Path: path, PinID: pinID, Source: "watch", OriginalName: filepath.Base(path),
		}); err != nil {
			log.Printf("watcher: no se pudo encolar %s: %v", path, err)
		}
	}
}
