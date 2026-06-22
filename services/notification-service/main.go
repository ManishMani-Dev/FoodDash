package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/example/fooddash/pkg/logger"
	"github.com/example/fooddash/pkg/observability"
	"github.com/example/fooddash/services/notification-service/internal/consumer"
	"github.com/example/fooddash/services/notification-service/internal/sse"
)

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func main() {
	log := logger.New("notification-service")
	observability.Init("notification-service")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	observability.StartTelemetry(ctx, env("TELEMETRY_ADDR", ":9100"), log)
	if shutdown, err := observability.StartTracing(ctx, "notification-service", env("OTEL_EXPORTER_OTLP_ENDPOINT", "")); err != nil {
		log.Error("tracing init failed", "err", err)
	} else {
		defer func() { _ = shutdown(context.Background()) }()
	}

	hub := sse.NewHub()

	brokers := strings.Split(env("KAFKA_BROKERS", "localhost:9092"), ",")
	consumer.Start(ctx, brokers, hub, log)

	mux := http.NewServeMux()

	// SSE endpoint: GET /sse/orders/{orderID}
	// The api-gateway proxies a customer's browser here to stream live status.
	mux.HandleFunc("GET /sse/orders/{orderID}", func(w http.ResponseWriter, r *http.Request) {
		orderID := r.PathValue("orderID")

		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("Access-Control-Allow-Origin", "*")

		events, unsub := hub.Subscribe(orderID)
		defer unsub()

		// Initial comment to open the stream immediately.
		fmt.Fprintf(w, ": subscribed to order %s\n\n", orderID)
		flusher.Flush()

		keepalive := time.NewTicker(15 * time.Second)
		defer keepalive.Stop()

		for {
			select {
			case <-r.Context().Done(): // browser closed the connection
				return
			case ev := <-events:
				fmt.Fprintf(w, "event: status\ndata: {\"order_id\":%q,\"status\":%q}\n\n", ev.OrderID, ev.Status)
				flusher.Flush()
			case <-keepalive.C:
				fmt.Fprint(w, ": keepalive\n\n") // prevents idle-timeout disconnects
				flusher.Flush()
			}
		}
	})

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	addr := env("HTTP_ADDR", ":8090")
	srv := &http.Server{Addr: addr, Handler: otelhttp.NewHandler(observability.HTTPMiddleware(mux), "notification-service")}
	observability.SetReady(true)
	go func() {
		log.Info("notification-service SSE listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("serve error", "err", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Info("shutting down")
	cancel()
	shutdownCtx, c := context.WithTimeout(context.Background(), 5*time.Second)
	defer c()
	_ = srv.Shutdown(shutdownCtx)
}
