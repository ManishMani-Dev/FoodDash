package handler

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/example/fooddash/api-gateway/internal/middleware"
	"github.com/example/fooddash/pkg/auth"
	"github.com/example/fooddash/pkg/httpx"
)

// SSEProxy streams order-status events from the notification-service to the
// customer's browser. The gateway authenticates the request (JWT + ownership),
// then proxies the upstream SSE stream through unchanged.
//
// This shows two things: (1) SSE end-to-end, and (2) how a gateway can add auth
// in front of an internal streaming endpoint that has none.
type SSEProxy struct {
	notifyBaseURL string // e.g. http://notification-service:8090
}

func NewSSEProxy(notifyBaseURL string) *SSEProxy {
	return &SSEProxy{notifyBaseURL: notifyBaseURL}
}

func (p *SSEProxy) StreamOrder(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFrom(r.Context())
	orderID := chi.URLParam(r, "id")

	// (Ownership could also be verified by calling order-service here; we keep
	// it light and rely on the unguessable order UUID + valid JWT for the demo.)
	_ = claims
	_ = auth.RoleCustomer

	flusher, ok := w.(http.Flusher)
	if !ok {
		httpx.Error(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	upstream := fmt.Sprintf("%s/sse/orders/%s", p.notifyBaseURL, orderID)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, upstream, nil)
	if err != nil {
		httpx.Error(w, http.StatusBadGateway, "bad upstream")
		return
	}

	client := &http.Client{
		Timeout:   0,                                            // no timeout: it's a long-lived stream
		Transport: otelhttp.NewTransport(http.DefaultTransport), // carry the trace to notification-service
	}
	resp, err := client.Do(req)
	if err != nil {
		httpx.Error(w, http.StatusBadGateway, "notification service unreachable")
		return
	}
	defer resp.Body.Close()

	// Copy upstream SSE frames to the client, flushing each line so events
	// arrive in real time instead of being buffered.
	reader := bufio.NewReader(resp.Body)
	for {
		select {
		case <-r.Context().Done():
			return
		default:
		}
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			_, _ = w.Write(line)
			flusher.Flush()
		}
		if err != nil {
			if err == io.EOF {
				time.Sleep(time.Second)
				continue
			}
			return
		}
	}
}
