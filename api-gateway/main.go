package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/example/fooddash/api-gateway/internal/client"
	"github.com/example/fooddash/api-gateway/internal/handler"
	"github.com/example/fooddash/api-gateway/internal/middleware"
	"github.com/example/fooddash/pkg/auth"
	"github.com/example/fooddash/pkg/logger"
	"github.com/example/fooddash/pkg/observability"
)

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func main() {
	log := logger.New("api-gateway")
	observability.Init("api-gateway")
	rootCtx, rootCancel := context.WithCancel(context.Background())
	defer rootCancel()
	observability.StartTelemetry(rootCtx, env("TELEMETRY_ADDR", ":9100"), log)
	if shutdown, err := observability.StartTracing(rootCtx, "api-gateway", env("OTEL_EXPORTER_OTLP_ENDPOINT", "")); err != nil {
		log.Error("tracing init failed", "err", err)
	} else {
		defer func() { _ = shutdown(context.Background()) }()
	}

	// gRPC clients to the three backend services.
	clients, err := client.Dial(
		env("USER_GRPC_ADDR", "localhost:50051"),
		env("RESTAURANT_GRPC_ADDR", "localhost:50052"),
		env("ORDER_GRPC_ADDR", "localhost:50053"),
	)
	if err != nil {
		log.Error("grpc dial failed", "err", err)
		os.Exit(1)
	}
	defer clients.Close()

	// JWT manager — MUST share the same secret as user-service so tokens verify.
	tokenMgr := auth.NewManager(env("JWT_SECRET", "dev-secret-change-me"), 24*time.Hour)
	authMW := middleware.NewAuthenticator(tokenMgr)

	h := handler.New(clients)
	ws := handler.NewWSHub()
	sse := handler.NewSSEProxy(env("NOTIFICATION_BASE_URL", "http://localhost:8090"))
	webhooks := handler.NewWebhookManager(log)
	support := handler.NewSupportHub(webhooks, log)

	router := handler.Router(h, ws, sse, support, webhooks, authMW, log)

	addr := env("HTTP_ADDR", ":8080")
	srv := &http.Server{
		Addr:              addr,
		// otelhttp creates the root server span per request (extracting any
		// incoming traceparent); HTTPMiddleware adds Prometheus metrics.
		Handler:           otelhttp.NewHandler(observability.HTTPMiddleware(router), "api-gateway"),
		ReadHeaderTimeout: 10 * time.Second,
		// NOTE: no WriteTimeout — it would kill long-lived SSE/WebSocket streams.
	}

	observability.SetReady(true)
	go func() {
		log.Info("api-gateway listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("serve error", "err", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Info("shutting down")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}
