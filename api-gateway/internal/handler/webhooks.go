package handler

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ManishMani-Dev/FoodDash/pkg/httpx"
)

// Webhook event names. External systems subscribe to these to receive a signed
// HTTP callback whenever the corresponding support event happens.
const (
	EventTicketCreated = "support.ticket.created"
	EventTicketMessage = "support.ticket.message"
	EventTicketClosed  = "support.ticket.closed"
)

// WebhookEndpoint is one registered receiver. Secret is returned ONCE at
// registration time (so the caller can store it to verify signatures) and never
// echoed back on subsequent reads.
type WebhookEndpoint struct {
	ID     string   `json:"id"`
	URL    string   `json:"url"`
	Events []string `json:"events"`
	Secret string   `json:"secret,omitempty"`
}

func (e *WebhookEndpoint) subscribes(event string) bool {
	for _, want := range e.Events {
		if want == event || want == "*" {
			return true
		}
	}
	return false
}

// webhookEnvelope is the JSON body POSTed to every receiver. The HMAC signature
// in the X-FoodDash-Signature header is computed over the exact bytes of this
// envelope, so a receiver can recompute it and reject forgeries.
type webhookEnvelope struct {
	Event string `json:"event"`
	At    string `json:"at"`
	Data  any    `json:"data"`
}

// WebhookManager stores registered endpoints and delivers signed events to them.
// This is the OUTBOUND counterpart to SSE/WebSocket: instead of a client holding
// a connection open to us, WE call THEM when something happens — the standard way
// to integrate third-party systems (CRMs, Slack, partner backends).
type WebhookManager struct {
	mu        sync.RWMutex
	endpoints map[string]*WebhookEndpoint
	client    *http.Client
	log       *slog.Logger
}

func NewWebhookManager(log *slog.Logger) *WebhookManager {
	return &WebhookManager{
		endpoints: make(map[string]*WebhookEndpoint),
		client:    &http.Client{Timeout: 5 * time.Second},
		log:       log,
	}
}

// Dispatch delivers an event to every endpoint subscribed to it. Delivery is
// fire-and-forget in a goroutine so it never blocks the request that triggered
// it. In production you'd push these onto a durable queue (RabbitMQ) so a crash
// can't lose a delivery — see docs/CUSTOMER_SUPPORT.md.
func (m *WebhookManager) Dispatch(event string, data any) {
	m.mu.RLock()
	var targets []WebhookEndpoint
	for _, e := range m.endpoints {
		if e.subscribes(event) {
			targets = append(targets, *e) // copy so we don't hold the lock during HTTP
		}
	}
	m.mu.RUnlock()
	if len(targets) == 0 {
		return
	}

	body, err := json.Marshal(webhookEnvelope{
		Event: event,
		At:    time.Now().UTC().Format(time.RFC3339),
		Data:  data,
	})
	if err != nil {
		m.log.Error("webhook marshal failed", "event", event, "err", err)
		return
	}
	for _, e := range targets {
		go m.deliver(e, event, body)
	}
}

// deliver POSTs the signed body to one endpoint with bounded retries + backoff.
func (m *WebhookManager) deliver(e WebhookEndpoint, event string, body []byte) {
	sig := sign(e.Secret, body)
	const maxAttempts = 3
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.URL, bytes.NewReader(body))
		if err != nil {
			cancel()
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-FoodDash-Event", event)
		req.Header.Set("X-FoodDash-Delivery", uuid.NewString())
		req.Header.Set("X-FoodDash-Signature", "sha256="+sig)

		resp, err := m.client.Do(req)
		cancel()
		if err == nil && resp.StatusCode < 300 {
			_ = resp.Body.Close()
			m.log.Info("webhook delivered", "url", e.URL, "event", event, "attempt", attempt)
			return
		}
		if resp != nil {
			_ = resp.Body.Close()
		}
		m.log.Warn("webhook delivery failed", "url", e.URL, "event", event, "attempt", attempt)
		time.Sleep(time.Duration(attempt) * 500 * time.Millisecond) // linear backoff
	}
}

// sign returns the hex HMAC-SHA256 of body keyed by the endpoint secret.
func sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func newSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand: never returns an error on common platforms
	return hex.EncodeToString(b)
}

// ---- REST handlers (admin/support only — RBAC enforced on the route) ----

type registerWebhookReq struct {
	URL    string   `json:"url"`
	Events []string `json:"events"`
}

// Register creates a new webhook endpoint and returns it WITH its signing secret
// (shown only this once).
func (m *WebhookManager) Register(w http.ResponseWriter, r *http.Request) {
	var req registerWebhookReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid body")
		return
	}
	if req.URL == "" {
		httpx.Error(w, http.StatusBadRequest, "url is required")
		return
	}
	if len(req.Events) == 0 {
		req.Events = []string{"*"} // subscribe to all support events by default
	}
	ep := &WebhookEndpoint{
		ID:     uuid.NewString(),
		URL:    req.URL,
		Events: req.Events,
		Secret: newSecret(),
	}
	m.mu.Lock()
	m.endpoints[ep.ID] = ep
	m.mu.Unlock()

	m.log.Info("webhook registered", "id", ep.ID, "url", ep.URL, "events", ep.Events)
	httpx.JSON(w, http.StatusCreated, ep) // includes Secret this one time
}

// List returns all endpoints WITHOUT their secrets.
func (m *WebhookManager) List(w http.ResponseWriter, r *http.Request) {
	m.mu.RLock()
	out := make([]WebhookEndpoint, 0, len(m.endpoints))
	for _, e := range m.endpoints {
		out = append(out, WebhookEndpoint{ID: e.ID, URL: e.URL, Events: e.Events}) // no secret
	}
	m.mu.RUnlock()
	httpx.JSON(w, http.StatusOK, map[string]any{"webhooks": out})
}

// Delete removes an endpoint by id.
func (m *WebhookManager) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	m.mu.Lock()
	_, ok := m.endpoints[id]
	delete(m.endpoints, id)
	m.mu.Unlock()
	if !ok {
		httpx.Error(w, http.StatusNotFound, "webhook not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
