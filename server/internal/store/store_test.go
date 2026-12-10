package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/local/pinlens-server/internal/inttest"
	"github.com/local/pinlens-server/internal/model"
)

// storeCase es una implementación del contrato que debe superar las mismas pruebas.
type storeCase struct {
	name string
	open func(t *testing.T) Store
}

func storeCases() []storeCase {
	return []storeCase{
		{"memory", func(t *testing.T) Store { return NewMemory() }},
		// La variante de PostgreSQL se omite de forma visible si faltan las URLs de prueba.
		{"postgres", func(t *testing.T) Store { return NewPostgres(inttest.Setup(t)) }},
	}
}

// forEachStore ejecuta la prueba contra cada implementación del contrato.
func forEachStore(t *testing.T, test func(t *testing.T, s Store)) {
	t.Helper()
	for _, c := range storeCases() {
		c := c
		t.Run(c.name, func(t *testing.T) { test(t, c.open(t)) })
	}
}

func mkBlueprint(t *testing.T, s Store) *model.Blueprint {
	t.Helper()
	b, err := s.CreateBlueprint(context.Background(), NewBlueprint{
		Title: "Plano sintético", WidthPx: 1600, HeightPx: 1200,
	})
	if err != nil {
		t.Fatalf("creando el plano de prueba: %v", err)
	}
	return b
}

func mkPin(t *testing.T, s Store, blueprintID string) *model.Pin {
	t.Helper()
	p, err := s.CreatePin(context.Background(), NewPin{
		BlueprintID: blueprintID, Label: "Punto de prueba", NormX: 0.25, NormY: 0.75,
	})
	if err != nil {
		t.Fatalf("creando el pin de prueba: %v", err)
	}
	return p
}

func mustCapture(t *testing.T, s Store, in NewCapture) *model.Capture {
	t.Helper()
	c, err := s.AddCapture(context.Background(), in)
	if err != nil {
		t.Fatalf("agregando captura: %v", err)
	}
	return c
}

func TestBlueprintCRUD(t *testing.T) {
	forEachStore(t, func(t *testing.T, s Store) {
		ctx := context.Background()
		b, err := s.CreateBlueprint(ctx, NewBlueprint{Title: "Plano de prueba", WidthPx: 1920, HeightPx: 1080})
		if err != nil {
			t.Fatalf("CreateBlueprint: %v", err)
		}
		if b.ID == "" || b.Title != "Plano de prueba" || b.WidthPx != 1920 || b.HeightPx != 1080 {
			t.Fatalf("plano inesperado tras crearlo: %+v", b)
		}

		got, err := s.GetBlueprint(ctx, b.ID)
		if err != nil {
			t.Fatalf("GetBlueprint: %v", err)
		}
		if got.ID != b.ID || got.Title != b.Title {
			t.Fatalf("GetBlueprint devolvió %+v, se esperaba %+v", got, b)
		}

		newTitle := "Plano renombrado"
		upd, err := s.UpdateBlueprint(ctx, b.ID, BlueprintPatch{Title: &newTitle})
		if err != nil {
			t.Fatalf("UpdateBlueprint: %v", err)
		}
		if upd.Title != newTitle || upd.WidthPx != 1920 || upd.HeightPx != 1080 {
			t.Fatalf("el parche parcial cambió campos no solicitados: %+v", upd)
		}

		list, err := s.ListBlueprints(ctx)
		if err != nil {
			t.Fatalf("ListBlueprints: %v", err)
		}
		found := false
		for _, x := range list {
			if x.ID == b.ID {
				found = true
			}
		}
		if !found {
			t.Fatalf("ListBlueprints no contiene el plano recién creado")
		}

		if err := s.DeleteBlueprint(ctx, b.ID); err != nil {
			t.Fatalf("DeleteBlueprint: %v", err)
		}
		if _, err := s.GetBlueprint(ctx, b.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetBlueprint tras borrar debería dar ErrNotFound, obtuvo %v", err)
		}
		if err := s.DeleteBlueprint(ctx, b.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("DeleteBlueprint repetido debería dar ErrNotFound, obtiene %v", err)
		}
	})
}

func TestPinCRUD(t *testing.T) {
	forEachStore(t, func(t *testing.T, s Store) {
		ctx := context.Background()
		b := mkBlueprint(t, s)
		p, err := s.CreatePin(ctx, NewPin{
			BlueprintID: b.ID, Label: "Faro oeste", NormX: 0.1, NormY: 0.9, Category: "structural",
		})
		if err != nil {
			t.Fatalf("CreatePin: %v", err)
		}
		if p.ID == "" || p.NormX != 0.1 || p.NormY != 0.9 || p.Category != "structural" {
			t.Fatalf("pin inesperado tras crearlo: %+v", p)
		}

		got, err := s.GetPin(ctx, p.ID)
		if err != nil {
			t.Fatalf("GetPin: %v", err)
		}
		if got.ID != p.ID || got.BlueprintID != b.ID || got.Label != "Faro oeste" {
			t.Fatalf("GetPin devolvió %+v", got)
		}

		// La categoría por defecto es "general".
		defaultPin, err := s.CreatePin(ctx, NewPin{BlueprintID: b.ID, Label: "Sin categoría", NormX: 0.5, NormY: 0.5})
		if err != nil {
			t.Fatalf("CreatePin sin categoría: %v", err)
		}
		if defaultPin.Category != "general" {
			t.Fatalf("categoría por defecto = %q, se esperaba general", defaultPin.Category)
		}

		label := "Faro oeste (revisado)"
		x, y := 0.2, 0.8
		upd, err := s.UpdatePin(ctx, p.ID, PinPatch{Label: &label, NormX: &x, NormY: &y})
		if err != nil {
			t.Fatalf("UpdatePin: %v", err)
		}
		if upd.Label != label || upd.NormX != 0.2 || upd.NormY != 0.8 || upd.Category != "structural" {
			t.Fatalf("UpdatePin devolvió %+v", upd)
		}

		list, err := s.ListPins(ctx, b.ID)
		if err != nil {
			t.Fatalf("ListPins: %v", err)
		}
		if len(list) != 2 {
			t.Fatalf("ListPins devolvió %d pines, se esperaban 2", len(list))
		}

		// Un pin siempre pertenece a un plano existente.
		_, err = s.CreatePin(ctx, NewPin{BlueprintID: "00000000-0000-0000-0000-000000000000", Label: "huérfano", NormX: 0.5, NormY: 0.5})
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("crear un pin en un plano inexistente debería dar ErrNotFound, obtuvo %v", err)
		}

		if err := s.DeletePin(ctx, p.ID); err != nil {
			t.Fatalf("DeletePin: %v", err)
		}
		if _, err := s.GetPin(ctx, p.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetPin tras borrar debería dar ErrNotFound, obtuvo %v", err)
		}
	})
}

func TestCaptureRequiresExistingPin(t *testing.T) {
	forEachStore(t, func(t *testing.T, s Store) {
		_, err := s.AddCapture(context.Background(), NewCapture{
			PinID: "00000000-0000-0000-0000-000000000000", FilePath: "x.jpg", Source: "upload",
		})
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("agregar una captura a un pin inexistente debería dar ErrNotFound, obtuvo %v", err)
		}
	})
}

// TestHistoryIsAppendOnly verifica la regla de historial inmutable: cada foto nueva de
// un pin crea una entrada nueva con su propia captured_at, sin tocar las anteriores.
func TestHistoryIsAppendOnly(t *testing.T) {
	forEachStore(t, func(t *testing.T, s Store) {
		ctx := context.Background()
		pin := mkPin(t, s, mkBlueprint(t, s).ID)

		early := time.Date(2025, 3, 1, 9, 30, 0, 0, time.UTC)
		late := time.Date(2025, 6, 15, 17, 45, 0, 0, time.UTC)
		first := mustCapture(t, s, NewCapture{PinID: pin.ID, FilePath: "/files/uno.jpg", ThumbPath: "/files/uno_thumb.jpg", CapturedAt: late, Notes: "toma inicial"})
		// La segunda foto llega con la misma ruta de archivo de la primera: aún así es
		// una entrada nueva del historial, nunca una actualización de la existente.
		second := mustCapture(t, s, NewCapture{PinID: pin.ID, FilePath: "/files/uno.jpg", ThumbPath: "/files/uno_thumb.jpg", CapturedAt: early, Source: "watch"})

		if first.ID == second.ID {
			t.Fatalf("la segunda captura reutilizó el id de la primera")
		}

		history, err := s.ListCaptures(ctx, pin.ID)
		if err != nil {
			t.Fatalf("ListCaptures: %v", err)
		}
		if len(history) != 2 {
			t.Fatalf("el historial tiene %d entradas, se esperaban 2", len(history))
		}
		// Orden cronológico ascendente aunque se hayan insertado al revés.
		if !history[0].CapturedAt.Equal(early) || history[1].CapturedAt.Equal(early) || !history[1].CapturedAt.Equal(late) {
			t.Fatalf("orden cronológico incorrecto: %v, %v", history[0].CapturedAt, history[1].CapturedAt)
		}
		if history[1].ID != first.ID || history[0].ID != second.ID {
			t.Fatalf("los ids del historial no coinciden con las capturas creadas")
		}

		// La primera captura conserva su fecha y sus notas originales.
		unchanged, err := s.GetCapture(ctx, first.ID)
		if err != nil {
			t.Fatalf("GetCapture de la primera captura: %v", err)
		}
		if !unchanged.CapturedAt.Equal(late) || unchanged.Notes != "toma inicial" {
			t.Fatalf("la primera captura cambió tras agregar otra: %+v", unchanged)
		}

		if _, err := s.GetCapture(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetCapture inexistente debería dar ErrNotFound, obtuvo %v", err)
		}
	})
}

// TestHistoryTieBreakKeepsIngestionOrder cubre capturas con la misma captured_at
// (ráfagas de cámara): conservan el orden en que se ingresaron.
func TestHistoryTieBreakKeepsIngestionOrder(t *testing.T) {
	forEachStore(t, func(t *testing.T, s Store) {
		ctx := context.Background()
		pin := mkPin(t, s, mkBlueprint(t, s).ID)
		same := time.Date(2025, 5, 5, 12, 0, 0, 0, time.UTC)

		inOrder := []string{}
		for _, name := range []string{"c.jpg", "a.jpg", "b.jpg"} {
			c := mustCapture(t, s, NewCapture{PinID: pin.ID, FilePath: name, CapturedAt: same})
			inOrder = append(inOrder, c.ID)
		}
		history, err := s.ListCaptures(ctx, pin.ID)
		if err != nil {
			t.Fatalf("ListCaptures: %v", err)
		}
		for i, c := range history {
			if c.ID != inOrder[i] {
				t.Fatalf("posición %d: se esperaba la captura %v, llegó %v", i, inOrder[i], c.ID)
			}
			if i > 0 && c.Seq <= history[i-1].Seq {
				t.Fatalf("seq no crece con el orden de ingesta: %v luego de %v", c.Seq, history[i-1].Seq)
			}
		}
	})
}

func TestCascadeDeletes(t *testing.T) {
	forEachStore(t, func(t *testing.T, s Store) {
		ctx := context.Background()
		b := mkBlueprint(t, s)
		pin := mkPin(t, s, b.ID)
		c := mustCapture(t, s, NewCapture{PinID: pin.ID, FilePath: "x.jpg", Source: "upload"})

		if err := s.DeletePin(ctx, pin.ID); err != nil {
			t.Fatalf("DeletePin: %v", err)
		}
		if _, err := s.GetCapture(ctx, c.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("borrar el pin debería eliminar su historial en cascada, GetCapture dio %v", err)
		}

		pin2 := mkPin(t, s, b.ID)
		mustCapture(t, s, NewCapture{PinID: pin2.ID, FilePath: "y.jpg", Source: "upload"})
		if err := s.DeleteBlueprint(ctx, b.ID); err != nil {
			t.Fatalf("DeleteBlueprint: %v", err)
		}
		pins, err := s.ListPins(ctx, b.ID)
		if err != nil || len(pins) != 0 {
			t.Fatalf("borrar el plano debería eliminar sus pines en cascada: %d pines, err=%v", len(pins), err)
		}
		if _, err := s.GetPin(ctx, pin2.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("el pin debería haber desaparecido con su plano, GetPin dio %v", err)
		}
	})
}

// TestPostgresNormalizedRangeIsEnforcedByDatabase comprueba que la base de datos,
// además de la API, rechaza coordenadas normalizadas fuera de 0..1.
func TestPostgresNormalizedRangeIsEnforcedByDatabase(t *testing.T) {
	pool := inttest.ExecPool(t)
	ctx := context.Background()
	s := NewPostgres(pool)
	b := mkBlueprint(t, s)

	for _, tc := range []struct{ name, sql string }{
		{"norm_x mayor que 1", `INSERT INTO spatial_pin (blueprint_id, label, norm_x, norm_y) VALUES ($1::uuid, 'x', 1.0001, 0.5)`},
		{"norm_x negativo", `INSERT INTO spatial_pin (blueprint_id, label, norm_x, norm_y) VALUES ($1::uuid, 'x', -0.0001, 0.5)`},
		{"norm_y mayor que 1", `INSERT INTO spatial_pin (blueprint_id, label, norm_x, norm_y) VALUES ($1::uuid, 'x', 0.5, 1.5)`},
		{"norm_y negativo", `INSERT INTO spatial_pin (blueprint_id, label, norm_x, norm_y) VALUES ($1::uuid, 'x', 0.5, -0.5)`},
		{"norm_x NaN", `INSERT INTO spatial_pin (blueprint_id, label, norm_x, norm_y) VALUES ($1::uuid, 'x', 'NaN'::float8, 0.5)`},
	} {
		_, err := pool.Exec(ctx, tc.sql, b.ID)
		if !inttest.IsSQLState(err, "23514") {
			t.Fatalf("%s: se esperaba una violación de CHECK, obtuvo %v", tc.name, err)
		}
	}

	// Los extremos del rango sí son válidos.
	for _, c := range [][2]float64{{0, 0}, {1, 1}, {0, 1}} {
		if _, err := pool.Exec(ctx, `INSERT INTO spatial_pin (blueprint_id, label, norm_x, norm_y) VALUES ($1::uuid, 'extremo', $2, $3)`,
			b.ID, c[0], c[1]); err != nil {
			t.Fatalf("el rango 0..1 debería aceptar (%v, %v): %v", c[0], c[1], err)
		}
	}
}
