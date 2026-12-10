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

	"depotgrid/gen/go/depotgrid/v1/depotgridv1connect"
	"depotgrid/pkg/featureflags"
	"depotgrid/pkg/health"
	"depotgrid/pkg/telemetry"
	"depotgrid/services/catalog-pricing/internal/adapters"
	"depotgrid/services/catalog-pricing/internal/api"
	"depotgrid/services/catalog-pricing/internal/app"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
)

type flagFaultPolicy struct {
	flags *featureflags.Client
}

func (f flagFaultPolicy) EnrichmentLatency(ctx context.Context) time.Duration {
	if f.flags == nil {
		return 0
	}
	ms := f.flags.EnrichmentFaultLatencyMs(ctx)
	if ms <= 0 {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	meta := telemetry.MetaFromEnv("catalog-pricing", "stable")
	logger := telemetry.NewLogger(os.Stdout, meta, slog.LevelInfo)

	otelShutdown, err := telemetry.SetupOTel(ctx, meta, os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"))
	if err != nil {
		logger.Error("otel bootstrap failed", slog.String("err", err.Error()))
		os.Exit(1)
	}

	dsn := envOr("DATABASE_URL", "postgres://depotgrid:local_compose_only@127.0.0.1:5436/depotgrid?sslmode=disable")
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		logger.Error("postgres pool init failed", slog.String("err", err.Error()))
		os.Exit(1)
	}
	defer pool.Close()

	var rdb *redis.Client
	if redisAddr := os.Getenv("REDIS_ADDR"); redisAddr != "" {
		rdb = redis.NewClient(&redis.Options{Addr: redisAddr})
		defer func() { _ = rdb.Close() }()
	}
	ffClient, err := featureflags.NewClient("catalog-pricing", featureflags.NewProvider(rdb))
	if err != nil {
		logger.Error("openfeature init failed", slog.String("err", err.Error()))
		os.Exit(1)
	}

	repo := adapters.NewPostgresRepo(pool, meta.SchemaPhase)
	svc := app.NewService(repo, flagFaultPolicy{flags: ffClient})
	rpcPath, rpcHandler := depotgridv1connect.NewCatalogServiceHandler(api.NewHandler(svc))

	coord := health.NewCoordinator(func(pCtx context.Context) error {
		return pool.Ping(pCtx)
	})

	reg := prometheus.NewRegistry()
	metrics := telemetry.NewRPCMetrics(reg)

	mux := http.NewServeMux()
	coord.RegisterHandlers(mux)
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	mux.Handle(rpcPath, rpcHandler)

	addr := envOr("HTTP_ADDR", ":8501")
	srv := &http.Server{
		Addr:              addr,
		Handler:           telemetry.WrapHTTPHandler(meta, metrics, mux),
		ReadHeaderTimeout: 5 * time.Second,
	}

	coord.MarkStarted()
	logger.Info("catalog-pricing listening", slog.String("addr", addr), slog.String("schema_phase", meta.SchemaPhase))

	preWait := durationMsFromEnv("DRAIN_PRE_WAIT_MS", 2000)
	shutdownTimeout := durationMsFromEnv("SHUTDOWN_TIMEOUT_MS", 10000)
	if err := coord.ServeWithGracefulDrain(ctx, srv, preWait, shutdownTimeout, otelShutdown); err != nil {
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

func durationMsFromEnv(key string, fallbackMs int) time.Duration {
	if raw := os.Getenv(key); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			return time.Duration(n) * time.Millisecond
		}
	}
	return time.Duration(fallbackMs) * time.Millisecond
}
