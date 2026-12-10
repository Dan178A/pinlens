package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// dial abre un WebSocket contra el servidor de prueba.
func dial(t *testing.T, srv *httptest.Server, origin string) *websocket.Conn {
	t.Helper()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	conn, resp, err := websocket.DefaultDialer.Dial(url, header)
	if err != nil {
		if resp != nil {
			t.Fatalf("no se pudo conectar (%s): %v", resp.Status, err)
		}
		t.Fatalf("no se pudo conectar: %v", err)
	}
	return conn
}

// waitClients espera a que el hub alcance el número de clientes esperado.
func waitClients(t *testing.T, h *Hub, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if h.ClientCount() == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("el hub tiene %d clientes, se esperaban %d", h.ClientCount(), want)
}

func TestBroadcastReachesRealClient(t *testing.T) {
	h := New(nil)
	srv := httptest.NewServer(h.Handler())
	defer srv.Close()

	conn := dial(t, srv, "")
	defer conn.Close()
	waitClients(t, h, 1)

	h.Broadcast(Event{Type: EventPhotoReady, Data: map[string]any{
		"capture_id": "c-1", "pin_id": "p-1", "thumb_url": "/media/thumbs/c-1.jpg",
	}})

	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("leyendo el evento: %v", err)
	}
	var evt Event
	if err := json.Unmarshal(raw, &evt); err != nil {
		t.Fatalf("el evento no es JSON válido: %v (%s)", err, raw)
	}
	if evt.Type != EventPhotoReady {
		t.Fatalf("tipo de evento = %q", evt.Type)
	}
	data, ok := evt.Data.(map[string]any)
	if !ok || data["capture_id"] != "c-1" {
		t.Fatalf("datos del evento inesperados: %#v", evt.Data)
	}
}

func TestBroadcastReachesAllClients(t *testing.T) {
	h := New(nil)
	srv := httptest.NewServer(h.Handler())
	defer srv.Close()

	var conns []*websocket.Conn
	for i := 0; i < 3; i++ {
		c := dial(t, srv, "")
		defer c.Close()
		conns = append(conns, c)
	}
	waitClients(t, h, 3)

	h.Broadcast(Event{Type: EventPinUpdated, Data: map[string]any{"pin_id": "p"}})
	for i, c := range conns {
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, raw, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("cliente %d no recibió el evento: %v", i, err)
		}
		if !strings.Contains(string(raw), EventPinUpdated) {
			t.Fatalf("cliente %d recibió %s", i, raw)
		}
	}
}

func TestUnregisterOnDisconnect(t *testing.T) {
	h := New(nil)
	srv := httptest.NewServer(h.Handler())
	defer srv.Close()

	conn := dial(t, srv, "")
	waitClients(t, h, 1)
	conn.Close()
	waitClients(t, h, 0)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := h.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown tras desconectar el cliente: %v", err)
	}
}

func TestShutdownClosesConnectedClients(t *testing.T) {
	h := New(nil)
	srv := httptest.NewServer(h.Handler())
	defer srv.Close()

	conn := dial(t, srv, "")
	defer conn.Close()
	waitClients(t, h, 1)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := h.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if got := h.ClientCount(); got != 0 {
		t.Fatalf("tras Shutdown quedan %d clientes", got)
	}
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatalf("el cliente debería haber sido cerrado")
	}

	// Un segundo Shutdown es idempotente.
	if err := h.Shutdown(ctx); err != nil {
		t.Fatalf("segundo Shutdown: %v", err)
	}
}

func TestOriginIsValidated(t *testing.T) {
	h := New([]string{"http://permitido.test"})
	srv := httptest.NewServer(h.Handler())
	defer srv.Close()

	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	header := http.Header{"Origin": {"http://no-permitido.test"}}
	conn, resp, err := websocket.DefaultDialer.Dial(url, header)
	if err == nil {
		conn.Close()
		t.Fatalf("el handshake con un origen no permitido debería fallar")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("se esperaba 403, obtuvo %+v (%v)", resp, err)
	}

	allowed := dial(t, srv, "http://permitido.test")
	allowed.Close()
}
