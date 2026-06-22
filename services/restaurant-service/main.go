package main

import (
	"context"
	"net"
	"os"
	"os/signal"
	"syscall"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"

	"github.com/example/fooddash/pkg/discovery"
	"github.com/example/fooddash/pkg/logger"
	"github.com/example/fooddash/pkg/observability"
	"github.com/example/fooddash/proto/restaurantpb"
	"github.com/example/fooddash/services/restaurant-service/internal/config"
	"github.com/example/fooddash/services/restaurant-service/internal/repository"
	"github.com/example/fooddash/services/restaurant-service/internal/service"
)

func main() {
	log := logger.New("restaurant-service")
	observability.Init("restaurant-service")
	ctx := context.Background()
	observability.StartTelemetry(ctx, config.Env("TELEMETRY_ADDR", ":9100"), log)
	if shutdown, err := observability.StartTracing(ctx, "restaurant-service", config.Env("OTEL_EXPORTER_OTLP_ENDPOINT", "")); err != nil {
		log.Error("tracing init failed", "err", err)
	} else {
		defer func() { _ = shutdown(context.Background()) }()
	}

	dsn := config.Env("DATABASE_URL", "postgres://postgres:postgres@localhost:5433/restaurants?sslmode=disable")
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

	repo := repository.NewPostgresRepo(pool)
	h := service.NewHandler(repo)

	server := grpc.NewServer(
		discovery.ServerCodec(),
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.ChainUnaryInterceptor(observability.UnaryServerInterceptor()),
	)
	restaurantpb.RegisterRestaurantServiceServer(server, h)

	addr := config.Env("GRPC_ADDR", ":50052")
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Error("listen failed", "err", err)
		os.Exit(1)
	}
	observability.SetReady(true)
	go func() {
		log.Info("restaurant-service gRPC listening", "addr", addr)
		if err := server.Serve(lis); err != nil {
			log.Error("serve error", "err", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Info("shutting down")
	server.GracefulStop()
}
