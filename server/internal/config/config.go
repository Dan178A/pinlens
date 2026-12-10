// Package config carga la configuración del servidor desde variables de entorno.
package config

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
)

// Config reúne todos los parámetros de tiempo de ejecución del servidor.
type Config struct {
	Port               string   // PORT
	DatabaseURL        string   // DATABASE_URL
	MigrateOnStart     bool     // MIGRATE_ON_START
	DataDir            string   // DATA_DIR
	WatchDir           string   // WATCH_DIR (vacío: vigilancia deshabilitada)
	WatchDefaultPinID  string   // WATCH_DEFAULT_PIN_ID
	Workers            int      // WORKERS
	QueueSize          int      // QUEUE_SIZE
	ThumbMaxSize       int      // THUMB_MAX_SIZE
	MaxImageMegapixels int      // MAX_IMAGE_MEGAPIXELS
	CORSAllowedOrigins []string // CORS_ALLOWED_ORIGINS
}

// Valores por defecto de los parámetros opcionales.
const (
	DefaultPort               = "8186"
	DefaultDataDir            = "../data"
	DefaultQueueSize          = 256
	DefaultThumbMaxSize       = 320
	DefaultMaxImageMegapixels = 60
	DefaultCORSOrigins        = "http://localhost:3106,http://127.0.0.1:3106"
)

// Load lee las variables de entorno, aplica los valores por defecto y valida el resultado.
func Load() (*Config, error) {
	cfg := &Config{
		Port:               getenv("PORT", DefaultPort),
		DatabaseURL:        strings.TrimSpace(os.Getenv("DATABASE_URL")),
		DataDir:            getenv("DATA_DIR", DefaultDataDir),
		WatchDir:           strings.TrimSpace(os.Getenv("WATCH_DIR")),
		WatchDefaultPinID:  strings.TrimSpace(os.Getenv("WATCH_DEFAULT_PIN_ID")),
		CORSAllowedOrigins: splitList(getenv("CORS_ALLOWED_ORIGINS", DefaultCORSOrigins)),
	}
	if cfg.Port == "" {
		cfg.Port = DefaultPort
	}

	var err error
	if cfg.MigrateOnStart, err = boolEnv("MIGRATE_ON_START", true); err != nil {
		return nil, err
	}
	if cfg.Workers, err = intEnv("WORKERS", defaultWorkers()); err != nil {
		return nil, err
	}
	if cfg.QueueSize, err = intEnv("QUEUE_SIZE", DefaultQueueSize); err != nil {
		return nil, err
	}
	if cfg.ThumbMaxSize, err = intEnv("THUMB_MAX_SIZE", DefaultThumbMaxSize); err != nil {
		return nil, err
	}
	if cfg.MaxImageMegapixels, err = intEnv("MAX_IMAGE_MEGAPIXELS", DefaultMaxImageMegapixels); err != nil {
		return nil, err
	}

	if cfg.Workers < 1 {
		return nil, errors.New("WORKERS debe ser al menos 1")
	}
	if cfg.QueueSize < 1 {
		return nil, errors.New("QUEUE_SIZE debe ser al menos 1")
	}
	if cfg.ThumbMaxSize < 16 || cfg.ThumbMaxSize > 4096 {
		return nil, errors.New("THUMB_MAX_SIZE debe estar entre 16 y 4096")
	}
	if cfg.MaxImageMegapixels < 1 {
		return nil, errors.New("MAX_IMAGE_MEGAPIXELS debe ser al menos 1")
	}
	return cfg, nil
}

// defaultWorkers dimensiona el pool con el número de CPUs lógicas (mínimo 2, máximo 16).
func defaultWorkers() int {
	n := runtime.NumCPU()
	if n < 2 {
		return 2
	}
	if n > 16 {
		return 16
	}
	return n
}

func getenv(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func boolEnv(key string, def bool) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def, nil
	}
	switch strings.ToLower(raw) {
	case "1", "true", "si", "sí", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	}
	return false, fmt.Errorf("%s debe ser true o false, se recibió %q", key, raw)
}

func intEnv(key string, def int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s debe ser un entero, se recibió %q", key, raw)
	}
	return v, nil
}

func splitList(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}
