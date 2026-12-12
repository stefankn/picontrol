package web

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/history"
	"github.com/stefankn/picontrol/internal/oled"
)

// message is what the WebSocket sends: {"type": "status", "status": ...}
// or {"type": "config", "config": ...}.
type message struct {
	Type   string         `json:"type"`
	Status *Status        `json:"status,omitempty"`
	Config *config.Config `json:"config,omitempty"`
}

// hub samples the status every Interval, keeps the latest and the last hour,
// and sends each sample and every config change to the WebSocket
// clients.
type hub struct {
	collect  func() (Status, oled.Snapshot)
	store    *config.Store
	interval time.Duration
	// writeTimeout is how long a client may take to accept a message
	// before it is dropped.
	writeTimeout time.Duration

	history *history.Ring

	mu      sync.Mutex
	latest  Status
	snap    oled.Snapshot // what latest was made from, for the OLED preview
	sampled bool
	clients map[*client]struct{}
}

// client is one WebSocket connection. send holds encoded messages; when it
// is full, the client has fallen behind and is dropped.
type client struct {
	send chan []byte
	gone chan struct{} // closed when the hub drops the client
	once sync.Once
}

func (c *client) drop() { c.once.Do(func() { close(c.gone) }) }

func newHub(collect func() (Status, oled.Snapshot), store *config.Store, interval time.Duration) *hub {
	return &hub{
		collect:      collect,
		store:        store,
		interval:     interval,
		writeTimeout: 5 * time.Second,
		history:      history.NewRing(),
		clients:      map[*client]struct{}{},
	}
}

// run samples and broadcasts until ctx is done.
func (h *hub) run(ctx context.Context) {
	configs, unsubscribe := h.store.Subscribe()
	defer unsubscribe()
	tick := time.NewTicker(h.interval)
	defer tick.Stop()
	h.sample()
	for {
		select {
		case <-ctx.Done():
			return
		case c := <-configs:
			h.broadcast(message{Type: "config", Config: &c})
		case <-tick.C:
			st := h.sample()
			h.broadcast(message{Type: "status", Status: &st})
		}
	}
}

func (h *hub) sample() Status {
	st, snap := h.collect()
	h.mu.Lock()
	h.latest, h.snap, h.sampled = st, snap, true
	h.mu.Unlock()
	h.history.Add(toSample(st))
	return st
}

// snapshot returns the OLED snapshot of the latest sample, or samples now
// if there is none yet.
func (h *hub) snapshot() oled.Snapshot {
	h.mu.Lock()
	snap, ok := h.snap, h.sampled
	h.mu.Unlock()
	if !ok {
		h.sample()
		h.mu.Lock()
		snap = h.snap
		h.mu.Unlock()
	}
	return snap
}

// status returns the latest sample, or samples now if there is none yet.
func (h *hub) status() Status {
	h.mu.Lock()
	st, ok := h.latest, h.sampled
	h.mu.Unlock()
	if !ok {
		return h.sample()
	}
	return st
}

func (h *hub) broadcast(m message) {
	data, err := json.Marshal(m)
	if err != nil {
		slog.Error("encoding a WebSocket message failed", "err", err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c.send <- data:
		default:
			slog.Info("dropping a WebSocket client that fell behind")
			delete(h.clients, c)
			c.drop()
		}
	}
}

// serveWS upgrades the request and streams messages until the client goes,
// falls behind, or the server stops. The library's own Origin check turns
// away pages from other sites.
func (h *hub) serveWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // Accept has written the error response
	}
	defer conn.CloseNow()
	ctx := conn.CloseRead(r.Context()) // the client sends nothing; this notices it leaving

	// Registered before reading the config, so no change falls between
	// the two; one that comes now is queued and sent again after.
	c := &client{send: make(chan []byte, 8), gone: make(chan struct{})}
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.clients, c)
		h.mu.Unlock()
	}()
	cfg := h.store.Get()
	st := h.status()

	for _, m := range []message{{Type: "config", Config: &cfg}, {Type: "status", Status: &st}} {
		data, err := json.Marshal(m)
		if err != nil || h.write(ctx, conn, data) != nil {
			return
		}
	}
	for {
		select {
		case <-ctx.Done():
			conn.Close(websocket.StatusGoingAway, "")
			return
		case <-c.gone:
			conn.Close(websocket.StatusPolicyViolation, "too slow")
			return
		case data := <-c.send:
			if h.write(ctx, conn, data) != nil {
				return
			}
		}
	}
}

func (h *hub) write(ctx context.Context, conn *websocket.Conn, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, h.writeTimeout)
	defer cancel()
	return conn.Write(ctx, websocket.MessageText, data)
}
