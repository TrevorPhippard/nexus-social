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
	authv1 "github.com/nexus-social/proto/gen/auth/v1"
	dbassets "github.com/nexus-social/services/auth-service/db"
	"github.com/nexus-social/services/auth-service/internal/jwt"
	"github.com/nexus-social/services/auth-service/internal/service"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

func main() {
	logger := observability.NewLogger("auth-service", getEnv("LOG_LEVEL", "info"))
	metrics := observability.NewMetrics("auth-service")

	grpcAddr := getEnv("GRPC_ADDR", ":9001")
	metricsAddr := getEnv("METRICS_ADDR", ":9101")
	dbURL := getEnv("DATABASE_URL", "postgres://nexus:nexus@localhost:5432/auth_db?sslmode=disable")
	jwtSecret := getEnv("JWT_SECRET", "super-secret-nexus-key-change-in-production-2026")
	jwtIssuer := getEnv("JWT_ISSUER", "nexus-auth")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := dbinit.EnsureDatabase(ctx, dbURL); err != nil {
		logger.Error("failed to ensure auth_db exists", "error", err)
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

	if err := dbinit.Bootstrap(ctx, pool, "auth_db", dbassets.Migrations, "migrations", "users", dbassets.SeedSQL, logger); err != nil {
		logger.Error("failed to migrate/seed auth_db", "error", err)
		os.Exit(1)
	}

	jwtMgr, err := jwt.NewManager(jwtSecret, jwtIssuer, 15*time.Minute, 7*24*time.Hour)
	if err != nil {
		logger.Error("failed to initialize jwt manager", "error", err)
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
	authSvc := service.NewAuthService(service.NewPGStore(pool), jwtMgr, logger)
	authv1.RegisterAuthServiceServer(grpcSrv, authSvc)
	reflection.Register(grpcSrv)

	go func() {
		logger.Info("starting auth-service gRPC server", "addr", grpcAddr)
		if err := grpcSrv.Serve(lis); err != nil {
			logger.Error("gRPC server failed", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down auth-service")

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
