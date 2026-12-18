package main

import (
	"context"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nexus-social/outbox-relay/internal/relay"
	"github.com/nexus-social/pkg/dbinit"
	"github.com/nexus-social/pkg/observability"
)

type dbTarget struct {
	name   string
	envKey string
}

func main() {
	logger := observability.NewLogger("outbox-relay", getEnv("LOG_LEVEL", "info"))
	metrics := observability.NewMetrics("outbox-relay")

	metricsAddr := getEnv("METRICS_ADDR", ":9105")
	kafkaBrokers := splitCSV(getEnv("KAFKA_BROKERS", "localhost:9092"))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	metricsSrv := observability.ServeMetricsHTTP(metricsAddr, logger)

	publisher := relay.NewKafkaPublisher(kafkaBrokers)
	defer publisher.Close()

	targets := []dbTarget{
		{name: "auth_db", envKey: "AUTH_DB_URL"},
		{name: "profile_db", envKey: "PROFILE_DB_URL"},
		{name: "social_db", envKey: "SOCIAL_DB_URL"},
		{name: "feed_db", envKey: "FEED_DB_URL"},
	}

	var pools []*pgxpool.Pool
	var relays []*relay.Relay

	for _, t := range targets {
		dsn := os.Getenv(t.envKey)
		if dsn == "" {
			continue
		}
		if err := dbinit.EnsureDatabase(ctx, dsn); err != nil {
			logger.Error("failed to ensure database exists", "source", t.name, "error", err)
			os.Exit(1)
		}
		pool, err := pgxpool.New(ctx, dsn)
		if err != nil {
			logger.Error("failed to connect to database", "source", t.name, "error", err)
			os.Exit(1)
		}
		if err := pool.Ping(ctx); err != nil {
			logger.Error("failed to ping database", "source", t.name, "error", err)
			os.Exit(1)
		}
		if err := dbinit.EnsureOutboxTable(ctx, pool, t.name, logger); err != nil {
			logger.Error("failed to ensure outbox table", "source", t.name, "error", err)
			os.Exit(1)
		}
		pools = append(pools, pool)
		relays = append(relays, relay.NewRelay(t.name, relay.NewPGOutboxStore(pool), publisher, metrics, logger))
	}
	defer func() {
		for _, p := range pools {
			p.Close()
		}
	}()

	var wg sync.WaitGroup
	for _, r := range relays {
		wg.Add(1)
		go func(rel *relay.Relay) {
			defer wg.Done()
			rel.Run(ctx, 250*time.Millisecond)
		}(r)
	}

	<-ctx.Done()
	logger.Info("shutting down outbox-relay")
	wg.Wait()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = metricsSrv.Shutdown(shutdownCtx)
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
