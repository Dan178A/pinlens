package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/local/pinlens-server/internal/hub"
	"github.com/local/pinlens-server/internal/store"
)

type blueprintRequest struct {
	Title     string `json:"title"`
	ImagePath string `json:"image_path"`
	WidthPx   int    `json:"width_px"`
	HeightPx  int    `json:"height_px"`
}

type blueprintPatchRequest struct {
	Title     *string `json:"title"`
	ImagePath *string `json:"image_path"`
	WidthPx   *int    `json:"width_px"`
	HeightPx  *int    `json:"height_px"`
}

// handleHealth ya está en api.go.

func (s *Server) listBlueprints(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListBlueprints(r.Context())
	if err != nil {
		s.handleStoreError(w, err, "la lista de planos")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) createBlueprint(w http.ResponseWriter, r *http.Request) {
	var req blueprintRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		writeError(w, http.StatusBadRequest, "title es obligatorio")
		return
	}
	if req.WidthPx <= 0 || req.HeightPx <= 0 {
		writeError(w, http.StatusBadRequest, "width_px y height_px deben ser mayores que 0")
		return
	}
	b, err := s.store.CreateBlueprint(r.Context(), store.NewBlueprint{
		Title: req.Title, ImagePath: req.ImagePath, WidthPx: req.WidthPx, HeightPx: req.HeightPx,
	})
	if err != nil {
		s.handleStoreError(w, err, "el plano")
		return
	}
	s.hub.Broadcast(hub.Event{Type: hub.EventBlueprintNew, Data: b})
	writeJSON(w, http.StatusCreated, b)
}

func (s *Server) getBlueprint(w http.ResponseWriter, r *http.Request) {
	id, ok := s.blueprintID(w, r)
	if !ok {
		return
	}
	b, err := s.store.GetBlueprint(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err, "el plano")
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) updateBlueprint(w http.ResponseWriter, r *http.Request) {
	id, ok := s.blueprintID(w, r)
	if !ok {
		return
	}
	var req blueprintPatchRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Title != nil {
		trimmed := strings.TrimSpace(*req.Title)
		if trimmed == "" {
			writeError(w, http.StatusBadRequest, "title no puede quedar vacío")
			return
		}
		req.Title = &trimmed
	}
	if req.WidthPx != nil && *req.WidthPx <= 0 {
		writeError(w, http.StatusBadRequest, "width_px debe ser mayor que 0")
		return
	}
	if req.HeightPx != nil && *req.HeightPx <= 0 {
		writeError(w, http.StatusBadRequest, "height_px debe ser mayor que 0")
		return
	}
	b, err := s.store.UpdateBlueprint(r.Context(), id, store.BlueprintPatch{
		Title: req.Title, ImagePath: req.ImagePath, WidthPx: req.WidthPx, HeightPx: req.HeightPx,
	})
	if err != nil {
		s.handleStoreError(w, err, "el plano")
		return
	}
	s.hub.Broadcast(hub.Event{Type: hub.EventBlueprintNew, Data: b})
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) deleteBlueprint(w http.ResponseWriter, r *http.Request) {
	id, ok := s.blueprintID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteBlueprint(r.Context(), id); err != nil {
		s.handleStoreError(w, err, "el plano")
		return
	}
	s.hub.Broadcast(hub.Event{Type: hub.EventPinDeleted, Data: map[string]string{"blueprint_id": id}})
	w.WriteHeader(http.StatusNoContent)
}

// blueprintID valida el identificador de la ruta y escribe 400 si no es un UUID.
func (s *Server) blueprintID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := chi.URLParam(r, "blueprintID")
	if !validID(id) {
		writeError(w, http.StatusBadRequest, "identificador de plano inválido")
		return "", false
	}
	return id, true
}

// listPins devuelve los pines de un plano. Un plano inexistente da 404; uno sin
// pines devuelve una lista vacía.
func (s *Server) listPins(w http.ResponseWriter, r *http.Request) {
	id, ok := s.blueprintID(w, r)
	if !ok {
		return
	}
	if _, err := s.store.GetBlueprint(r.Context(), id); err != nil {
		s.handleStoreError(w, err, "el plano")
		return
	}
	pins, err := s.store.ListPins(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err, "los pines")
		return
	}
	writeJSON(w, http.StatusOK, pins)
}

type pinRequest struct {
	Label    string   `json:"label"`
	NormX    *float64 `json:"norm_x"`
	NormY    *float64 `json:"norm_y"`
	Category string   `json:"category"`
}

type pinPatchRequest struct {
	Label    *string  `json:"label"`
	NormX    *float64 `json:"norm_x"`
	NormY    *float64 `json:"norm_y"`
	Category *string  `json:"category"`
}

func (s *Server) createPin(w http.ResponseWriter, r *http.Request) {
	blueprintID, ok := s.blueprintID(w, r)
	if !ok {
		return
	}
	var req pinRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Label = strings.TrimSpace(req.Label)
	if req.Label == "" {
		writeError(w, http.StatusBadRequest, "label es obligatorio")
		return
	}
	if req.NormX == nil || req.NormY == nil {
		writeError(w, http.StatusBadRequest, "norm_x y norm_y son obligatorios")
		return
	}
	if err := validateNorm("norm_x", *req.NormX); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateNorm("norm_y", *req.NormY); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	category := strings.TrimSpace(req.Category)
	if category == "" {
		category = "general"
	}
	pin, err := s.store.CreatePin(r.Context(), store.NewPin{
		BlueprintID: blueprintID, Label: req.Label,
		NormX: *req.NormX, NormY: *req.NormY, Category: category,
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "el plano no existe")
			return
		}
		s.handleStoreError(w, err, "el pin")
		return
	}
	s.hub.Broadcast(hub.Event{Type: hub.EventPinCreated, Data: pin})
	writeJSON(w, http.StatusCreated, pin)
}
