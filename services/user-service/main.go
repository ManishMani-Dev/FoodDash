package main

import (
	"context"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"

	"github.com/ManishMani-Dev/FoodDash/pkg/auth"
	"github.com/ManishMani-Dev/FoodDash/pkg/discovery"
	"github.com/ManishMani-Dev/FoodDash/pkg/logger"
	"github.com/ManishMani-Dev/FoodDash/proto/userpb"
	"github.com/ManishMani-Dev/FoodDash/services/user-service/internal/config"
	"github.com/ManishMani-Dev/FoodDash/services/user-service/internal/handler"
	"github.com/ManishMani-Dev/FoodDash/services/user-service/internal/repository"
	"github.com/ManishMani-Dev/FoodDash/services/user-service/internal/service"
)

func main() {
	log := logger.New("user-service")
	ctx := context.Background()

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

	// gRPC server using the json codec (see pkg/discovery/jsoncodec.go).
	server := grpc.NewServer(discovery.ServerCodec())
	userpb.RegisterUserServiceServer(server, grpcHandler)

	addr := config.Env("GRPC_ADDR", ":50051")
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Error("listen failed", "err", err)
		os.Exit(1)
	}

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
