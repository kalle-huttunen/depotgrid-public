package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"depotgrid/pkg/featureflags"
	"depotgrid/pkg/health"
	"depotgrid/pkg/singlecache"
	"depotgrid/pkg/telemetry"
	"depotgrid/services/web-bff/internal/adapters"
	"depotgrid/services/web-bff/internal/api"
	"depotgrid/services/web-bff/internal/app"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
)

type promBFFMetrics struct {
	coalesced *prometheus.CounterVec
	breakers  *prometheus.GaugeVec
}

func newPromBFFMetrics(reg prometheus.Registerer) *promBFFMetrics {
	coalesced := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "bff_singleflight_coalesced_requests_total",
		Help: "Concurrent stampede reads absorbed by singleflight coalescing.",
	}, []string{"resource"})
	breakers := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "bff_circuit_breaker_state",
		Help: "Enrichment load-shedding circuit breaker state (0=closed, 1=open/shedding).",
	}, []string{"widget"})
	reg.MustRegister(coalesced, breakers)
	return &promBFFMetrics{coalesced: coalesced, breakers: breakers}
}

func (m *promBFFMetrics) IncCoalesced(resource string) {
	m.coalesced.WithLabelValues(resource).Inc()
}

func (m *promBFFMetrics) SetBreakerState(widget string, open bool) {
	val := 0.0
	if open {
		val = 1.0
	}
	m.breakers.WithLabelValues(widget).Set(val)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	meta := telemetry.MetaFromEnv("web-bff", "blue")
	logger := telemetry.NewLogger(os.Stdout, meta, slog.LevelInfo)

	otelShutdown, err := telemetry.SetupOTel(ctx, meta, os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"))
	if err != nil {
		logger.Error("otel bootstrap failed", slog.String("err", err.Error()))
		os.Exit(1)
	}

	var rdb *redis.Client
	if redisAddr := os.Getenv("REDIS_ADDR"); redisAddr != "" {
		rdb = redis.NewClient(&redis.Options{Addr: redisAddr})
		defer func() { _ = rdb.Close() }()
	}

	ffClient, err := featureflags.NewClient("web-bff", featureflags.NewProvider(rdb))
	if err != nil {
		logger.Error("openfeature init failed", slog.String("err", err.Error()))
		os.Exit(1)
	}

	reg := prometheus.NewRegistry()
	rpcMetrics := telemetry.NewRPCMetrics(reg)
	bffMetrics := newPromBFFMetrics(reg)

	upstreams := adapters.NewUpstreamClients(
		envOr("CATALOG_RPC_URL", "http://127.0.0.1:8501"),
		envOr("COMMERCE_RPC_URL", "http://127.0.0.1:8502"),
		envOr("DEPOT_RPC_URL", "http://127.0.0.1:8503"),
		nil,
	)

	cache := singlecache.New(
		rdb,
		durationMsFromEnv("CACHE_SOFT_TTL_MS", 5000),
		durationMsFromEnv("CACHE_HARD_TTL_MS", 60000),
	)
	hub := app.NewSSEHub(meta)
	svc := app.NewService(
		meta,
		upstreams,
		cache,
		ffClient,
		hub,
		bffMetrics,
		durationMsFromEnv("BREAKER_LATENCY_P95_MS", 120),
		floatFromEnv("BREAKER_ERROR_RATIO", 0.02),
		envOr("PUBLIC_DEPOT_RPC_URL", "http://127.0.0.1:8580"),
	)

	// Note: web-bff stays ready even if Redis temporarily hiccups (graceful cache bypass).
	coord := health.NewCoordinator(nil)

	mux := http.NewServeMux()
	coord.RegisterHandlers(mux)
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	api.NewRouter(svc, hub, ffClient, resolveWebDistDir(), envOr("DEPOT_OPERATOR_CODE", "local-dev-operator")).Register(mux)

	addr := envOr("HTTP_ADDR", ":8500")
	srv := &http.Server{
		Addr:              addr,
		Handler:           telemetry.WrapHTTPHandler(meta, rpcMetrics, mux),
		ReadHeaderTimeout: 5 * time.Second,
	}

	coord.MarkStarted()
	logger.Info("web-bff listening", slog.String("addr", addr), slog.String("track", meta.Track))

	err = coord.ServeWithGracefulDrain(
		ctx,
		srv,
		durationMsFromEnv("DRAIN_PRE_WAIT_MS", 2000),
		durationMsFromEnv("SHUTDOWN_TIMEOUT_MS", 10000),
		otelShutdown,
	)
	if err != nil {
		logger.Error("server exited with error", slog.String("err", err.Error()))
		os.Exit(1)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func resolveWebDistDir() string {
	if dir := os.Getenv("WEB_DIST_DIR"); dir != "" {
		return dir
	}
	if info, err := os.Stat("/app/web-dist/index.html"); err == nil && !info.IsDir() {
		return "/app/web-dist"
	}
	return ""
}

func durationMsFromEnv(key string, fallbackMs int) time.Duration {
	if raw := os.Getenv(key); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			return time.Duration(n) * time.Millisecond
		}
	}
	return time.Duration(fallbackMs) * time.Millisecond
}

func floatFromEnv(key string, fallback float64) float64 {
	if raw := os.Getenv(key); raw != "" {
		if f, err := strconv.ParseFloat(raw, 64); err == nil && f > 0 {
			return f
		}
	}
	return fallback
}
