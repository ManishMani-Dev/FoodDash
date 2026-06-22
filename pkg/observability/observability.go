// Package observability gives every service one consistent way to expose
// operational signals to the platform:
//
//   - Prometheus metrics at /metrics (HTTP + gRPC request counters/histograms,
//     plus Go runtime + process metrics that client_golang registers for free).
//   - A liveness probe at /healthz (always 200 once the process is up).
//   - A readiness probe at /readyz (200 only after the service finished wiring
//     and called SetReady(true); 503 before that and during shutdown).
//
// All three are served on a single side-car port (TELEMETRY_ADDR, default
// :9100) that is SEPARATE from the service's main gRPC/HTTP port. Kubernetes
// scrapes /metrics and runs the probes against this port; see deploy/k8s.
package observability

import (
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
)

// service is stamped onto every metric as a label so a single Prometheus/Grafana
// view can slice by service. Set once via Init.
var service = "unknown"

// ready flips to true when the service has finished initializing. The readiness
// probe reads it; Kubernetes only sends traffic once it is true.
var ready atomic.Bool

var (
	httpRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "fooddash_http_requests_total",
		Help: "Total HTTP requests handled, by method and status code.",
	}, []string{"service", "method", "code"})

	httpDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "fooddash_http_request_duration_seconds",
		Help:    "HTTP request latency in seconds.",
		Buckets: prometheus.DefBuckets,
	}, []string{"service", "method"})

	grpcRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "fooddash_grpc_requests_total",
		Help: "Total gRPC requests handled, by method and status code.",
	}, []string{"service", "grpc_method", "code"})

	grpcDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "fooddash_grpc_request_duration_seconds",
		Help:    "gRPC request latency in seconds.",
		Buckets: prometheus.DefBuckets,
	}, []string{"service", "grpc_method"})
)

// Init records the service name used as a metric label. Call once at startup.
func Init(serviceName string) { service = serviceName }

// SetReady marks the service ready (or not) for the /readyz probe.
func SetReady(v bool) { ready.Store(v) }

// StartTelemetry launches the metrics + health server on addr in a background
// goroutine and shuts it down when ctx is cancelled. Failures are logged, never
// fatal — telemetry must not take the service down.
func StartTelemetry(ctx context.Context, addr string, log *slog.Logger) {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		if ready.Load() {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ready"))
			return
		}
		http.Error(w, "not ready", http.StatusServiceUnavailable)
	})

	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		log.Info("telemetry listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("telemetry serve error", "err", err)
		}
	}()
	go func() {
		<-ctx.Done()
		SetReady(false) // fail readiness first so we're pulled from the LB before dying
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
}

// ---- HTTP metrics middleware (gateway, notification-service) ----

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.code = code
	r.ResponseWriter.WriteHeader(code)
}

// HTTPMiddleware records a counter + latency histogram for every request.
// Labels are method + status only (not raw path) to keep cardinality bounded.
func HTTPMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(rec, r)
		httpRequests.WithLabelValues(service, r.Method, http.StatusText(rec.code)).Inc()
		httpDuration.WithLabelValues(service, r.Method).Observe(time.Since(start).Seconds())
	})
}

// ---- gRPC metrics interceptors (services + gateway clients) ----

// UnaryServerInterceptor records metrics for each gRPC method a server handles.
func UnaryServerInterceptor() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		grpcRequests.WithLabelValues(service, info.FullMethod, status.Code(err).String()).Inc()
		grpcDuration.WithLabelValues(service, info.FullMethod).Observe(time.Since(start).Seconds())
		return resp, err
	}
}

// UnaryClientInterceptor records metrics for each gRPC call a client makes.
func UnaryClientInterceptor() grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		start := time.Now()
		err := invoker(ctx, method, req, reply, cc, opts...)
		grpcRequests.WithLabelValues(service, method, status.Code(err).String()).Inc()
		grpcDuration.WithLabelValues(service, method).Observe(time.Since(start).Seconds())
		return err
	}
}
