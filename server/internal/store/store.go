// Package store define el contrato de persistencia de PinLens y sus implementaciones.
//
// El contrato no expone ninguna forma de modificar o borrar capturas individuales: el
// historial de un pin crece agregando filas (AddCapture) y solo desaparece en cascada
// cuando se elimina el pin que las contiene.
package store

import (
	"context"
	"errors"
	"time"

	"github.com/local/pinlens-server/internal/model"
)

// ErrNotFound indica que la entidad referenciada no existe.
var ErrNotFound = errors.New("no existe")

// NewBlueprint son los datos para crear un plano.
type NewBlueprint struct {
	Title     string
	ImagePath string
	WidthPx   int
	HeightPx  int
}

// BlueprintPatch modifica un plano. Los campos nil se dejan sin cambios.
type BlueprintPatch struct {
	Title     *string
	ImagePath *string
	WidthPx   *int
	HeightPx  *int
}

// NewPin son los datos para crear un pin en coordenadas normalizadas.
type NewPin struct {
	BlueprintID string
	Label       string
	NormX       float64
	NormY       float64
	Category    string
}

// PinPatch modifica un pin. Los campos nil se dejan sin cambios.
type PinPatch struct {
	Label    *string
	NormX    *float64
	NormY    *float64
	Category *string
}

// NewCapture son los datos de una captura nueva. Cada llamada a AddCapture crea
// siempre una fila nueva: nunca reutiliza ni sobreescribe una existente.
type NewCapture struct {
	ID            string
	PinID         string
	FilePath      string
	ThumbPath     string
	ThumbWebPPath string
	ThumbWidth    int
	ThumbHeight   int
	WidthPx       *int
	HeightPx      *int
	CapturedAt    time.Time
	Notes         string
	Source        string
	Orientation   int
	Latitude      *float64
	Longitude     *float64
	Exif          map[string]any
}

// Store es el contrato de persistencia que usa la API y la ingesta.
type Store interface {
	// Planos
	CreateBlueprint(ctx context.Context, in NewBlueprint) (*model.Blueprint, error)
	ListBlueprints(ctx context.Context) ([]model.Blueprint, error)
	GetBlueprint(ctx context.Context, id string) (*model.Blueprint, error)
	UpdateBlueprint(ctx context.Context, id string, in BlueprintPatch) (*model.Blueprint, error)
	DeleteBlueprint(ctx context.Context, id string) error

	// Pines
	CreatePin(ctx context.Context, in NewPin) (*model.Pin, error)
	ListPins(ctx context.Context, blueprintID string) ([]model.Pin, error)
	GetPin(ctx context.Context, id string) (*model.Pin, error)
	UpdatePin(ctx context.Context, id string, in PinPatch) (*model.Pin, error)
	DeletePin(ctx context.Context, id string) error

	// Capturas (solo adjuntar)
	AddCapture(ctx context.Context, in NewCapture) (*model.Capture, error)
	ListCaptures(ctx context.Context, pinID string) ([]model.Capture, error)
	GetCapture(ctx context.Context, id string) (*model.Capture, error)
}
