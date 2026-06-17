// Package sse implements a simple Server-Sent-Events hub. Browsers subscribe to
// updates for a specific order; the Kafka consumer broadcasts status changes to
// all subscribers of that order. This is the fan-out pattern: one event in,
// many client streams out.
package sse

import (
	"sync"
)

// Event is what we push to a client over the SSE stream.
type Event struct {
	OrderID string `json:"order_id"`
	Status  string `json:"status"`
}

// Hub maps orderID → set of subscriber channels. Guarded by an RWMutex because
// many goroutines (HTTP handlers + the Kafka consumer) touch it concurrently.
type Hub struct {
	mu          sync.RWMutex
	subscribers map[string]map[chan Event]struct{}
}

func NewHub() *Hub {
	return &Hub{subscribers: make(map[string]map[chan Event]struct{})}
}

// Subscribe registers a new client channel for an order and returns it plus an
// unsubscribe func the handler must defer.
func (h *Hub) Subscribe(orderID string) (chan Event, func()) {
	ch := make(chan Event, 8) // buffered so a slow client doesn't block the broadcaster
	h.mu.Lock()
	if h.subscribers[orderID] == nil {
		h.subscribers[orderID] = make(map[chan Event]struct{})
	}
	h.subscribers[orderID][ch] = struct{}{}
	h.mu.Unlock()

	unsub := func() {
		h.mu.Lock()
		delete(h.subscribers[orderID], ch)
		if len(h.subscribers[orderID]) == 0 {
			delete(h.subscribers, orderID)
		}
		h.mu.Unlock()
		close(ch)
	}
	return ch, unsub
}

// Broadcast delivers an event to every subscriber of its order. Non-blocking:
// if a subscriber's buffer is full, we skip it rather than stall everyone.
func (h *Hub) Broadcast(e Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.subscribers[e.OrderID] {
		select {
		case ch <- e:
		default: // slow consumer; drop this update for them
		}
	}
}
