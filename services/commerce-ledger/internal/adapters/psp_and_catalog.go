package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"net/http"
	"time"

	depotgridv1 "depotgrid/gen/go/depotgrid/v1"
	"depotgrid/gen/go/depotgrid/v1/depotgridv1connect"
	"depotgrid/pkg/telemetry"
	"depotgrid/services/commerce-ledger/internal/domain"

	"connectrpc.com/connect"
)

// PSPSimulator models external payment capture with deterministic fault-ratio hooks for canary drills.
type PSPSimulator struct {
	failureRatio float64
	latency      time.Duration
}

// NewPSPSimulator creates a payment capture simulator.
func NewPSPSimulator(failureRatio float64, latency time.Duration) *PSPSimulator {
	return &PSPSimulator{failureRatio: failureRatio, latency: latency}
}

// Capture executes simulated payment authorization and returns a PSP reference or ErrPSPCaptureFailed.
func (p *PSPSimulator) Capture(ctx context.Context, idempotencyKey string, amountCents int64, currency string) (string, error) {
	if p.latency > 0 {
		t := time.NewTimer(p.latency)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-t.C:
		}
	}

	sum := sha256.Sum256([]byte(idempotencyKey))
	bucket := binary.BigEndian.Uint32(sum[:4]) % 10000
	threshold := uint32(p.failureRatio * 10000)
	if p.failureRatio > 0 && bucket < threshold {
		return "", fmt.Errorf("%w (simulated fault ratio %.2f)", domain.ErrPSPCaptureFailed, p.failureRatio)
	}
	return fmt.Sprintf("psp_%s_%d_%x", currency, amountCents, sum[:4]), nil
}

// CatalogRPCClient fetches authoritative regional prices from catalog-pricing.
type CatalogRPCClient struct {
	cli depotgridv1connect.CatalogServiceClient
}

// NewCatalogRPCClient constructs a Connect-RPC catalog pricing client.
func NewCatalogRPCClient(baseURL string, httpClient *http.Client) *CatalogRPCClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 3 * time.Second}
	}
	return &CatalogRPCClient{
		cli: depotgridv1connect.NewCatalogServiceClient(httpClient, baseURL),
	}
}

// ResolveCartPrices fetches current regional prices for each gameID.
func (c *CatalogRPCClient) ResolveCartPrices(ctx context.Context, gameIDs []string, regionCode string) ([]domain.PricedItem, error) {
	items := make([]domain.PricedItem, 0, len(gameIDs))
	for _, gid := range gameIDs {
		req := connect.NewRequest(&depotgridv1.GetRegionalPriceRequest{
			GameId:     gid,
			RegionCode: regionCode,
		})
		telemetry.InjectTraceHeaders(ctx, req.Header())
		resp, err := c.cli.GetRegionalPrice(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("fetch regional price for %s: %w", gid, err)
		}
		pr := resp.Msg.GetPrice()
		items = append(items, domain.PricedItem{
			GameID:          resp.Msg.GetGameId(),
			Slug:            resp.Msg.GetSlug(),
			Title:           resp.Msg.GetTitle(),
			CurrencyCode:    pr.GetCurrencyCode(),
			UnitPriceCents:  pr.GetBasePriceCents(),
			DiscountPercent: pr.GetDiscountPercent(),
			FinalPriceCents: pr.GetFinalPriceCents(),
		})
	}
	return items, nil
}
