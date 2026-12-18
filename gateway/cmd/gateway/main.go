package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/playground"
	"github.com/nexus-social/gateway/graph"
	"github.com/nexus-social/gateway/internal/auth"
	"github.com/nexus-social/gateway/internal/dataloader"
	"github.com/nexus-social/pkg/observability"
	authv1 "github.com/nexus-social/proto/gen/auth/v1"
	feedv1 "github.com/nexus-social/proto/gen/feed/v1"
	profilev1 "github.com/nexus-social/proto/gen/profile/v1"
	socialv1 "github.com/nexus-social/proto/gen/social/v1"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func main() {
	logger := observability.NewLogger("graphql-gateway", getEnv("LOG_LEVEL", "info"))
	metrics := observability.NewMetrics("graphql-gateway")

	httpAddr := getEnv("HTTP_ADDR", ":8080")
	jwtSecret := getEnv("JWT_SECRET", "super-secret-nexus-key-change-in-production-2026")
	jwtIssuer := getEnv("JWT_ISSUER", "nexus-auth")

	authConn := dialGRPC(getEnv("AUTH_GRPC_ADDR", "localhost:9001"), logger)
	defer authConn.Close()
	profileConn := dialGRPC(getEnv("PROFILE_GRPC_ADDR", "localhost:9002"), logger)
	defer profileConn.Close()
	socialConn := dialGRPC(getEnv("SOCIAL_GRPC_ADDR", "localhost:9003"), logger)
	defer socialConn.Close()
	feedConn := dialGRPC(getEnv("FEED_GRPC_ADDR", "localhost:9004"), logger)
	defer feedConn.Close()

	profileClient := profilev1.NewProfileServiceClient(profileConn)
	resolver := &graph.Resolver{
		Auth:    authv1.NewAuthServiceClient(authConn),
		Profile: profileClient,
		Social:  socialv1.NewSocialServiceClient(socialConn),
		Feed:    feedv1.NewFeedServiceClient(feedConn),
		Logger:  logger,
	}

	gqlSrv := handler.NewDefaultServer(graph.NewExecutableSchema(graph.Config{Resolvers: resolver}))
	verifier := auth.NewVerifier(jwtSecret, jwtIssuer)

	loaderMiddleware := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := dataloader.WithProfileLoader(r.Context(), dataloader.NewProfileLoader(profileClient))
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}

	mux := http.NewServeMux()
	mux.Handle("/query", corsMiddleware(verifier.Middleware(loaderMiddleware(gqlSrv))))
	mux.Handle("/playground", playground.Handler("Nexus Social GraphQL", "/query"))
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	srv := &http.Server{
		Addr:              httpAddr,
		Handler:           metrics.HTTPMiddleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("starting GraphQL gateway", "addr", httpAddr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("HTTP server failed", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down GraphQL gateway")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

func dialGRPC(addr string, logger interface{ Error(string, ...any) }) *grpc.ClientConn {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		logger.Error("failed to create gRPC client", "addr", addr, "error", err)
		os.Exit(1)
	}
	return conn
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" {
			origin = "http://localhost:3000"
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
