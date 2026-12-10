package servertest

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"

	"depotgrid/gen/go/depotgrid/v1/depotgridv1connect"
	"depotgrid/pkg/s3presign"
	"depotgrid/services/depot-service/internal/adapters"
	"depotgrid/services/depot-service/internal/api"
	"depotgrid/services/depot-service/internal/app"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/prometheus/client_golang/prometheus"
)

// Harness exposes a wired DepotService httptest.Server for black-box CLI integration tests.
type Harness struct {
	Server         *httptest.Server
	HasEntitlement func(ctx context.Context, accountID, gameID string) (bool, error)
}

// Start boots an in-process DepotService backed by pool, js, and presigner.
func Start(ctx context.Context, pool *pgxpool.Pool, js nats.JetStreamContext, presigner *s3presign.Presigner) (*Harness, error) {
	repo := adapters.NewPostgresDepotRepo(pool)
	reg := prometheus.NewRegistry()
	consumer := adapters.NewOrderConsumer(js, repo, slog.New(slog.NewTextHandler(os.Stdout, nil)), reg, "stable", 4)
	if err := consumer.Start(ctx); err != nil {
		return nil, err
	}
	svc := app.NewService(repo, presigner, nil)
	rpcPath, rpcHandler := depotgridv1connect.NewDepotServiceHandler(api.NewHandler(svc))
	mux := http.NewServeMux()
	mux.Handle(rpcPath, rpcHandler)
	return &Harness{
		Server:         httptest.NewServer(mux),
		HasEntitlement: repo.HasEntitlement,
	}, nil
}
