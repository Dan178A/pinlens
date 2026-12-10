package api

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/local/pinlens-server/internal/hub"
	"github.com/local/pinlens-server/internal/ingest"
	"github.com/local/pinlens-server/internal/model"
	"github.com/local/pinlens-server/internal/store"
)

// fakeIngest registra los trabajos encolados para inspeccionarlos en las pruebas.
type fakeIngest struct {
	mu   sync.Mutex
	jobs []ingest.Job
	err  error
}

func (f *fakeIngest) Enqueue(job ingest.Job) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.jobs = append(f.jobs, job)
	return nil
}

func (f *fakeIngest) lastJob(t *testing.T) ingest.Job {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.jobs) == 0 {
		t.Fatalf("no se encoló ningún trabajo")
	}
	return f.jobs[len(f.jobs)-1]
}

type testEnv struct {
	srv    *httptest.Server
	mem    *store.Memory
	ingest *fakeIngest
	hub    *hub.Hub
	data   string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	mem := store.NewMemory()
	ing := &fakeIngest{}
	h := hub.New(nil)
	data := t.TempDir()
	s, err := New(Options{
		Store: mem, Ingest: ing, Hub: h, DataDir: data,
		AllowedOrigins: []string{"http://localhost:3106"},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return &testEnv{srv: srv, mem: mem, ingest: ing, hub: h, data: data}
}

func (e *testEnv) doJSON(t *testing.T, method, path string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("serializando el cuerpo: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, reader)
	if err != nil {
		t.Fatalf("creando la petición: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("leyendo la respuesta: %v", err)
	}
	return resp.StatusCode, raw
}

func (e *testEnv) createBlueprint(t *testing.T) model.Blueprint {
	t.Helper()
	status, raw := e.doJSON(t, http.MethodPost, "/api/blueprints", map[string]any{
		"title": "Plano sintético", "width_px": 1600, "height_px": 1200,
	})
	if status != http.StatusCreated {
		t.Fatalf("creando plano: %d %s", status, raw)
	}
	var b model.Blueprint
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatalf("respuesta de plano inválida: %v", err)
	}
	return b
}

func (e *testEnv) createPin(t *testing.T, blueprintID string, x, y float64) model.Pin {
	t.Helper()
	status, raw := e.doJSON(t, http.MethodPost, "/api/blueprints/"+blueprintID+"/pins", map[string]any{
		"label": "Pin", "norm_x": x, "norm_y": y,
	})
	if status != http.StatusCreated {
		t.Fatalf("creando pin: %d %s", status, raw)
	}
	var p model.Pin
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("respuesta de pin inválida: %v", err)
	}
	return p
}

func decodeInto[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("respuesta inválida (%s): %v", raw, err)
	}
	return v
}

func TestHealth(t *testing.T) {
	env := newTestEnv(t)
	status, raw := env.doJSON(t, http.MethodGet, "/health", nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"ok"`) {
		t.Fatalf("health: %d %s", status, raw)
	}
}

func TestBlueprintCRUD(t *testing.T) {
	env := newTestEnv(t)
	b := env.createBlueprint(t)

	status, raw := env.doJSON(t, http.MethodGet, "/api/blueprints", nil)
	if status != http.StatusOK {
		t.Fatalf("listando planos: %d %s", status, raw)
	}
	list := decodeInto[[]model.Blueprint](t, raw)
	if len(list) != 1 || list[0].ID != b.ID {
		t.Fatalf("lista de planos inesperada: %+v", list)
	}

	status, raw = env.doJSON(t, http.MethodPatch, "/api/blueprints/"+b.ID, map[string]any{"title": "Renombrado"})
	if status != http.StatusOK {
		t.Fatalf("parcheando plano: %d %s", status, raw)
	}
	updated := decodeInto[model.Blueprint](t, raw)
	if updated.Title != "Renombrado" || updated.WidthPx != 1600 {
		t.Fatalf("plano actualizado inesperado: %+v", updated)
	}

	status, _ = env.doJSON(t, http.MethodDelete, "/api/blueprints/"+b.ID, nil)
	if status != http.StatusNoContent {
		t.Fatalf("borrando plano: %d", status)
	}
	status, _ = env.doJSON(t, http.MethodGet, "/api/blueprints/"+b.ID, nil)
	if status != http.StatusNotFound {
		t.Fatalf("el plano borrado debería dar 404, obtuvo %d", status)
	}
}

func TestBlueprintValidation(t *testing.T) {
	env := newTestEnv(t)
	for _, body := range []map[string]any{
		{"width_px": 100, "height_px": 100},
		{"title": "   ", "width_px": 100, "height_px": 100},
		{"title": "x", "width_px": 0, "height_px": 100},
		{"title": "x", "width_px": 100, "height_px": -4},
	} {
		status, raw := env.doJSON(t, http.MethodPost, "/api/blueprints", body)
		if status != http.StatusBadRequest {
			t.Fatalf("se esperaba 400 para %+v, obtuvo %d %s", body, status, raw)
		}
	}
}

func TestPinNormalizedCoordinates(t *testing.T) {
	env := newTestEnv(t)
	b := env.createBlueprint(t)

	// Los extremos del rango son válidos.
	for _, c := range [][2]float64{{0, 0}, {1, 1}, {0, 1}, {1, 0}} {
		env.createPin(t, b.ID, c[0], c[1])
	}

	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"norm_x fuera de rango", map[string]any{"label": "x", "norm_x": 1.0001, "norm_y": 0.5}},
		{"norm_y fuera de rango", map[string]any{"label": "x", "norm_x": 0.5, "norm_y": -0.01}},
		{"norm_x ausente", map[string]any{"label": "x", "norm_y": 0.5}},
		{"norm_y ausente", map[string]any{"label": "x", "norm_x": 0.5}},
		{"label ausente", map[string]any{"norm_x": 0.5, "norm_y": 0.5}},
	} {
		status, raw := env.doJSON(t, http.MethodPost, "/api/blueprints/"+b.ID+"/pins", tc.body)
		if status != http.StatusBadRequest {
			t.Fatalf("%s: se esperaba 400, obtuvo %d %s", tc.name, status, raw)
		}
	}

	// Un PATCH fuera de rango no debe modificar el pin existente.
	p := env.createPin(t, b.ID, 0.25, 0.75)
	status, raw := env.doJSON(t, http.MethodPatch, "/api/pins/"+p.ID, map[string]any{"norm_x": 2})
	if status != http.StatusBadRequest {
		t.Fatalf("PATCH fuera de rango: se esperaba 400, obtuvo %d %s", status, raw)
	}
	_, raw = env.doJSON(t, http.MethodGet, "/api/pins/"+p.ID, nil)
	unchanged := decodeInto[model.Pin](t, raw)
	if unchanged.NormX != 0.25 || unchanged.NormY != 0.75 {
		t.Fatalf("el pin cambió pese al rechazo: %+v", unchanged)
	}

	status, raw = env.doJSON(t, http.MethodPatch, "/api/pins/"+p.ID, map[string]any{"norm_x": 1, "norm_y": 0})
	if status != http.StatusOK {
		t.Fatalf("PATCH válido: %d %s", status, raw)
	}
	if got := decodeInto[model.Pin](t, raw); got.NormX != 1 || got.NormY != 0 {
		t.Fatalf("coordenadas no aplicadas: %+v", got)
	}
}

func TestPinRequiresExistingBlueprint(t *testing.T) {
	env := newTestEnv(t)
	status, _ := env.doJSON(t, http.MethodPost, "/api/blueprints/00000000-0000-0000-0000-000000000000/pins",
		map[string]any{"label": "x", "norm_x": 0.5, "norm_y": 0.5})
	if status != http.StatusNotFound {
		t.Fatalf("se esperaba 404, obtuvo %d", status)
	}
	status, _ = env.doJSON(t, http.MethodPost, "/api/blueprints/no-es-uuid/pins",
		map[string]any{"label": "x", "norm_x": 0.5, "norm_y": 0.5})
	if status != http.StatusBadRequest {
		t.Fatalf("se esperaba 400 para un id inválido, obtuvo %d", status)
	}
}

func TestHistoryIsOrderedByCapturedAt(t *testing.T) {
	env := newTestEnv(t)
	b := env.createBlueprint(t)
	p := env.createPin(t, b.ID, 0.5, 0.5)

	early := time.Date(2024, 1, 10, 8, 0, 0, 0, time.UTC)
	late := time.Date(2025, 9, 2, 18, 30, 0, 0, time.UTC)
	// Se insertan al revés a propósito.
	if _, err := env.mem.AddCapture(context.Background(), store.NewCapture{PinID: p.ID, FilePath: "late.jpg", CapturedAt: late}); err != nil {
		t.Fatalf("AddCapture late: %v", err)
	}
	if _, err := env.mem.AddCapture(context.Background(), store.NewCapture{PinID: p.ID, FilePath: "early.jpg", CapturedAt: early}); err != nil {
		t.Fatalf("AddCapture early: %v", err)
	}

	for _, path := range []string{"/api/pins/" + p.ID + "/captures", "/api/pins/" + p.ID + "/history"} {
		status, raw := env.doJSON(t, http.MethodGet, path, nil)
		if status != http.StatusOK {
			t.Fatalf("%s: %d %s", path, status, raw)
		}
		history := decodeInto[[]model.Capture](t, raw)
		if len(history) != 2 {
			t.Fatalf("%s: %d capturas", path, len(history))
		}
		if !history[0].CapturedAt.Equal(early) || !history[1].CapturedAt.Equal(late) {
			t.Fatalf("%s: orden incorrecto: %v, %v", path, history[0].CapturedAt, history[1].CapturedAt)
		}
	}

	status, _ := env.doJSON(t, http.MethodGet, "/api/pins/00000000-0000-0000-0000-000000000000/captures", nil)
	if status != http.StatusNotFound {
		t.Fatalf("un pin inexistente debería dar 404, obtuvo %d", status)
	}
}

func pngPayload(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 4), G: uint8(y * 5), B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("codificando PNG: %v", err)
	}
	return buf.Bytes()
}

func multipartRequest(t *testing.T, method, url, field, filename string, payload []byte, extra map[string]string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range extra {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatalf("escribiendo campo %s: %v", k, err)
		}
	}
	if field != "" {
		fw, err := mw.CreateFormFile(field, filename)
		if err != nil {
			t.Fatalf("creando el campo de archivo: %v", err)
		}
		if _, err := fw.Write(payload); err != nil {
			t.Fatalf("escribiendo el archivo: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("cerrando el multipart: %v", err)
	}
	req, err := http.NewRequest(method, url, &body)
	if err != nil {
		t.Fatalf("creando la petición: %v", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func doRequest(t *testing.T, req *http.Request) (int, []byte) {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("ejecutando la petición: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func TestUploadEnqueuesNonBlockingJob(t *testing.T) {
	env := newTestEnv(t)
	b := env.createBlueprint(t)
	p := env.createPin(t, b.ID, 0.3, 0.4)

	req := multipartRequest(t, http.MethodPost, env.srv.URL+"/api/pins/"+p.ID+"/captures",
		"photo", "fachada.png", pngPayload(t), nil)
	status, raw := doRequest(t, req)
	if status != http.StatusAccepted {
		t.Fatalf("subida: se esperaba 202, obtuvo %d %s", status, raw)
	}
	job := env.ingest.lastJob(t)
	if job.PinID != p.ID || job.Source != "upload" || !job.RemoveSource || job.OriginalName != "fachada.png" {
		t.Fatalf("trabajo encolado inesperado: %+v", job)
	}
	if _, err := os.Stat(job.Path); err != nil {
		t.Fatalf("el temporal de subida no existe: %v", err)
	}
}

func TestUploadViaGenericEndpoint(t *testing.T) {
	env := newTestEnv(t)
	b := env.createBlueprint(t)
	p := env.createPin(t, b.ID, 0.3, 0.4)

	req := multipartRequest(t, http.MethodPost, env.srv.URL+"/api/uploads",
		"photo", "foto.png", pngPayload(t), map[string]string{"pin_id": p.ID})
	status, raw := doRequest(t, req)
	if status != http.StatusAccepted {
		t.Fatalf("subida genérica: %d %s", status, raw)
	}
	if job := env.ingest.lastJob(t); job.PinID != p.ID {
		t.Fatalf("pin del trabajo: %q", job.PinID)
	}
}

func TestUploadValidation(t *testing.T) {
	env := newTestEnv(t)
	b := env.createBlueprint(t)
	p := env.createPin(t, b.ID, 0.3, 0.4)

	// Pin inexistente.
	req := multipartRequest(t, http.MethodPost, env.srv.URL+"/api/pins/00000000-0000-0000-0000-000000000000/captures",
		"photo", "x.png", pngPayload(t), nil)
	if status, _ := doRequest(t, req); status != http.StatusNotFound {
		t.Fatalf("pin inexistente: %d", status)
	}

	// Archivo que no es imagen.
	req = multipartRequest(t, http.MethodPost, env.srv.URL+"/api/pins/"+p.ID+"/captures",
		"photo", "notas.txt", []byte("texto plano"), nil)
	if status, _ := doRequest(t, req); status != http.StatusBadRequest {
		t.Fatalf("archivo no imagen: %d", status)
	}

	// Falta el archivo.
	req = multipartRequest(t, http.MethodPost, env.srv.URL+"/api/pins/"+p.ID+"/captures",
		"", "", nil, nil)
	if status, _ := doRequest(t, req); status != http.StatusBadRequest {
		t.Fatalf("falta el archivo: %d", status)
	}

	// Cola llena.
	env.ingest.mu.Lock()
	env.ingest.err = ingest.ErrQueueFull
	env.ingest.mu.Unlock()
	req = multipartRequest(t, http.MethodPost, env.srv.URL+"/api/pins/"+p.ID+"/captures",
		"photo", "foto.png", pngPayload(t), nil)
	if status, _ := doRequest(t, req); status != http.StatusServiceUnavailable {
		t.Fatalf("cola llena: se esperaba 503, obtuvo %d", status)
	}
}

func TestCORS(t *testing.T) {
	env := newTestEnv(t)
	req, _ := http.NewRequest(http.MethodOptions, env.srv.URL+"/api/blueprints", nil)
	req.Header.Set("Origin", "http://localhost:3106")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight: %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "http://localhost:3106" {
		t.Fatalf("Access-Control-Allow-Origin = %q", got)
	}

	req, _ = http.NewRequest(http.MethodGet, env.srv.URL+"/health", nil)
	req.Header.Set("Origin", "http://malicioso.test")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET CORS: %v", err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("un origen no permitido recibió %q", got)
	}
}

func TestMediaServing(t *testing.T) {
	env := newTestEnv(t)
	if err := os.MkdirAll(filepath.Join(env.data, "thumbs"), 0o755); err != nil {
		t.Fatalf("creando thumbs: %v", err)
	}
	if err := os.WriteFile(filepath.Join(env.data, "thumbs", "x.jpg"), []byte("jpeg-sintetico"), 0o644); err != nil {
		t.Fatalf("escribiendo media: %v", err)
	}
	resp, err := http.Get(env.srv.URL + "/media/thumbs/x.jpg")
	if err != nil {
		t.Fatalf("GET media: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(raw) != "jpeg-sintetico" {
		t.Fatalf("media: %d %s", resp.StatusCode, raw)
	}
	if resp, err := http.Get(env.srv.URL + "/media/no-existe.jpg"); err == nil {
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("media inexistente: %d", resp.StatusCode)
		}
	}
}

func TestWebSocketReceivesPinCreated(t *testing.T) {
	env := newTestEnv(t)
	wsURL := "ws" + strings.TrimPrefix(env.srv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("conectando al WebSocket: %v", err)
	}
	defer conn.Close()

	deadline := time.Now().Add(3 * time.Second)
	for env.hub.ClientCount() != 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if env.hub.ClientCount() != 1 {
		t.Fatalf("el cliente no se registró en el hub")
	}

	b := env.createBlueprint(t)
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("leyendo el evento: %v", err)
	}
	if !strings.Contains(string(raw), hub.EventBlueprintNew) {
		t.Fatalf("evento inesperado: %s", raw)
	}

	env.createPin(t, b.ID, 0.2, 0.3)
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, raw, err = conn.ReadMessage()
	if err != nil {
		t.Fatalf("leyendo el evento de pin: %v", err)
	}
	if !strings.Contains(string(raw), hub.EventPinCreated) {
		t.Fatalf("evento de pin inesperado: %s", raw)
	}
}

func TestInvalidIDsReturn400(t *testing.T) {
	env := newTestEnv(t)
	for _, path := range []string{
		"/api/blueprints/no-uuid",
		"/api/pins/no-uuid",
		"/api/captures/no-uuid",
	} {
		if status, _ := env.doJSON(t, http.MethodGet, path, nil); status != http.StatusBadRequest {
			t.Fatalf("%s: se esperaba 400, obtuvo %d", path, status)
		}
	}
}

func TestNewValidatesOptions(t *testing.T) {
	if _, err := New(Options{}); err == nil {
		t.Fatalf("New sin opciones debería fallar")
	}
	mem := store.NewMemory()
	h := hub.New(nil)
	if _, err := New(Options{Store: mem, Hub: h, DataDir: t.TempDir()}); err == nil {
		t.Fatalf("New sin ingesta debería fallar")
	}
}
