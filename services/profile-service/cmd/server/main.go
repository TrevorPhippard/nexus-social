package main

import (
	"context"
	"errors"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nexus-social/pkg/dbinit"
	"github.com/nexus-social/pkg/observability"
	profilev1 "github.com/nexus-social/proto/gen/profile/v1"
	dbassets "github.com/nexus-social/services/profile-service/db"
	"github.com/nexus-social/services/profile-service/internal/db"
	"github.com/nexus-social/services/profile-service/internal/media"
	"github.com/nexus-social/services/profile-service/internal/service"
	"github.com/segmentio/kafka-go"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

func main() {
	logger := observability.NewLogger("profile-service", getEnv("LOG_LEVEL", "info"))
	metrics := observability.NewMetrics("profile-service")

	grpcAddr := getEnv("GRPC_ADDR", ":9002")
	metricsAddr := getEnv("METRICS_ADDR", ":9102")
	dbURL := getEnv("DATABASE_URL", "postgres://nexus:nexus@localhost:5432/profile_db?sslmode=disable")
	minioEndpoint := getEnv("MINIO_ENDPOINT", "localhost:9000")
	minioPublic := getEnv("MINIO_PUBLIC_ENDPOINT", "localhost:9000")
	minioAccessKey := getEnv("MINIO_ACCESS_KEY", "minioadmin")
	minioSecretKey := getEnv("MINIO_SECRET_KEY", "minioadmin")
	minioBucket := getEnv("MINIO_BUCKET", "nexus-media")
	kafkaBrokers := splitCSV(getEnv("KAFKA_BROKERS", "localhost:9092"))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := dbinit.EnsureDatabase(ctx, dbURL); err != nil {
		logger.Error("failed to ensure profile_db exists", "error", err)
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

	if err := dbinit.Bootstrap(ctx, pool, "profile_db", dbassets.Migrations, "migrations", "user_profiles", dbassets.SeedSQL, logger); err != nil {
		logger.Error("failed to migrate/seed profile_db", "error", err)
		os.Exit(1)
	}

	mediaStore, err := media.NewMinIOStore(ctx, minioEndpoint, minioPublic, minioAccessKey, minioSecretKey, minioBucket, false)
	if err != nil {
		logger.Error("failed to initialize minio store", "error", err)
		os.Exit(1)
	}

	metricsSrv := observability.ServeMetricsHTTP(metricsAddr, logger)

	profileSvc := service.NewProfileService(db.New(pool), mediaStore, logger)

	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:  kafkaBrokers,
		Topic:    "user.created",
		GroupID:  "profile-service-user-created",
		MinBytes: 1,
		MaxBytes: 10e6,
	})
	defer reader.Close()

	go func() {
		logger.Info("starting Kafka consumer for user.created", "brokers", kafkaBrokers)
		for {
			msg, err := reader.ReadMessage(ctx)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return
				}
				logger.Warn("kafka read error, retrying", "error", err)
				time.Sleep(time.Second)
				continue
			}
			if err := profileSvc.HandleUserCreatedMessage(ctx, msg.Value); err != nil {
				logger.Error("failed to process user.created event", "error", err)
			}
		}
	}()

	lis, err := net.Listen("tcp", grpcAddr)
	if err != nil {
		logger.Error("failed to listen on gRPC address", "addr", grpcAddr, "error", err)
		os.Exit(1)
	}

	grpcSrv := grpc.NewServer(
		grpc.UnaryInterceptor(metrics.GRPCUnaryServerInterceptor()),
	)
	profilev1.RegisterProfileServiceServer(grpcSrv, profileSvc)
	reflection.Register(grpcSrv)

	go func() {
		logger.Info("starting profile-service gRPC server", "addr", grpcAddr)
		if err := grpcSrv.Serve(lis); err != nil {
			logger.Error("gRPC server failed", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down profile-service")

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

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
