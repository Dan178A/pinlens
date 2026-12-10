package api

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/local/pinlens-server/internal/ingest"
	"github.com/local/pinlens-server/internal/store"
)

// uploadToPin atiende POST /api/pins/{pinID}/captures.
func (s *Server) uploadToPin(w http.ResponseWriter, r *http.Request) {
	pinID, ok := s.pinID(w, r)
	if !ok {
		return
	}
	s.receiveUpload(w, r, pinID)
}

// uploadCapture atiende POST /api/uploads, donde el pin llega en el campo pin_id.
func (s *Server) uploadCapture(w http.ResponseWriter, r *http.Request) {
	s.receiveUpload(w, r, "")
}

// receiveUpload valida y encola una foto. La respuesta es 202: el procesamiento
// (EXIF, miniaturas, registro) ocurre en el worker pool y se notifica por WebSocket.
func (s *Server) receiveUpload(w http.ResponseWriter, r *http.Request, pinID string) {
	r.Body = http.MaxBytesReader(w, r.Body, s.maxUploadBytes)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "la imagen supera el tamaño máximo permitido")
			return
		}
		writeError(w, http.StatusBadRequest, "formulario multipart inválido: "+err.Error())
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	if pinID == "" {
		pinID = strings.TrimSpace(r.FormValue("pin_id"))
	}
	if !validID(pinID) {
		writeError(w, http.StatusBadRequest, "pin_id es obligatorio y debe ser un UUID válido")
		return
	}
	if _, err := s.store.GetPin(r.Context(), pinID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "el pin no existe")
			return
		}
		s.handleStoreError(w, err, "el pin")
		return
	}

	file, header, err := r.FormFile("photo")
	if err != nil {
		file, header, err = r.FormFile("file")
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, `falta el archivo de la foto (campo "photo")`)
		return
	}
	defer file.Close()

	probe := make([]byte, 512)
	n, readErr := io.ReadFull(file, probe)
	if readErr != nil && !errors.Is(readErr, io.ErrUnexpectedEOF) && !errors.Is(readErr, io.EOF) {
		writeError(w, http.StatusBadRequest, "no se pudo leer la imagen: "+readErr.Error())
		return
	}
	contentType := http.DetectContentType(probe[:n])
	if !supportedImageType(contentType) {
		writeError(w, http.StatusBadRequest, "formato de imagen no soportado: "+contentType)
		return
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudo rebobinar la imagen")
		return
	}

	ext := safeImageExt(header.Filename)
	tmp, err := os.CreateTemp(filepath.Join(s.dataDir, "tmp"), "upload-*"+ext)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudo preparar la subida")
		return
	}
	tmpName := tmp.Name()
	if _, err := io.Copy(tmp, file); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		writeError(w, http.StatusBadRequest, "no se pudo guardar la imagen: "+err.Error())
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		writeError(w, http.StatusInternalServerError, "no se pudo cerrar el archivo temporal")
		return
	}

	originalName := filepath.Base(header.Filename)
	if originalName == "" || originalName == "." {
		originalName = "foto" + ext
	}
	err = s.ingest.Enqueue(ingest.Job{
		Path: tmpName, PinID: pinID, Source: "upload", OriginalName: originalName, RemoveSource: true,
	})
	if err != nil {
		_ = os.Remove(tmpName)
		if errors.Is(err, ingest.ErrQueueFull) {
			writeError(w, http.StatusServiceUnavailable, "la cola de ingesta está llena; reintenta en unos segundos")
			return
		}
		if errors.Is(err, ingest.ErrClosed) {
			writeError(w, http.StatusServiceUnavailable, "la ingesta está detenida")
			return
		}
		writeError(w, http.StatusInternalServerError, "no se pudo encolar la imagen")
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{
		"status": "en_cola", "pin_id": pinID, "original_name": originalName,
	})
}

func supportedImageType(contentType string) bool {
	switch contentType {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return true
	}
	return false
}

func safeImageExt(name string) string {
	switch ext := strings.ToLower(filepath.Ext(name)); ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp":
		return ext
	}
	return ".jpg"
}
