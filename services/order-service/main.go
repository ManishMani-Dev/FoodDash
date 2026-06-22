package main

import (
	"context"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/example/fooddash/pkg/discovery"
	"github.com/example/fooddash/pkg/kafkabus"
	"github.com/example/fooddash/pkg/logger"
	"github.com/example/fooddash/pkg/observability"
	"github.com/example/fooddash/pkg/rabbitmq"
	"github.com/example/fooddash/proto/orderpb"
	"github.com/example/fooddash/proto/restaurantpb"
	"github.com/example/fooddash/services/order-service/internal/config"
	"github.com/example/fooddash/services/order-service/internal/handler"
	"github.com/example/fooddash/services/order-service/internal/repository"
	"github.com/example/fooddash/services/order-service/internal/service"
)

func main() {
	log := logger.New("order-service")
	observability.Init("order-service")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	observability.StartTelemetry(ctx, config.Env("TELEMETRY_ADDR", ":9100"), log)
	if shutdown, err := observability.StartTracing(ctx, "order-service", config.Env("OTEL_EXPORTER_OTLP_ENDPOINT", "")); err != nil {
		log.Error("tracing init failed", "err", err)
	} else {
		defer func() { _ = shutdown(context.Background()) }()
	}

	// --- Postgres ---
	dsn := config.Env("DATABASE_URL", "postgres://postgres:postgres@localhost:5434/orders?sslmode=disable")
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

	// --- gRPC client to restaurant-service (synchronous inter-service call) ---
	restAddr := config.Env("RESTAURANT_GRPC_ADDR", "localhost:50052")
	restConn, err := grpc.NewClient(restAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(discovery.ClientCodec()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()), // continue the trace into restaurant-service
	)
	if err != nil {
		log.Error("restaurant client dial failed", "err", err)
		os.Exit(1)
	}
	defer restConn.Close()
	restClient := restaurantpb.NewRestaurantServiceClient(restConn)

	// --- Kafka publisher (event stream) ---
	brokers := strings.Split(config.Env("KAFKA_BROKERS", "localhost:9092"), ",")
	publisher := kafkabus.NewPublisher(brokers)
	defer publisher.Close()

	// --- RabbitMQ (task queue) ---
	rabbit, err := rabbitmq.Connect(config.Env("RABBITMQ_URL", "amqp://guest:guest@localhost:5672/"))
	if err != nil {
		log.Error("rabbitmq connect failed", "err", err)
		os.Exit(1)
	}
	defer rabbit.Close()
	for _, q := range []string{rabbitmq.QueueDriverAssign, rabbitmq.QueueNotifySend} {
		if err := rabbit.DeclareQueue(q); err != nil {
			log.Error("declare queue failed", "queue", q, "err", err)
			os.Exit(1)
		}
	}

	// --- Wire the service ---
	repo := repository.NewPostgresRepo(pool)
	svc := service.New(repo, restClient, publisher, rabbit, log)

	// --- Start RabbitMQ workers (consumers) ---
	workers := service.NewWorkers(svc, rabbit, log)
	workers.StartDriverAssign(ctx)
	workers.StartNotify(ctx)

	// --- gRPC server ---
	grpcHandler := handler.NewGRPCHandler(svc)
	server := grpc.NewServer(
		discovery.ServerCodec(),
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.ChainUnaryInterceptor(observability.UnaryServerInterceptor()),
	)
	orderpb.RegisterOrderServiceServer(server, grpcHandler)

	addr := config.Env("GRPC_ADDR", ":50053")
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Error("listen failed", "err", err)
		os.Exit(1)
	}
	observability.SetReady(true)
	go func() {
		log.Info("order-service gRPC listening", "addr", addr)
		if err := server.Serve(lis); err != nil {
			log.Error("serve error", "err", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Info("shutting down")
	cancel() // stops workers
	server.GracefulStop()
}
