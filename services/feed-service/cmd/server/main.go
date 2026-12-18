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
	feedv1 "github.com/nexus-social/proto/gen/feed/v1"
	socialv1 "github.com/nexus-social/proto/gen/social/v1"
	dbassets "github.com/nexus-social/services/feed-service/db"
	"github.com/nexus-social/services/feed-service/internal/cache"
	"github.com/nexus-social/services/feed-service/internal/service"
	"github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/reflection"
)

func main() {
	logger := observability.NewLogger("feed-service", getEnv("LOG_LEVEL", "info"))
	metrics := observability.NewMetrics("feed-service")

	grpcAddr := getEnv("GRPC_ADDR", ":9004")
	metricsAddr := getEnv("METRICS_ADDR", ":9104")
	dbURL := getEnv("DATABASE_URL", "postgres://nexus:nexus@localhost:5432/feed_db?sslmode=disable")
	redisAddr := getEnv("REDIS_ADDR", "localhost:6379")
	socialAddr := getEnv("SOCIAL_GRPC_ADDR", "localhost:9003")
	kafkaBrokers := splitCSV(getEnv("KAFKA_BROKERS", "localhost:9092"))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := dbinit.EnsureDatabase(ctx, dbURL); err != nil {
		logger.Error("failed to ensure feed_db exists", "error", err)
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

	if err := dbinit.Bootstrap(ctx, pool, "feed_db", dbassets.Migrations, "migrations", "posts", dbassets.SeedSQL, logger); err != nil {
		logger.Error("failed to migrate/seed feed_db", "error", err)
		os.Exit(1)
	}

	rdb := redis.NewClient(&redis.Options{Addr: redisAddr})
	defer rdb.Close()

	socialConn, err := grpc.NewClient(socialAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		logger.Error("failed to create social-service gRPC client", "addr", socialAddr, "error", err)
		os.Exit(1)
	}
	defer socialConn.Close()

	metricsSrv := observability.ServeMetricsHTTP(metricsAddr, logger)

	feedSvc := service.NewFeedService(
		service.NewPGStore(pool),
		cache.NewRedisTimelineCache(rdb),
		socialv1.NewSocialServiceClient(socialConn),
		logger,
	)

	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:  kafkaBrokers,
		Topic:    "post.created",
		GroupID:  "feed-service-post-created",
		MinBytes: 1,
		MaxBytes: 10e6,
	})
	defer reader.Close()

	go func() {
		logger.Info("starting Kafka consumer for post.created", "brokers", kafkaBrokers)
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
			if err := feedSvc.HandlePostCreatedMessage(ctx, msg.Value); err != nil {
				logger.Error("failed to process post.created event", "error", err)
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
	feedv1.RegisterFeedServiceServer(grpcSrv, feedSvc)
	reflection.Register(grpcSrv)

	go func() {
		logger.Info("starting feed-service gRPC server", "addr", grpcAddr)
		if err := grpcSrv.Serve(lis); err != nil {
			logger.Error("gRPC server failed", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down feed-service")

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
