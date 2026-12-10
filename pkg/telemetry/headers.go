package telemetry

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const (
	HeaderTrack        = "X-Depot-Track"
	HeaderRevision     = "X-Depot-Revision"
	HeaderPod          = "X-Depot-Pod"
	HeaderSchemaPhase  = "X-Depot-Schema-Phase"
	HeaderShedFlags    = "X-Depot-Shed-Flags"
	HeaderCache        = "X-Depot-Cache"
	HeaderTraceID      = "X-Depot-Trace-Id"
	HeaderPreviewGroup = "X-Depot-Preview-Group"
	HeaderOperatorCode = "X-Depot-Operator-Code"
)

// VerifyOperatorCode performs a constant-time check of an administrative operator header.
func VerifyOperatorCode(provided, expected string) bool {
	exp := strings.TrimSpace(expected)
	got := strings.TrimSpace(provided)
	if exp == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(exp)) == 1
}

// HopRecord captures one service hop for the storefront Hop Inspector drawer and SSE feed.
type HopRecord struct {
	Service     string  `json:"service"`
	Version     string  `json:"version"`
	Track       string  `json:"track"`
	Pod         string  `json:"pod"`
	SchemaPhase string  `json:"schema_phase"`
	Cache       string  `json:"cache,omitempty"`
	LatencyMs   float64 `json:"latency_ms"`
	TraceID     string  `json:"trace_id,omitempty"`
}

// RPCMetrics holds canonical Prometheus counters and histograms per service.
type RPCMetrics struct {
	RequestsTotal *prometheus.CounterVec
	DurationSecs  *prometheus.HistogramVec
}

// NewRPCMetrics registers canonical depotgrid_rpc_* metrics on reg.
func NewRPCMetrics(reg prometheus.Registerer) *RPCMetrics {
	reqs := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "depotgrid_rpc_requests_total",
		Help: "Total HTTP and Connect-RPC requests handled by service and track.",
	}, []string{"service", "procedure", "code", "track"})

	dur := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "depotgrid_rpc_duration_seconds",
		Help:    "HTTP and Connect-RPC request latency distribution.",
		Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.12, 0.25, 0.5, 1.0, 2.5},
	}, []string{"service", "procedure", "track"})

	reg.MustRegister(reqs, dur)
	return &RPCMetrics{RequestsTotal: reqs, DurationSecs: dur}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// WrapHTTPHandler extracts W3C trace context, stamps X-Depot-* hop headers, and records metrics.
func WrapHTTPHandler(meta ServiceMeta, metrics *RPCMetrics, next http.Handler) http.Handler {
	tracer := otel.Tracer(meta.ServiceName)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := otel.GetTextMapPropagator().Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx, span := tracer.Start(ctx, r.URL.Path)
		defer span.End()

		w.Header().Set(HeaderTrack, meta.Track)
		w.Header().Set(HeaderRevision, meta.ServiceVersion)
		w.Header().Set(HeaderPod, meta.PodName)
		w.Header().Set(HeaderSchemaPhase, meta.SchemaPhase)
		if sc := span.SpanContext(); sc.IsValid() {
			w.Header().Set(HeaderTraceID, sc.TraceID().String())
		}

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		next.ServeHTTP(rec, r.WithContext(ctx))
		elapsed := time.Since(start)

		if metrics != nil {
			codeStr := strconv.Itoa(rec.status)
			metrics.RequestsTotal.WithLabelValues(meta.ServiceName, r.URL.Path, codeStr, meta.Track).Inc()
			metrics.DurationSecs.WithLabelValues(meta.ServiceName, r.URL.Path, meta.Track).Observe(elapsed.Seconds())
		}
	})
}

// InjectTraceHeaders propagates the active span context onto outbound HTTP/Connect requests.
func InjectTraceHeaders(ctx context.Context, h http.Header) {
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(h))
}

// ExtractHopFromHeader converts downstream response headers into a HopRecord.
func ExtractHopFromHeader(serviceName string, h http.Header, elapsed time.Duration) HopRecord {
	return HopRecord{
		Service:     serviceName,
		Version:     h.Get(HeaderRevision),
		Track:       h.Get(HeaderTrack),
		Pod:         h.Get(HeaderPod),
		SchemaPhase: h.Get(HeaderSchemaPhase),
		Cache:       h.Get(HeaderCache),
		LatencyMs:   float64(elapsed.Microseconds()) / 1000.0,
		TraceID:     h.Get(HeaderTraceID),
	}
}

// TraceIDFromContext returns the active 32-char W3C trace ID if present.
func TraceIDFromContext(ctx context.Context) string {
	sc := trace.SpanFromContext(ctx).SpanContext()
	if sc.IsValid() {
		return sc.TraceID().String()
	}
	return ""
}
