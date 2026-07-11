package handler

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ManishMani-Dev/FoodDash/api-gateway/internal/middleware"
	"github.com/ManishMani-Dev/FoodDash/pkg/auth"
	"github.com/ManishMani-Dev/FoodDash/pkg/httpx"
)

// SupportHub is the customer-support subsystem. It demonstrates all three
// real-time/integration patterns at once, each with its own RBAC:
//
//   - WebSocket  (/support/tickets/{id}/chat): full-duplex live chat between the
//     ticket-owning customer and support agents.
//   - SSE        (/support/agent/feed): one-way live feed of every support event
//     to agent dashboards.
//   - Webhooks   (via WebhookManager): outbound signed callbacks to external
//     systems on every ticket event.
//
// State is in-memory (a map of tickets) to keep the demo dependency-free — the
// same shape would sit behind a service + Postgres in production, exactly like
// the other services here.
type SupportHub struct {
	mu       sync.RWMutex
	tickets  map[string]*Ticket
	rooms    map[string]map[*chatClient]struct{} // ticketID -> live chat participants (WS)
	agents   map[*feedClient]struct{}            // SSE subscribers (agent dashboards)
	webhooks *WebhookManager
	log      *slog.Logger
}

// Ticket is a support conversation, optionally tied to an order.
type Ticket struct {
	ID         string    `json:"id"`
	CustomerID string    `json:"customer_id"`
	OrderID    string    `json:"order_id,omitempty"`
	Subject    string    `json:"subject"`
	Status     string    `json:"status"` // open | closed
	CreatedAt  string    `json:"created_at"`
	Messages   []Message `json:"messages"`
}

// Message is one chat line in a ticket. Role records who sent it (customer vs agent).
type Message struct {
	TicketID string `json:"ticket_id"`
	SenderID string `json:"sender_id"`
	Role     string `json:"role"`
	Body     string `json:"body"`
	At       string `json:"at"`
}

// chatClient is one WebSocket participant in a ticket's chat room.
type chatClient struct {
	conn   *websocket.Conn
	userID string
	role   auth.Role
	send   chan Message
}

// feedClient is one SSE subscriber to the agent dashboard feed.
type feedClient struct {
	send chan feedEvent
}

// feedEvent is what we push over the agent SSE feed. It carries value fields only
// (never a *Ticket) so we don't share mutable state across goroutines.
type feedEvent struct {
	Type    string   `json:"type"` // ticket.created | ticket.message | ticket.closed
	Ticket  string   `json:"ticket_id"`
	Subject string   `json:"subject,omitempty"`
	Status  string   `json:"status,omitempty"`
	Message *Message `json:"message,omitempty"`
}

func NewSupportHub(webhooks *WebhookManager, log *slog.Logger) *SupportHub {
	return &SupportHub{
		tickets:  make(map[string]*Ticket),
		rooms:    make(map[string]map[*chatClient]struct{}),
		agents:   make(map[*feedClient]struct{}),
		webhooks: webhooks,
		log:      log,
	}
}

func nowRFC3339() string { return time.Now().UTC().Format(time.RFC3339) }

// snapshot returns a deep-enough copy of a ticket safe to marshal outside the lock.
func (t *Ticket) snapshot() Ticket {
	cp := *t
	cp.Messages = append([]Message{}, t.Messages...) // non-nil so JSON shows [] not null
	return cp
}

// ---- REST: ticket lifecycle ----

type createTicketReq struct {
	OrderID string `json:"order_id"`
	Subject string `json:"subject"`
}

// CreateTicket — customers only (RBAC on the route). The customer id comes from
// the JWT, never the body, so a client can't open a ticket as someone else.
func (h *SupportHub) CreateTicket(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFrom(r.Context())
	var req createTicketReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid body")
		return
	}
	if req.Subject == "" {
		httpx.Error(w, http.StatusBadRequest, "subject is required")
		return
	}
	t := &Ticket{
		ID:         uuid.NewString(),
		CustomerID: claims.UserID,
		OrderID:    req.OrderID,
		Subject:    req.Subject,
		Status:     "open",
		CreatedAt:  nowRFC3339(),
		Messages:   []Message{},
	}
	h.mu.Lock()
	h.tickets[t.ID] = t
	h.mu.Unlock()

	h.broadcastFeed(feedEvent{Type: "ticket.created", Ticket: t.ID, Subject: t.Subject, Status: t.Status})
	h.webhooks.Dispatch(EventTicketCreated, t.snapshot())
	h.log.Info("ticket created", "ticket_id", t.ID, "customer", claims.UserID)

	httpx.JSON(w, http.StatusCreated, t.snapshot())
}

// ListTickets — customers see only their own; support/admin see all.
func (h *SupportHub) ListTickets(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFrom(r.Context())
	isAgent := claims.Role == auth.RoleSupport || claims.Role == auth.RoleAdmin

	h.mu.RLock()
	out := make([]Ticket, 0, len(h.tickets))
	for _, t := range h.tickets {
		if isAgent || t.CustomerID == claims.UserID {
			out = append(out, t.snapshot())
		}
	}
	h.mu.RUnlock()
	httpx.JSON(w, http.StatusOK, map[string]any{"tickets": out})
}

// GetTicket — owner customer or any agent. Fine-grained ownership check mirrors
// GetOrder in order_handler.go.
func (h *SupportHub) GetTicket(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFrom(r.Context())
	id := chi.URLParam(r, "id")

	h.mu.RLock()
	t, ok := h.tickets[id]
	var snap Ticket
	if ok {
		snap = t.snapshot()
	}
	h.mu.RUnlock()

	if !ok {
		httpx.Error(w, http.StatusNotFound, "ticket not found")
		return
	}
	if !canAccessTicket(claims, snap.CustomerID) {
		httpx.Error(w, http.StatusForbidden, "not your ticket")
		return
	}
	httpx.JSON(w, http.StatusOK, snap)
}

// PostMessage — REST way to add a chat line (owner customer or any agent). The
// matching live path is the WebSocket chat; both call addMessage so a message
// posted over REST still streams to anyone watching over WS/SSE/webhook.
type postMessageReq struct {
	Body string `json:"body"`
}

func (h *SupportHub) PostMessage(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFrom(r.Context())
	id := chi.URLParam(r, "id")

	var req postMessageReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Body == "" {
		httpx.Error(w, http.StatusBadRequest, "body is required")
		return
	}
	msg, err := h.addMessage(id, claims, req.Body)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "ticket not found")
		return
	}
	httpx.JSON(w, http.StatusCreated, msg)
}

// CloseTicket — agents only.
func (h *SupportHub) CloseTicket(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	h.mu.Lock()
	t, ok := h.tickets[id]
	if ok {
		t.Status = "closed"
	}
	h.mu.Unlock()
	if !ok {
		httpx.Error(w, http.StatusNotFound, "ticket not found")
		return
	}
	h.broadcastFeed(feedEvent{Type: "ticket.closed", Ticket: id, Status: "closed"})
	h.webhooks.Dispatch(EventTicketClosed, map[string]string{"ticket_id": id, "status": "closed"})
	httpx.JSON(w, http.StatusOK, map[string]string{"id": id, "status": "closed"})
}

// addMessage appends a message and fans it out to the chat room (WS), the agent
// feed (SSE), and webhooks. Returns the stored message.
func (h *SupportHub) addMessage(ticketID string, claims *auth.Claims, body string) (Message, error) {
	msg := Message{
		TicketID: ticketID,
		SenderID: claims.UserID,
		Role:     string(claims.Role),
		Body:     body,
		At:       nowRFC3339(),
	}
	h.mu.Lock()
	t, ok := h.tickets[ticketID]
	if !ok {
		h.mu.Unlock()
		return Message{}, fmt.Errorf("ticket %s not found", ticketID)
	}
	t.Messages = append(t.Messages, msg)
	clients := make([]*chatClient, 0, len(h.rooms[ticketID]))
	for c := range h.rooms[ticketID] {
		clients = append(clients, c)
	}
	h.mu.Unlock()

	for _, c := range clients {
		select {
		case c.send <- msg:
		default: // slow client: drop rather than block the sender
		}
	}
	h.broadcastFeed(feedEvent{Type: "ticket.message", Ticket: ticketID, Message: &msg})
	h.webhooks.Dispatch(EventTicketMessage, msg)
	return msg, nil
}

// ---- WebSocket: live chat (full-duplex) ----

// Chat is the live chat endpoint: GET /support/tickets/{id}/chat (WebSocket).
// Allowed roles are gated on the route (customer/support/admin); ownership is
// checked here so a customer can only join THEIR ticket's room.
func (h *SupportHub) Chat(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFrom(r.Context())
	ticketID := chi.URLParam(r, "id")

	// Authorize BEFORE upgrading so we can return a normal HTTP error.
	h.mu.RLock()
	t, ok := h.tickets[ticketID]
	var customerID string
	if ok {
		customerID = t.CustomerID
	}
	h.mu.RUnlock()
	if !ok {
		httpx.Error(w, http.StatusNotFound, "ticket not found")
		return
	}
	if !canAccessTicket(claims, customerID) {
		httpx.Error(w, http.StatusForbidden, "not your ticket")
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	client := &chatClient{conn: conn, userID: claims.UserID, role: claims.Role, send: make(chan Message, 16)}
	h.joinRoom(ticketID, client)
	defer h.leaveRoom(ticketID, client)

	ctx := r.Context()

	// Replay history so a joiner sees the conversation so far.
	h.mu.RLock()
	history := append([]Message(nil), t.Messages...)
	h.mu.RUnlock()
	for _, m := range history {
		_ = writeJSON(ctx, conn, m)
	}

	// Writer goroutine: outbound messages from other participants -> this conn.
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-client.send:
				if err := writeJSON(ctx, conn, m); err != nil {
					return
				}
			}
		}
	}()

	// Reader loop: inbound chat lines typed by this participant.
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return // participant disconnected
		}
		var in struct {
			Body string `json:"body"`
		}
		if json.Unmarshal(data, &in) != nil || in.Body == "" {
			continue
		}
		_, _ = h.addMessage(ticketID, claims, in.Body)
	}
}

func (h *SupportHub) joinRoom(ticketID string, c *chatClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rooms[ticketID] == nil {
		h.rooms[ticketID] = make(map[*chatClient]struct{})
	}
	h.rooms[ticketID][c] = struct{}{}
}

func (h *SupportHub) leaveRoom(ticketID string, c *chatClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.rooms[ticketID], c)
	if len(h.rooms[ticketID]) == 0 {
		delete(h.rooms, ticketID)
	}
}

// ---- SSE: agent dashboard feed (one-way) ----

// AgentFeed streams every support event to an agent dashboard over SSE.
// Agents-only (RBAC on the route). This is the support-side analogue of the
// order-status SSE stream customers get.
func (h *SupportHub) AgentFeed(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		httpx.Error(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	client := &feedClient{send: make(chan feedEvent, 16)}
	h.addAgent(client)
	defer h.removeAgent(client)

	fmt.Fprint(w, ": subscribed to support feed\n\n")
	flusher.Flush()

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-client.send:
			data, _ := json.Marshal(ev)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, data)
			flusher.Flush()
		case <-keepalive.C:
			fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

func (h *SupportHub) addAgent(c *feedClient) {
	h.mu.Lock()
	h.agents[c] = struct{}{}
	h.mu.Unlock()
}

func (h *SupportHub) removeAgent(c *feedClient) {
	h.mu.Lock()
	delete(h.agents, c)
	h.mu.Unlock()
}

// broadcastFeed fans an event out to all subscribed agents (non-blocking).
func (h *SupportHub) broadcastFeed(ev feedEvent) {
	h.mu.RLock()
	clients := make([]*feedClient, 0, len(h.agents))
	for c := range h.agents {
		clients = append(clients, c)
	}
	h.mu.RUnlock()
	for _, c := range clients {
		select {
		case c.send <- ev:
		default: // slow dashboard: drop this event for them
		}
	}
}

// canAccessTicket: agents (support/admin) can access any ticket; a customer only
// their own.
func canAccessTicket(claims *auth.Claims, ownerID string) bool {
	switch claims.Role {
	case auth.RoleSupport, auth.RoleAdmin:
		return true
	case auth.RoleCustomer:
		return claims.UserID == ownerID
	default:
		return false
	}
}
