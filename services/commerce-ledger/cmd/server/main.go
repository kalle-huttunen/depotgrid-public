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
	"depotgrid/pkg/outbox"
	"depotgrid/pkg/telemetry"
	"depotgrid/services/commerce-ledger/internal/adapters"
	"depotgrid/services/commerce-ledger/internal/api"
	"depotgrid/services/commerce-ledger/internal/app"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type promCheckoutMetrics struct {
	track     string
	reqs      *prometheus.CounterVec
	dur       *prometheus.HistogramVec
	imbalance *prometheus.CounterVec
	outboxLag *prometheus.GaugeVec
}

func newPromCheckoutMetrics(reg prometheus.Registerer, track string) *promCheckoutMetrics {
	reqs := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "commerce_checkout_requests_total",
		Help: "Checkout attempts labeled by status, payment_method, and track.",
	}, []string{"status", "payment_method", "track"})
	dur := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "commerce_checkout_duration_seconds",
		Help:    "Checkout execution latency distribution.",
		Buckets: []float64{0.01, 0.025, 0.05, 0.1, 0.15, 0.25, 0.5, 1.0, 2.5},
	}, []string{"track"})
	imbalance := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "commerce_ledger_imbalance_total",
		Help: "Count of detected unbalanced double-entry ledger transactions (must remain 0).",
	}, []string{"service"})
	lag := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "commerce_outbox_oldest_unpushed_seconds",
		Help: "Age in seconds of the oldest unpublished outbox row.",
	}, []string{"service"})
	reg.MustRegister(reqs, dur, imbalance, lag)
	imbalance.WithLabelValues("commerce-ledger").Add(0)
	lag.WithLabelValues("commerce-ledger").Set(0)
	return &promCheckoutMetrics{track: track, reqs: reqs, dur: dur, imbalance: imbalance, outboxLag: lag}
}

func (m *promCheckoutMetrics) ObserveCheckout(status, paymentMethod string, elapsed time.Duration) {
	if paymentMethod == "" {
		paymentMethod = "unknown"
	}
	m.reqs.WithLabelValues(status, paymentMethod, m.track).Inc()
	m.dur.WithLabelValues(m.track).Observe(elapsed.Seconds())
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	meta := telemetry.MetaFromEnv("commerce-ledger", "stable")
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
	if err := outbox.EnsureJetStreamStreams(js); err != nil {
		logger.Warn("ensure jetstream streams warning", slog.String("err", err.Error()))
	}

	reg := prometheus.NewRegistry()
	rpcMetrics := telemetry.NewRPCMetrics(reg)
	chkMetrics := newPromCheckoutMetrics(reg, meta.Track)

	repo := adapters.NewPostgresLedgerRepo(pool)
	pricer := adapters.NewCatalogRPCClient(envOr("CATALOG_RPC_URL", "http://127.0.0.1:8501"), nil)
	psp := adapters.NewPSPSimulator(floatFromEnv("PSP_FAILURE_RATIO", 0.0), durationMsFromEnv("PSP_LATENCY_MS", 15))
	svc := app.NewService(repo, pricer, psp, chkMetrics)

	poller := outbox.NewPoller(pool, outbox.NewJetStreamPublisher(js), 50)
	pollInterval := durationMsFromEnv("OUTBOX_POLL_INTERVAL_MS", 250)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		ticker := time.NewTicker(pollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				fCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				_, _ = poller.FlushBatch(fCtx)
				cancel()
				return
			case <-ticker.C:
				fCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
				_, _ = poller.FlushBatch(fCtx)
				if age, lErr := poller.OldestUnpushedAgeSeconds(fCtx); lErr == nil {
					chkMetrics.outboxLag.WithLabelValues("commerce-ledger").Set(age)
				}
				cancel()
			}
		}
	}()

	rpcPath, rpcHandler := depotgridv1connect.NewCommerceServiceHandler(api.NewHandler(svc))
	coord := health.NewCoordinator(func(pCtx context.Context) error {
		return pool.Ping(pCtx)
	})

	mux := http.NewServeMux()
	coord.RegisterHandlers(mux)
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	mux.Handle(rpcPath, rpcHandler)

	addr := envOr("HTTP_ADDR", ":8502")
	srv := &http.Server{
		Addr:              addr,
		Handler:           telemetry.WrapHTTPHandler(meta, rpcMetrics, mux),
		ReadHeaderTimeout: 5 * time.Second,
	}

	coord.MarkStarted()
	logger.Info("commerce-ledger listening", slog.String("addr", addr), slog.String("track", meta.Track))

	err = coord.ServeWithGracefulDrain(
		ctx,
		srv,
		durationMsFromEnv("DRAIN_PRE_WAIT_MS", 2000),
		durationMsFromEnv("SHUTDOWN_TIMEOUT_MS", 10000),
		func(sCtx context.Context) error {
			<-workerDone
			return otelShutdown(sCtx)
		},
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
		if f, err := strconv.ParseFloat(raw, 64); err == nil && f >= 0 {
			return f
		}
	}
	return fallback
}
