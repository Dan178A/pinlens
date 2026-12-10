package store

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/local/pinlens-server/internal/model"
)

// Memory es una implementación del contrato Store que guarda todo en RAM.
//
// Existe para que la API, la ingesta y el watcher puedan probarse sin PostgreSQL.
// Reproduce las invariantas del almacén real que dependen del contrato (entidades
// inexistentes, historial de solo adjuntar, orden cronológico con desempate por orden
// de ingesta); las restricciones de la base de datos, como el CHECK de rango
// normalizado, se validan en la API.
type Memory struct {
	mu         sync.Mutex
	blueprints map[string]model.Blueprint
	pins       map[string]model.Pin
	captures   map[string]model.Capture
	nextSeq    int64 // orden de ingesta de las capturas (equivale a photo_capture.seq)
}

// NewMemory crea un almacén en memoria vacío.
func NewMemory() *Memory {
	return &Memory{
		blueprints: map[string]model.Blueprint{},
		pins:       map[string]model.Pin{},
		captures:   map[string]model.Capture{},
	}
}

// ---------------------------------------------------------------------------
// Planos
// ---------------------------------------------------------------------------

// CreateBlueprint implementa Store.
func (m *Memory) CreateBlueprint(_ context.Context, in NewBlueprint) (*model.Blueprint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	b := model.Blueprint{
		ID: uuid.NewString(), Title: in.Title, ImagePath: in.ImagePath,
		WidthPx: in.WidthPx, HeightPx: in.HeightPx, CreatedAt: now, UpdatedAt: now,
	}
	m.blueprints[b.ID] = b
	return &b, nil
}

// ListBlueprints implementa Store: el más reciente primero, como en PostgreSQL.
func (m *Memory) ListBlueprints(_ context.Context) ([]model.Blueprint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]model.Blueprint, 0, len(m.blueprints))
	for _, b := range m.blueprints {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].Title < out[j].Title
	})
	return out, nil
}

// GetBlueprint implementa Store.
func (m *Memory) GetBlueprint(_ context.Context, id string) (*model.Blueprint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.blueprints[id]
	if !ok {
		return nil, fmt.Errorf("leyendo plano: %w", ErrNotFound)
	}
	return &b, nil
}

// UpdateBlueprint implementa Store.
func (m *Memory) UpdateBlueprint(_ context.Context, id string, in BlueprintPatch) (*model.Blueprint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.blueprints[id]
	if !ok {
		return nil, fmt.Errorf("actualizando plano: %w", ErrNotFound)
	}
	if in.Title != nil {
		b.Title = *in.Title
	}
	if in.ImagePath != nil {
		b.ImagePath = *in.ImagePath
	}
	if in.WidthPx != nil {
		b.WidthPx = *in.WidthPx
	}
	if in.HeightPx != nil {
		b.HeightPx = *in.HeightPx
	}
	b.UpdatedAt = time.Now().UTC()
	m.blueprints[id] = b
	return &b, nil
}

// DeleteBlueprint implementa Store: borra en cascada los pines y sus capturas.
func (m *Memory) DeleteBlueprint(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.blueprints[id]; !ok {
		return fmt.Errorf("eliminando plano: %w", ErrNotFound)
	}
	delete(m.blueprints, id)
	for pid, p := range m.pins {
		if p.BlueprintID == id {
			m.deletePinLocked(pid)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Pines
// ---------------------------------------------------------------------------

// CreatePin implementa Store.
func (m *Memory) CreatePin(_ context.Context, in NewPin) (*model.Pin, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if in.Category == "" {
		in.Category = "general"
	}
	if _, ok := m.blueprints[in.BlueprintID]; !ok {
		return nil, fmt.Errorf("creando pin: %w (el plano no existe)", ErrNotFound)
	}
	now := time.Now().UTC()
	p := model.Pin{
		ID: uuid.NewString(), BlueprintID: in.BlueprintID, Label: in.Label,
		NormX: in.NormX, NormY: in.NormY, Category: in.Category, CreatedAt: now, UpdatedAt: now,
	}
	m.pins[p.ID] = p
	return &p, nil
}

// ListPins implementa Store.
func (m *Memory) ListPins(_ context.Context, blueprintID string) ([]model.Pin, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]model.Pin, 0)
	for _, p := range m.pins {
		if p.BlueprintID == blueprintID {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// GetPin implementa Store.
func (m *Memory) GetPin(_ context.Context, id string) (*model.Pin, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pins[id]
	if !ok {
		return nil, fmt.Errorf("leyendo pin: %w", ErrNotFound)
	}
	return &p, nil
}

// UpdatePin implementa Store.
func (m *Memory) UpdatePin(_ context.Context, id string, in PinPatch) (*model.Pin, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pins[id]
	if !ok {
		return nil, fmt.Errorf("actualizando pin: %w", ErrNotFound)
	}
	if in.Label != nil {
		p.Label = *in.Label
	}
	if in.NormX != nil {
		p.NormX = *in.NormX
	}
	if in.NormY != nil {
		p.NormY = *in.NormY
	}
	if in.Category != nil {
		p.Category = *in.Category
	}
	p.UpdatedAt = time.Now().UTC()
	m.pins[id] = p
	return &p, nil
}

// DeletePin implementa Store: borra en cascada las capturas del pin.
func (m *Memory) DeletePin(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.pins[id]; !ok {
		return fmt.Errorf("eliminando pin: %w", ErrNotFound)
	}
	m.deletePinLocked(id)
	return nil
}

// deletePinLocked elimina un pin y sus capturas; el mutex ya debe estar tomado.
func (m *Memory) deletePinLocked(id string) {
	delete(m.pins, id)
	for cid, c := range m.captures {
		if c.PinID == id {
			delete(m.captures, cid)
		}
	}
}

// ---------------------------------------------------------------------------
// Capturas (solo adjuntar)
// ---------------------------------------------------------------------------

// AddCapture implementa Store: crea siempre una fila nueva en el historial del pin.
func (m *Memory) AddCapture(_ context.Context, in NewCapture) (*model.Capture, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	pin, ok := m.pins[in.PinID]
	if !ok {
		return nil, fmt.Errorf("agregando captura: %w (el pin no existe)", ErrNotFound)
	}
	if in.Source == "" {
		in.Source = "upload"
	}
	if in.Orientation < 1 || in.Orientation > 8 {
		in.Orientation = 1
	}
	id := in.ID
	if id == "" {
		id = uuid.NewString()
	}
	if _, exists := m.captures[id]; exists {
		return nil, fmt.Errorf("agregando captura: ya existe una captura con el identificador %s", id)
	}
	m.nextSeq++
	exif := in.Exif
	if exif == nil {
		exif = map[string]any{}
	}
	c := model.Capture{
		ID: id, PinID: in.PinID, BlueprintID: pin.BlueprintID,
		FilePath: in.FilePath, ThumbPath: in.ThumbPath, ThumbWebPPath: in.ThumbWebPPath,
		ThumbWidth: in.ThumbWidth, ThumbHeight: in.ThumbHeight, WidthPx: in.WidthPx, HeightPx: in.HeightPx,
		CapturedAt: in.CapturedAt, Notes: in.Notes, Source: in.Source, Orientation: in.Orientation,
		Latitude: in.Latitude, Longitude: in.Longitude, Exif: exif,
		Seq: m.nextSeq, CreatedAt: time.Now().UTC(),
	}
	m.captures[id] = c
	return &c, nil
}

// ListCaptures implementa Store: orden cronológico ascendente con desempate por orden
// de ingesta.
func (m *Memory) ListCaptures(_ context.Context, pinID string) ([]model.Capture, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]model.Capture, 0)
	for _, c := range m.captures {
		if c.PinID == pinID {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CapturedAt.Equal(out[j].CapturedAt) {
			return out[i].CapturedAt.Before(out[j].CapturedAt)
		}
		return out[i].Seq < out[j].Seq
	})
	return out, nil
}

// GetCapture implementa Store.
func (m *Memory) GetCapture(_ context.Context, id string) (*model.Capture, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.captures[id]
	if !ok {
		return nil, fmt.Errorf("leyendo captura: %w", ErrNotFound)
	}
	return &c, nil
}

// CaptureCount devuelve el número de capturas almacenadas; útil para verificar
// borrados en cascada en las pruebas.
func (m *Memory) CaptureCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.captures)
}

var _ Store = (*Memory)(nil)
var _ Store = (*Postgres)(nil)
