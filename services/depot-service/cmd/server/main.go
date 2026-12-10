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
	"depotgrid/pkg/health"
	"depotgrid/pkg/s3presign"
	"depotgrid/pkg/telemetry"
	"depotgrid/services/depot-service/internal/adapters"
	"depotgrid/services/depot-service/internal/api"
	"depotgrid/services/depot-service/internal/app"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type promDedupMetrics struct {
	saved *prometheus.CounterVec
}

func newPromDedupMetrics(reg prometheus.Registerer) *promDedupMetrics {
	saved := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "depot_chunk_dedup_bytes_saved_total",
		Help: "Uncompressed bytes skipped on upload via FastCDC content-addressed deduplication.",
	}, []string{"channel"})
	reg.MustRegister(saved)
	return &promDedupMetrics{saved: saved}
}

func (m *promDedupMetrics) AddDedupSavedBytes(channel string, bytesSaved int64) {
	if bytesSaved > 0 {
		m.saved.WithLabelValues(channel).Add(float64(bytesSaved))
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	meta := telemetry.MetaFromEnv("depot-service", "stable")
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

	presigner, err := s3presign.New(s3presign.Config{
		InternalEndpoint: envOr("MINIO_ENDPOINT", "127.0.0.1:8510"),
		PublicURL:        envOr("MINIO_PUBLIC_ENDPOINT", "http://127.0.0.1:8510"),
		AccessKey:        envOr("MINIO_ACCESS_KEY", "depotgrid_local"),
		SecretKey:        envOr("MINIO_SECRET_KEY", "local_compose_only"),
		Bucket:           envOr("MINIO_BUCKET", "depot-chunks"),
		TTL:              time.Duration(intFromEnv("DEPOT_PRESIGN_TTL_SECONDS", 300)) * time.Second,
	})
	if err != nil {
		logger.Error("s3 presigner init failed", slog.String("err", err.Error()))
		os.Exit(1)
	}
	_ = presigner.EnsureBucket(ctx)

	natsURL := envOr("NATS_URL", "nats://127.0.0.1:8522")
	nc, err := nats.Connect(natsURL, nats.MaxReconnects(-1), nats.ReconnectWait(time.Second))
	if err != nil {
		logger.Error("nats connect failed", slog.String("err", err.Error()))
		os.Exit(1)
	}
	defer nc.Close()

	js, err := nc.JetStream()
	if err != nil {
		logger.Error("jetstream init failed", slog.String("err", err.Error()))
		os.Exit(1)
	}

	reg := prometheus.NewRegistry()
	rpcMetrics := telemetry.NewRPCMetrics(reg)
	dedupMetrics := newPromDedupMetrics(reg)

	repo := adapters.NewPostgresDepotRepo(pool)
	consumer := adapters.NewOrderConsumer(js, repo, logger, reg, meta.Track, intFromEnv("DEPOT_DLQ_MAX_DELIVER", 4))
	if err := consumer.Start(ctx); err != nil {
		logger.Error("order consumer start failed", slog.String("err", err.Error()))
		os.Exit(1)
	}

	svc := app.NewService(repo, presigner, dedupMetrics)
	rpcPath, rpcHandler := depotgridv1connect.NewDepotServiceHandler(api.NewHandler(svc, envOr("DEPOT_OPERATOR_CODE", "local-dev-operator")))

	coord := health.NewCoordinator(func(pCtx context.Context) error {
		return pool.Ping(pCtx)
	})

	mux := http.NewServeMux()
	coord.RegisterHandlers(mux)
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	mux.Handle(rpcPath, rpcHandler)

	addr := envOr("HTTP_ADDR", ":8503")
	srv := &http.Server{
		Addr:              addr,
		Handler:           telemetry.WrapHTTPHandler(meta, rpcMetrics, mux),
		ReadHeaderTimeout: 5 * time.Second,
	}

	coord.MarkStarted()
	logger.Info("depot-service listening", slog.String("addr", addr), slog.String("track", meta.Track))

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

func intFromEnv(key string, fallback int) int {
	if raw := os.Getenv(key); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			return n
		}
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
