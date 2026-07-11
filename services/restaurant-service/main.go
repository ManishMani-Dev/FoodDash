package main

import (
	"context"
	"net"
	"os"
	"os/signal"
	"syscall"

	"google.golang.org/grpc"

	"github.com/ManishMani-Dev/FoodDash/pkg/discovery"
	"github.com/ManishMani-Dev/FoodDash/pkg/logger"
	"github.com/ManishMani-Dev/FoodDash/proto/restaurantpb"
	"github.com/ManishMani-Dev/FoodDash/services/restaurant-service/internal/config"
	"github.com/ManishMani-Dev/FoodDash/services/restaurant-service/internal/repository"
	"github.com/ManishMani-Dev/FoodDash/services/restaurant-service/internal/service"
)

func main() {
	log := logger.New("restaurant-service")
	ctx := context.Background()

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

	server := grpc.NewServer(discovery.ServerCodec())
	restaurantpb.RegisterRestaurantServiceServer(server, h)

	addr := config.Env("GRPC_ADDR", ":50052")
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Error("listen failed", "err", err)
		os.Exit(1)
	}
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
