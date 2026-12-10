package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/local/pinlens-server/internal/hub"
	"github.com/local/pinlens-server/internal/store"
)

func (s *Server) pinID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := chi.URLParam(r, "pinID")
	if !validID(id) {
		writeError(w, http.StatusBadRequest, "identificador de pin inválido")
		return "", false
	}
	return id, true
}

func (s *Server) getPin(w http.ResponseWriter, r *http.Request) {
	id, ok := s.pinID(w, r)
	if !ok {
		return
	}
	pin, err := s.store.GetPin(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err, "el pin")
		return
	}
	writeJSON(w, http.StatusOK, pin)
}

func (s *Server) updatePin(w http.ResponseWriter, r *http.Request) {
	id, ok := s.pinID(w, r)
	if !ok {
		return
	}
	var req pinPatchRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Label != nil {
		trimmed := strings.TrimSpace(*req.Label)
		if trimmed == "" {
			writeError(w, http.StatusBadRequest, "label no puede quedar vacío")
			return
		}
		req.Label = &trimmed
	}
	// Las coordenadas fuera de 0..1 se rechazan; nunca se recortan.
	if req.NormX != nil {
		if err := validateNorm("norm_x", *req.NormX); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.NormY != nil {
		if err := validateNorm("norm_y", *req.NormY); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.Category != nil {
		trimmed := strings.TrimSpace(*req.Category)
		if trimmed == "" {
			trimmed = "general"
		}
		req.Category = &trimmed
	}

	pin, err := s.store.UpdatePin(r.Context(), id, store.PinPatch{
		Label: req.Label, NormX: req.NormX, NormY: req.NormY, Category: req.Category,
	})
	if err != nil {
		s.handleStoreError(w, err, "el pin")
		return
	}
	s.hub.Broadcast(hub.Event{Type: hub.EventPinUpdated, Data: pin})
	writeJSON(w, http.StatusOK, pin)
}

func (s *Server) deletePin(w http.ResponseWriter, r *http.Request) {
	id, ok := s.pinID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeletePin(r.Context(), id); err != nil {
		s.handleStoreError(w, err, "el pin")
		return
	}
	s.hub.Broadcast(hub.Event{Type: hub.EventPinDeleted, Data: map[string]string{"pin_id": id}})
	w.WriteHeader(http.StatusNoContent)
}

// listCaptures devuelve el historial completo del pin, ordenado por captured_at.
func (s *Server) listCaptures(w http.ResponseWriter, r *http.Request) {
	id, ok := s.pinID(w, r)
	if !ok {
		return
	}
	if _, err := s.store.GetPin(r.Context(), id); err != nil {
		s.handleStoreError(w, err, "el pin")
		return
	}
	captures, err := s.store.ListCaptures(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err, "el historial del pin")
		return
	}
	writeJSON(w, http.StatusOK, captures)
}

func (s *Server) getCapture(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "captureID")
	if !validID(id) {
		writeError(w, http.StatusBadRequest, "identificador de captura inválido")
		return
	}
	c, err := s.store.GetCapture(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "la captura no existe")
			return
		}
		s.handleStoreError(w, err, "la captura")
		return
	}
	writeJSON(w, http.StatusOK, c)
}
