package main

import (
	"context"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"

	"github.com/example/fooddash/pkg/auth"
	"github.com/example/fooddash/pkg/discovery"
	"github.com/example/fooddash/pkg/logger"
	"github.com/example/fooddash/pkg/observability"
	"github.com/example/fooddash/proto/userpb"
	"github.com/example/fooddash/services/user-service/internal/config"
	"github.com/example/fooddash/services/user-service/internal/handler"
	"github.com/example/fooddash/services/user-service/internal/repository"
	"github.com/example/fooddash/services/user-service/internal/service"
)

func main() {
	log := logger.New("user-service")
	observability.Init("user-service")
	ctx := context.Background()
	observability.StartTelemetry(ctx, config.Env("TELEMETRY_ADDR", ":9100"), log)
	if shutdown, err := observability.StartTracing(ctx, "user-service", config.Env("OTEL_EXPORTER_OTLP_ENDPOINT", "")); err != nil {
		log.Error("tracing init failed", "err", err)
	} else {
		defer func() { _ = shutdown(context.Background()) }()
	}

	dsn := config.Env("DATABASE_URL", "postgres://postgres:postgres@localhost:5431/users?sslmode=disable")
	pool, err := config.OpenPostgres(ctx, dsn)
	if err != nil {
		log.Error("db connect failed", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := config.RunMigrations(ctx, pool, "migrations/001_init.sql"); err != nil {
		log.Error("migration failed", "err", err)
		os.Exit(1)
	}

	jwtSecret := config.Env("JWT_SECRET", "dev-secret-change-me")
	tokenMgr := auth.NewManager(jwtSecret, 24*time.Hour)

	repo := repository.NewPostgresUserRepository(pool)
	svc := service.New(repo, tokenMgr)
	grpcHandler := handler.NewGRPCHandler(svc)

	// gRPC server using the json codec (see pkg/discovery/jsoncodec.go), with a
	// metrics interceptor so every RPC is counted/timed for Prometheus.
	server := grpc.NewServer(
		discovery.ServerCodec(),
		grpc.StatsHandler(otelgrpc.NewServerHandler()), // extract traceparent from gRPC metadata
		grpc.ChainUnaryInterceptor(observability.UnaryServerInterceptor()),
	)
	userpb.RegisterUserServiceServer(server, grpcHandler)

	addr := config.Env("GRPC_ADDR", ":50051")
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Error("listen failed", "err", err)
		os.Exit(1)
	}

	observability.SetReady(true) // wiring done → pass readiness probe
	go func() {
		log.Info("user-service gRPC listening", "addr", addr)
		if err := server.Serve(lis); err != nil {
			log.Error("serve error", "err", err)
		}
	}()

	// Graceful shutdown on SIGINT/SIGTERM.
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Info("shutting down")
	server.GracefulStop()
}
