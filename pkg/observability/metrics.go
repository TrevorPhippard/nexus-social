package observability

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
)

type Metrics struct {
	HTTPRequestsTotal      *prometheus.CounterVec
	HTTPRequestDurationSec *prometheus.HistogramVec
	GRPCServerHandledTotal *prometheus.CounterVec
	GRPCServerDurationSec  *prometheus.HistogramVec
	KafkaMessagesPublished *prometheus.CounterVec
	KafkaPublishErrors     *prometheus.CounterVec
}

func NewMetrics(serviceName string) *Metrics {
	return &Metrics{
		HTTPRequestsTotal: promauto.NewCounterVec(prometheus.CounterOpts{
			Name:        "http_requests_total",
			Help:        "Total HTTP requests processed by service",
			ConstLabels: prometheus.Labels{"service": serviceName},
		}, []string{"method", "path", "status"}),
		HTTPRequestDurationSec: promauto.NewHistogramVec(prometheus.HistogramOpts{
			Name:        "http_request_duration_seconds",
			Help:        "HTTP request duration in seconds",
			ConstLabels: prometheus.Labels{"service": serviceName},
			Buckets:     prometheus.DefBuckets,
		}, []string{"method", "path", "status"}),
		GRPCServerHandledTotal: promauto.NewCounterVec(prometheus.CounterOpts{
			Name:        "grpc_server_handled_total",
			Help:        "Total gRPC RPCs handled by server",
			ConstLabels: prometheus.Labels{"service": serviceName},
		}, []string{"method", "code"}),
		GRPCServerDurationSec: promauto.NewHistogramVec(prometheus.HistogramOpts{
			Name:        "grpc_server_duration_seconds",
			Help:        "gRPC RPC duration in seconds",
			ConstLabels: prometheus.Labels{"service": serviceName},
			Buckets:     prometheus.DefBuckets,
		}, []string{"method", "code"}),
		KafkaMessagesPublished: promauto.NewCounterVec(prometheus.CounterOpts{
			Name:        "kafka_messages_published",
			Help:        "Total Kafka messages published successfully",
			ConstLabels: prometheus.Labels{"service": serviceName},
		}, []string{"topic"}),
		KafkaPublishErrors: promauto.NewCounterVec(prometheus.CounterOpts{
			Name:        "kafka_publish_errors_total",
			Help:        "Total errors publishing messages to Kafka",
			ConstLabels: prometheus.Labels{"service": serviceName},
		}, []string{"topic"}),
	}
}

func (m *Metrics) HTTPMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		wrapped := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(wrapped, r)
		dur := time.Since(start).Seconds()
		codeStr := strconv.Itoa(wrapped.status)
		m.HTTPRequestsTotal.WithLabelValues(r.Method, r.URL.Path, codeStr).Inc()
		m.HTTPRequestDurationSec.WithLabelValues(r.Method, r.URL.Path, codeStr).Observe(dur)
	})
}

func (m *Metrics) GRPCUnaryServerInterceptor() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		st, _ := status.FromError(err)
		codeStr := st.Code().String()
		m.GRPCServerHandledTotal.WithLabelValues(info.FullMethod, codeStr).Inc()
		m.GRPCServerDurationSec.WithLabelValues(info.FullMethod, codeStr).Observe(time.Since(start).Seconds())
		return resp, err
	}
}

func ServeMetricsHTTP(addr string, logger *slog.Logger) *http.Server {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		logger.Info("starting observability HTTP server", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("metrics server failed", "error", err)
		}
	}()
	return srv
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}
