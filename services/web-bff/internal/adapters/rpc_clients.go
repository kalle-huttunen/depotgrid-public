package adapters

import (
	"context"
	"net/http"
	"time"

	depotgridv1 "depotgrid/gen/go/depotgrid/v1"
	"depotgrid/gen/go/depotgrid/v1/depotgridv1connect"
	"depotgrid/pkg/telemetry"

	"connectrpc.com/connect"
)

// UpstreamClients wraps Connect-RPC clients for catalog, commerce, and depot services
// while recording X-Depot-* hop telemetry from every downstream response.
type UpstreamClients struct {
	Catalog  depotgridv1connect.CatalogServiceClient
	Commerce depotgridv1connect.CommerceServiceClient
	Depot    depotgridv1connect.DepotServiceClient
}

// NewUpstreamClients constructs Connect-RPC clients sharing an instrumented HTTP client.
func NewUpstreamClients(catalogURL, commerceURL, depotURL string, httpClient *http.Client) *UpstreamClients {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 5 * time.Second}
	}
	return &UpstreamClients{
		Catalog:  depotgridv1connect.NewCatalogServiceClient(httpClient, catalogURL),
		Commerce: depotgridv1connect.NewCommerceServiceClient(httpClient, commerceURL),
		Depot:    depotgridv1connect.NewDepotServiceClient(httpClient, depotURL),
	}
}

func (u *UpstreamClients) ListGames(ctx context.Context, msg *depotgridv1.ListGamesRequest) (*depotgridv1.ListGamesResponse, telemetry.HopRecord, error) {
	req := connect.NewRequest(msg)
	telemetry.InjectTraceHeaders(ctx, req.Header())
	start := time.Now()
	resp, err := u.Catalog.ListGames(ctx, req)
	if err != nil {
		return nil, telemetry.HopRecord{Service: "catalog-pricing", LatencyMs: ms(time.Since(start))}, err
	}
	return resp.Msg, telemetry.ExtractHopFromHeader("catalog-pricing", resp.Header(), time.Since(start)), nil
}

func (u *UpstreamClients) GetGame(ctx context.Context, msg *depotgridv1.GetGameRequest) (*depotgridv1.GetGameResponse, telemetry.HopRecord, error) {
	req := connect.NewRequest(msg)
	telemetry.InjectTraceHeaders(ctx, req.Header())
	start := time.Now()
	resp, err := u.Catalog.GetGame(ctx, req)
	if err != nil {
		return nil, telemetry.HopRecord{Service: "catalog-pricing", LatencyMs: ms(time.Since(start))}, err
	}
	return resp.Msg, telemetry.ExtractHopFromHeader("catalog-pricing", resp.Header(), time.Since(start)), nil
}

func (u *UpstreamClients) GetRecommendations(ctx context.Context, slug, region string) ([]*depotgridv1.RecommendationItem, time.Duration, error) {
	req := connect.NewRequest(&depotgridv1.GetRecommendationsRequest{Slug: slug, RegionCode: region})
	telemetry.InjectTraceHeaders(ctx, req.Header())
	start := time.Now()
	resp, err := u.Catalog.GetRecommendations(ctx, req)
	if err != nil {
		return nil, time.Since(start), err
	}
	return resp.Msg.GetItems(), time.Since(start), nil
}

func (u *UpstreamClients) GetReviews(ctx context.Context, slug string) (*depotgridv1.ReviewsSummary, time.Duration, error) {
	req := connect.NewRequest(&depotgridv1.GetReviewsSummaryRequest{Slug: slug})
	telemetry.InjectTraceHeaders(ctx, req.Header())
	start := time.Now()
	resp, err := u.Catalog.GetReviewsSummary(ctx, req)
	if err != nil {
		return nil, time.Since(start), err
	}
	return resp.Msg.GetSummary(), time.Since(start), nil
}

func (u *UpstreamClients) GetActivity(ctx context.Context, slug string) ([]*depotgridv1.ActivityItem, time.Duration, error) {
	req := connect.NewRequest(&depotgridv1.GetActivityFeedRequest{Slug: slug})
	telemetry.InjectTraceHeaders(ctx, req.Header())
	start := time.Now()
	resp, err := u.Catalog.GetActivityFeed(ctx, req)
	if err != nil {
		return nil, time.Since(start), err
	}
	return resp.Msg.GetItems(), time.Since(start), nil
}

func (u *UpstreamClients) GetPlayers(ctx context.Context, slug string) (*depotgridv1.GetPlayerCountsResponse, time.Duration, error) {
	req := connect.NewRequest(&depotgridv1.GetPlayerCountsRequest{Slug: slug})
	telemetry.InjectTraceHeaders(ctx, req.Header())
	start := time.Now()
	resp, err := u.Catalog.GetPlayerCounts(ctx, req)
	if err != nil {
		return nil, time.Since(start), err
	}
	return resp.Msg, time.Since(start), nil
}

func (u *UpstreamClients) Checkout(ctx context.Context, msg *depotgridv1.CheckoutRequest) (*depotgridv1.CheckoutResponse, telemetry.HopRecord, error) {
	req := connect.NewRequest(msg)
	telemetry.InjectTraceHeaders(ctx, req.Header())
	start := time.Now()
	resp, err := u.Commerce.Checkout(ctx, req)
	if err != nil {
		return nil, telemetry.HopRecord{Service: "commerce-ledger", LatencyMs: ms(time.Since(start))}, err
	}
	return resp.Msg, telemetry.ExtractHopFromHeader("commerce-ledger", resp.Header(), time.Since(start)), nil
}

func (u *UpstreamClients) GetWallet(ctx context.Context, accountID string) (*depotgridv1.GetWalletBalanceResponse, telemetry.HopRecord, error) {
	req := connect.NewRequest(&depotgridv1.GetWalletBalanceRequest{AccountId: accountID})
	telemetry.InjectTraceHeaders(ctx, req.Header())
	start := time.Now()
	resp, err := u.Commerce.GetWalletBalance(ctx, req)
	if err != nil {
		return nil, telemetry.HopRecord{Service: "commerce-ledger", LatencyMs: ms(time.Since(start))}, err
	}
	return resp.Msg, telemetry.ExtractHopFromHeader("commerce-ledger", resp.Header(), time.Since(start)), nil
}

func (u *UpstreamClients) CreditWallet(ctx context.Context, accountID, idemKey string, amountCents int64) (*depotgridv1.CreditDemoWalletResponse, telemetry.HopRecord, error) {
	req := connect.NewRequest(&depotgridv1.CreditDemoWalletRequest{
		AccountId:      accountID,
		IdempotencyKey: idemKey,
		AmountCents:    amountCents,
	})
	telemetry.InjectTraceHeaders(ctx, req.Header())
	start := time.Now()
	resp, err := u.Commerce.CreditDemoWallet(ctx, req)
	if err != nil {
		return nil, telemetry.HopRecord{Service: "commerce-ledger", LatencyMs: ms(time.Since(start))}, err
	}
	return resp.Msg, telemetry.ExtractHopFromHeader("commerce-ledger", resp.Header(), time.Since(start)), nil
}

func (u *UpstreamClients) ListEntitlements(ctx context.Context, accountID string) (*depotgridv1.ListEntitlementsResponse, telemetry.HopRecord, error) {
	req := connect.NewRequest(&depotgridv1.ListEntitlementsRequest{AccountId: accountID})
	telemetry.InjectTraceHeaders(ctx, req.Header())
	start := time.Now()
	resp, err := u.Depot.ListEntitlements(ctx, req)
	if err != nil {
		return nil, telemetry.HopRecord{Service: "depot-service", LatencyMs: ms(time.Since(start))}, err
	}
	return resp.Msg, telemetry.ExtractHopFromHeader("depot-service", resp.Header(), time.Since(start)), nil
}

func (u *UpstreamClients) ListSigningKeys(ctx context.Context) ([]*depotgridv1.SigningKeyInfo, telemetry.HopRecord, error) {
	req := connect.NewRequest(&depotgridv1.ListSigningKeysRequest{})
	telemetry.InjectTraceHeaders(ctx, req.Header())
	start := time.Now()
	resp, err := u.Depot.ListSigningKeys(ctx, req)
	if err != nil {
		return nil, telemetry.HopRecord{Service: "depot-service", LatencyMs: ms(time.Since(start))}, err
	}
	return resp.Msg.GetKeys(), telemetry.ExtractHopFromHeader("depot-service", resp.Header(), time.Since(start)), nil
}

func ms(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000.0
}
