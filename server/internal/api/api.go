// Package api expone la API REST de PinLens y el endpoint WebSocket.
//
// Las coordenadas de los pines se validan aquí en 0.0..1.0 antes de tocar la base de
// datos: nunca se recortan en silencio, se rechazan con 400. La ingesta de fotos es
// no bloqueante: la subida se copia a un temporal y se encola en el worker pool, que
// responde 202 y difunde photo_ready cuando termina.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/local/pinlens-server/internal/hub"
	"github.com/local/pinlens-server/internal/ingest"
	"github.com/local/pinlens-server/internal/store"
)

// Enqueuer es el contrato mínimo de ingesta que usa la API.
type Enqueuer interface {
	Enqueue(job ingest.Job) error
}

// Options configura la API.
type Options struct {
	Store          store.Store
	Ingest         Enqueuer
	Hub            *hub.Hub
	DataDir        string
	AllowedOrigins []string
	MaxUploadBytes int64
}

// DefaultMaxUploadBytes es el tamaño máximo aceptado por subida (32 MiB).
const DefaultMaxUploadBytes = 32 << 20

// Server agrupa las dependencias de los handlers.
type Server struct {
	store          store.Store
	ingest         Enqueuer
	hub            *hub.Hub
	dataDir        string
	allowedOrigins map[string]struct{}
	maxUploadBytes int64
}

// New valida las dependencias y crea el servidor.
func New(opts Options) (*Server, error) {
	if opts.Store == nil {
		return nil, errors.New("la API necesita un almacén")
	}
	if opts.Ingest == nil {
		return nil, errors.New("la API necesita un enqueuer de ingesta")
	}
	if opts.Hub == nil {
		return nil, errors.New("la API necesita un hub de eventos")
	}
	if strings.TrimSpace(opts.DataDir) == "" {
		return nil, errors.New("la API necesita un directorio de datos")
	}
	maxBytes := opts.MaxUploadBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxUploadBytes
	}
	origins := make(map[string]struct{}, len(opts.AllowedOrigins))
	for _, o := range opts.AllowedOrigins {
		if o = strings.TrimSpace(o); o != "" {
			origins[o] = struct{}{}
		}
	}
	if err := ensureDataDir(opts.DataDir); err != nil {
		return nil, err
	}
	return &Server{
		store: opts.Store, ingest: opts.Ingest, hub: opts.Hub, dataDir: opts.DataDir,
		allowedOrigins: origins, maxUploadBytes: maxBytes,
	}, nil
}

// Handler construye el router completo.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(s.cors)

	r.Get("/health", s.handleHealth)
	r.Handle("/ws", s.hub.Handler())
	r.Handle("/media/*", http.StripPrefix("/media/", http.FileServer(http.Dir(s.dataDir))))

	r.Route("/api", func(r chi.Router) {
		r.Post("/uploads", s.uploadCapture)
		r.Get("/captures/{captureID}", s.getCapture)

		r.Route("/blueprints", func(r chi.Router) {
			r.Get("/", s.listBlueprints)
			r.Post("/", s.createBlueprint)
			r.Route("/{blueprintID}", func(r chi.Router) {
				r.Get("/", s.getBlueprint)
				r.Patch("/", s.updateBlueprint)
				r.Delete("/", s.deleteBlueprint)
				r.Get("/pins", s.listPins)
				r.Post("/pins", s.createPin)
			})
		})

		r.Route("/pins/{pinID}", func(r chi.Router) {
			r.Get("/", s.getPin)
			r.Patch("/", s.updatePin)
			r.Delete("/", s.deletePin)
			r.Get("/captures", s.listCaptures)
			r.Get("/history", s.listCaptures)
			r.Post("/captures", s.uploadToPin)
		})
	})
	return r
}

// cors permite las llamadas del frontend configurado y responde los preflight.
func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			if _, ok := s.allowedOrigins[origin]; ok {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "pinlens-server"})
}

// ---------------------------------------------------------------------------
// Utilidades de HTTP, JSON y validación
// ---------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		if err := json.NewEncoder(w).Encode(v); err != nil {
			log.Printf("api: no se pudo escribir la respuesta: %v", err)
		}
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// decodeJSON limita el cuerpo a 1 MiB y rechaza campos desconocidos.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "cuerpo JSON inválido: "+err.Error())
		return false
	}
	return true
}

// handleStoreError traduce ErrNotFound a 404 y cualquier otro fallo a 500.
func (s *Server) handleStoreError(w http.ResponseWriter, err error, what string) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, what+" no existe")
		return
	}
	log.Printf("api: %s: %v", what, err)
	writeError(w, http.StatusInternalServerError, "error interno procesando "+what)
}

func validID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}

// validateNorm comprueba que una coordenada esté en 0.0..1.0 y sea finita.
func validateNorm(name string, v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Errorf("%s debe ser un número finito", name)
	}
	if v < 0 || v > 1 {
		return fmt.Errorf("%s debe estar entre 0.0 y 1.0 (recibido %v)", name, v)
	}
	return nil
}

// ensureDataDir crea el directorio y el subdirectorio temporal de subidas.
func ensureDataDir(dataDir string) error {
	if err := os.MkdirAll(filepath.Join(dataDir, "tmp"), 0o755); err != nil {
		return fmt.Errorf("preparando el directorio de datos: %w", err)
	}
	return nil
}
