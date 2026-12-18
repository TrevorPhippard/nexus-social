package main

import (
	"context"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nexus-social/pkg/dbinit"
	"github.com/nexus-social/pkg/observability"
	socialv1 "github.com/nexus-social/proto/gen/social/v1"
	dbassets "github.com/nexus-social/services/social-service/db"
	"github.com/nexus-social/services/social-service/internal/service"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

func main() {
	logger := observability.NewLogger("social-service", getEnv("LOG_LEVEL", "info"))
	metrics := observability.NewMetrics("social-service")

	grpcAddr := getEnv("GRPC_ADDR", ":9003")
	metricsAddr := getEnv("METRICS_ADDR", ":9103")
	dbURL := getEnv("DATABASE_URL", "postgres://nexus:nexus@localhost:5432/social_db?sslmode=disable")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := dbinit.EnsureDatabase(ctx, dbURL); err != nil {
		logger.Error("failed to ensure social_db exists", "error", err)
		os.Exit(1)
	}

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		logger.Error("failed to connect to postgres", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		logger.Error("failed to ping postgres", "error", err)
		os.Exit(1)
	}

	if err := dbinit.Bootstrap(ctx, pool, "social_db", dbassets.Migrations, "migrations", "friendships", dbassets.SeedSQL, logger); err != nil {
		logger.Error("failed to migrate/seed social_db", "error", err)
		os.Exit(1)
	}

	metricsSrv := observability.ServeMetricsHTTP(metricsAddr, logger)

	lis, err := net.Listen("tcp", grpcAddr)
	if err != nil {
		logger.Error("failed to listen on gRPC address", "addr", grpcAddr, "error", err)
		os.Exit(1)
	}

	grpcSrv := grpc.NewServer(
		grpc.UnaryInterceptor(metrics.GRPCUnaryServerInterceptor()),
	)
	socialSvc := service.NewSocialService(service.NewPGStore(pool), logger)
	socialv1.RegisterSocialServiceServer(grpcSrv, socialSvc)
	reflection.Register(grpcSrv)

	go func() {
		logger.Info("starting social-service gRPC server", "addr", grpcAddr)
		if err := grpcSrv.Serve(lis); err != nil {
			logger.Error("gRPC server failed", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down social-service")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = metricsSrv.Shutdown(shutdownCtx)
	grpcSrv.GracefulStop()
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
