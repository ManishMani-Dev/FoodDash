package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"

	"github.com/ManishMani-Dev/FoodDash/api-gateway/internal/middleware"
)

// WSHub keeps the latest driver location per order and fans it out to any
// connected trackers. This is the WebSocket showcase: full-duplex — a driver
// pushes location frames in, customers receive them out, over one persistent
// connection.
type WSHub struct {
	mu        sync.RWMutex
	trackers  map[string]map[*wsClient]struct{} // orderID -> customer connections
	lastKnown map[string]Location               // orderID -> last location (replayed to new joiners)
}

type wsClient struct {
	conn *websocket.Conn
	send chan Location
}

type Location struct {
	OrderID string  `json:"order_id"`
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	At      string  `json:"at"`
}

func NewWSHub() *WSHub {
	return &WSHub{
		trackers:  make(map[string]map[*wsClient]struct{}),
		lastKnown: make(map[string]Location),
	}
}

func (h *WSHub) addTracker(orderID string, c *wsClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.trackers[orderID] == nil {
		h.trackers[orderID] = make(map[*wsClient]struct{})
	}
	h.trackers[orderID][c] = struct{}{}
}

func (h *WSHub) removeTracker(orderID string, c *wsClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.trackers[orderID], c)
	if len(h.trackers[orderID]) == 0 {
		delete(h.trackers, orderID)
	}
}

func (h *WSHub) publish(loc Location) {
	h.mu.Lock()
	h.lastKnown[loc.OrderID] = loc
	clients := make([]*wsClient, 0, len(h.trackers[loc.OrderID]))
	for c := range h.trackers[loc.OrderID] {
		clients = append(clients, c)
	}
	h.mu.Unlock()
	for _, c := range clients {
		select {
		case c.send <- loc:
		default: // slow client: drop the frame rather than block the driver
		}
	}
}

// TrackOrder is the CUSTOMER side: GET /api/v1/orders/{id}/track (WebSocket).
// Receives location frames as the driver moves.
func (h *WSHub) TrackOrder(w http.ResponseWriter, r *http.Request) {
	orderID := chi.URLParam(r, "id")
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	client := &wsClient{conn: conn, send: make(chan Location, 16)}
	h.addTracker(orderID, client)
	defer h.removeTracker(orderID, client)

	ctx := r.Context()

	// Replay last known location immediately so a late joiner isn't blank.
	h.mu.RLock()
	last, ok := h.lastKnown[orderID]
	h.mu.RUnlock()
	if ok {
		_ = writeJSON(ctx, conn, last)
	}

	for {
		select {
		case <-ctx.Done():
			return
		case loc := <-client.send:
			if err := writeJSON(ctx, conn, loc); err != nil {
				return
			}
		}
	}
}

// DriverPush is the DRIVER side: WebSocket at /api/v1/driver/orders/{id}/location.
// The driver app streams location frames in; we fan them out to trackers.
// (RBAC on the route restricts this to the 'driver' role.)
func (h *WSHub) DriverPush(w http.ResponseWriter, r *http.Request) {
	orderID := chi.URLParam(r, "id")
	_ = middleware.ClaimsFrom(r.Context()) // driver identity available if needed

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	ctx := r.Context()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return // driver disconnected
		}
		var loc Location
		if err := json.Unmarshal(data, &loc); err != nil {
			continue
		}
		loc.OrderID = orderID
		loc.At = time.Now().Format(time.RFC3339)
		h.publish(loc)
	}
}

func writeJSON(ctx context.Context, conn *websocket.Conn, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return conn.Write(ctx, websocket.MessageText, data)
}
