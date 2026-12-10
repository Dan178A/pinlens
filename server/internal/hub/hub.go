// Package hub implementa el hub WebSocket de PinLens: registra y desregistra
// clientes y difunde eventos cuando la ingesta termina de procesar una foto.
//
// El diseño sigue el patrón de un bucle de escritura por cliente con una cola
// acotada: un cliente lento nunca bloquea al resto. Además del canal de datos hay un
// canal done que cierra las dos bombas, de modo que un cliente desconectado no deja
// goroutines vivas.
package hub

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Nombre de los eventos que difunde el hub. El cliente web usa estos mismos valores.
const (
	EventPhotoReady   = "photo_ready"
	EventPhotoFailed  = "photo_failed"
	EventPinUpdated   = "pin_updated"
	EventPinCreated   = "pin_created"
	EventPinDeleted   = "pin_deleted"
	EventBlueprintNew = "blueprint_updated"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = (pongWait * 9) / 10
	maxMessageSize = 4 << 10
	clientQueue    = 32
)

// Event es el sobre que viaja por el WebSocket.
type Event struct {
	Type string `json:"type"`
	Data any    `json:"data,omitempty"`
}

// Hub mantiene el conjunto de clientes conectados.
type Hub struct {
	mu             sync.RWMutex
	clients        map[*client]struct{}
	closed         bool
	allowedOrigins map[string]struct{}
	upgrader       websocket.Upgrader
	writeWait      time.Duration
	pongWait       time.Duration
	pingPeriod     time.Duration
	wg             sync.WaitGroup
}

// New crea un hub. allowedOrigins son los orígenes de navegador autorizados para el
// handshake; si la lista está vacía se aceptan todos (útil en pruebas y en
// despliegues detrás de un proxy que ya valida el origen).
func New(allowedOrigins []string) *Hub {
	origins := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if o != "" {
			origins[o] = struct{}{}
		}
	}
	h := &Hub{
		clients:        map[*client]struct{}{},
		allowedOrigins: origins,
		writeWait:      writeWait,
		pongWait:       pongWait,
		pingPeriod:     pingPeriod,
	}
	h.upgrader = websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 1024,
		CheckOrigin:     h.checkOrigin,
	}
	return h
}

func (h *Hub) checkOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // clientes que no son navegador (pruebas, herramientas)
	}
	if len(h.allowedOrigins) == 0 {
		return true
	}
	_, ok := h.allowedOrigins[origin]
	return ok
}

// Handler devuelve el http.Handler que atiende el handshake WebSocket.
func (h *Hub) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := h.upgrader.Upgrade(w, r, nil)
		if err != nil {
			// Upgrade ya escribió la respuesta de error.
			return
		}
		c := &client{conn: conn, send: make(chan []byte, clientQueue), done: make(chan struct{})}
		if !h.register(c) {
			_ = conn.Close()
			return
		}
		go func() {
			defer h.wg.Done()
			h.writePump(c)
		}()
		defer h.wg.Done()
		h.readPump(c) // bloquea hasta que el cliente se desconecta
	})
}

func (h *Hub) register(c *client) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	h.clients[c] = struct{}{}
	// El contador se incrementa bajo el mismo mutex que cierra el hub, así que
	// Shutdown nunca observa un Add después de empezar a esperar.
	h.wg.Add(2)
	return true
}

func (h *Hub) unregister(c *client) {
	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
	}
	h.mu.Unlock()
	c.close()
}

func (h *Hub) readPump(c *client) {
	defer func() {
		h.unregister(c)
	}()
	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(h.pongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(h.pongWait))
	})
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
		// Los mensajes del cliente no se usan todavía: el canal es de solo difusión.
	}
}

func (h *Hub) writePump(c *client) {
	ticker := time.NewTicker(h.pingPeriod)
	defer ticker.Stop()
	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(h.writeWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, nil)
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(h.writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-c.done:
			return
		}
	}
}

// Broadcast difunde un evento a todos los clientes conectados. Serializa una sola vez
// y usa envíos no bloqueantes: si la cola de un cliente está llena se le desconecta
// en lugar de frenar la ingesta.
func (h *Hub) Broadcast(evt Event) {
	payload, err := json.Marshal(evt)
	if err != nil {
		log.Printf("hub: no se pudo serializar el evento %q: %v", evt.Type, err)
		return
	}
	h.mu.RLock()
	targets := make([]*client, 0, len(h.clients))
	for c := range h.clients {
		targets = append(targets, c)
	}
	h.mu.RUnlock()

	for _, c := range targets {
		select {
		case c.send <- payload:
		default:
			// Cliente lento: se le cierra. El readPump lo desregistrará.
			c.close()
		}
	}
}

// ClientCount devuelve el número de clientes registrados (útil en pruebas y salud).
func (h *Hub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// Shutdown cierra todos los clientes y espera a que sus goroutines terminen.
func (h *Hub) Shutdown(ctx context.Context) error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	targets := make([]*client, 0, len(h.clients))
	for c := range h.clients {
		targets = append(targets, c)
	}
	h.clients = map[*client]struct{}{}
	h.mu.Unlock()

	for _, c := range targets {
		c.close()
	}

	done := make(chan struct{})
	go func() {
		h.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// client es una conexión WebSocket registrada en el hub.
type client struct {
	conn      *websocket.Conn
	send      chan []byte
	done      chan struct{}
	closeOnce sync.Once
}

// close cierra la conexión y la señal de parada una sola vez.
func (c *client) close() {
	c.closeOnce.Do(func() {
		close(c.done)
		_ = c.conn.Close()
	})
}
