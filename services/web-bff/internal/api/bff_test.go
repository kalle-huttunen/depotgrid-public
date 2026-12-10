package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	depotgridv1 "depotgrid/gen/go/depotgrid/v1"
	"depotgrid/gen/go/depotgrid/v1/depotgridv1connect"
	"depotgrid/pkg/featureflags"
	"depotgrid/pkg/health"
	"depotgrid/pkg/singlecache"
	"depotgrid/pkg/telemetry"
	"depotgrid/services/web-bff/internal/adapters"
	"depotgrid/services/web-bff/internal/app"

	"connectrpc.com/connect"
)

type stubCatalogHandler struct {
	depotgridv1connect.UnimplementedCatalogServiceHandler
	getGameCalls  atomic.Int32
	activityDelay atomic.Int64
}

func (s *stubCatalogHandler) GetGame(_ context.Context, req *connect.Request[depotgridv1.GetGameRequest]) (*connect.Response[depotgridv1.GetGameResponse], error) {
	s.getGameCalls.Add(1)
	time.Sleep(25 * time.Millisecond)
	resp := connect.NewResponse(&depotgridv1.GetGameResponse{
		Game: &depotgridv1.GameDetail{
			Id:        "game-karelian-signal",
			Slug:      req.Msg.GetSlug(),
			Title:     "Karelian Signal",
			CoverSeed: "aurora-teal-01",
			Studio:    &depotgridv1.Studio{Id: "st-1", DisplayName: "Northwind Foundry"},
			Price:     &depotgridv1.RegionalPrice{RegionCode: "EU", CurrencyCode: "EUR", BasePriceCents: 2999, DiscountPercent: 40, FinalPriceCents: 1799},
		},
	})
	resp.Header().Set(telemetry.HeaderTrack, "stable")
	resp.Header().Set(telemetry.HeaderRevision, "v1.1.0")
	resp.Header().Set(telemetry.HeaderPod, "catalog-pod-1")
	return resp, nil
}

func (s *stubCatalogHandler) GetRecommendations(_ context.Context, _ *connect.Request[depotgridv1.GetRecommendationsRequest]) (*connect.Response[depotgridv1.GetRecommendationsResponse], error) {
	return connect.NewResponse(&depotgridv1.GetRecommendationsResponse{}), nil
}

func (s *stubCatalogHandler) GetReviewsSummary(_ context.Context, _ *connect.Request[depotgridv1.GetReviewsSummaryRequest]) (*connect.Response[depotgridv1.GetReviewsSummaryResponse], error) {
	return connect.NewResponse(&depotgridv1.GetReviewsSummaryResponse{
		Summary: &depotgridv1.ReviewsSummary{PositiveRatings: 400, TotalRatings: 420, PositivePercent: 95, Headline: "Overwhelmingly Positive"},
	}), nil
}

func (s *stubCatalogHandler) GetActivityFeed(ctx context.Context, _ *connect.Request[depotgridv1.GetActivityFeedRequest]) (*connect.Response[depotgridv1.GetActivityFeedResponse], error) {
	if d := s.activityDelay.Load(); d > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(d) * time.Millisecond):
		}
	}
	return connect.NewResponse(&depotgridv1.GetActivityFeedResponse{}), nil
}

func (s *stubCatalogHandler) GetPlayerCounts(_ context.Context, _ *connect.Request[depotgridv1.GetPlayerCountsRequest]) (*connect.Response[depotgridv1.GetPlayerCountsResponse], error) {
	return connect.NewResponse(&depotgridv1.GetPlayerCountsResponse{CurrentPlayers: 1840, Peak_24HPlayers: 3290}), nil
}

func TestBFFStampedeCoalescingOpenFeatureAndAutomaticShedding(t *testing.T) {
	stubCat := &stubCatalogHandler{}
	catPath, catHandler := depotgridv1connect.NewCatalogServiceHandler(stubCat)
	catMux := http.NewServeMux()
	catMux.Handle(catPath, catHandler)
	catSrv := httptest.NewServer(catMux)
	defer catSrv.Close()

	meta := telemetry.ServiceMeta{
		ServiceName:    "web-bff",
		ServiceVersion: "v1.2.0",
		Track:          "green",
		PodName:        "web-bff-green-1",
		SchemaPhase:    "expand-004",
	}
	_, _ = telemetry.SetupOTel(context.Background(), meta, "")

	ffClient, err := featureflags.NewClient("bff-test", featureflags.NewProvider(nil))
	if err != nil {
		t.Fatalf("featureflags: %v", err)
	}
	upstreams := adapters.NewUpstreamClients(catSrv.URL, catSrv.URL, catSrv.URL, catSrv.Client())
	cache := singlecache.New(nil, 5*time.Second, 60*time.Second)
	hub := app.NewSSEHub(meta)
	svc := app.NewService(meta, upstreams, cache, ffClient, hub, nil, 80*time.Millisecond, 0.02, "http://127.0.0.1:8580")

	mux := http.NewServeMux()
	coord := health.NewCoordinator(nil)
	coord.MarkStarted()
	coord.RegisterHandlers(mux)
	NewRouter(svc, hub, ffClient, "", "local-dev-operator").Register(mux)
	bffSrv := httptest.NewServer(telemetry.WrapHTTPHandler(meta, nil, mux))
	defer bffSrv.Close()

	// Unauthenticated POST /api/v1/operator/flags must be rejected with 403 Forbidden.
	unauthResp, err := http.Post(bffSrv.URL+"/api/v1/operator/flags", "application/json", strings.NewReader(`{"key":"shed.reviews","value":"true"}`))
	if err != nil {
		t.Fatalf("POST operator flags: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden without operator code, got %d", unauthResp.StatusCode)
	}

	authReq, _ := http.NewRequest(http.MethodPost, bffSrv.URL+"/api/v1/operator/flags", strings.NewReader(`{"key":"shed.reviews","value":"false"}`))
	authReq.Header.Set("Content-Type", "application/json")
	authReq.Header.Set(telemetry.HeaderOperatorCode, "local-dev-operator")
	authResp, err := http.DefaultClient.Do(authReq)
	if err != nil {
		t.Fatalf("POST authorized operator flags: %v", err)
	}
	_ = authResp.Body.Close()
	if authResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK with operator code, got %d", authResp.StatusCode)
	}

	// 1. Fire 120 concurrent requests for karelian-signal -> coalesced into 1 upstream GetGame RPC.
	const callers = 120
	var wg sync.WaitGroup
	wg.Add(callers)
	for i := 0; i < callers; i++ {
		go func() {
			defer wg.Done()
			req, _ := http.NewRequest(http.MethodGet, bffSrv.URL+"/api/v1/games/karelian-signal", nil)
			req.Header.Set(telemetry.HeaderPreviewGroup, "insiders")
			resp, reqErr := http.DefaultClient.Do(req)
			if reqErr != nil {
				t.Errorf("GET game: %v", reqErr)
				return
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("unexpected status %d", resp.StatusCode)
			}
		}()
	}
	wg.Wait()

	if calls := stubCat.getGameCalls.Load(); calls != 1 {
		t.Fatalf("expected 120 concurrent BFF requests to coalesce into 1 upstream GetGame call, got %d", calls)
	}

	// 2. Inject 220ms latency on GetActivityFeed -> trips activity_feed breaker and populates X-Depot-Shed-Flags.
	stubCat.activityDelay.Store(220)
	_, _ = http.Get(bffSrv.URL + "/api/v1/games/ironveil-tactics")

	resp2, err := http.Get(bffSrv.URL + "/api/v1/games/ironveil-tactics")
	if err != nil {
		t.Fatalf("GET after latency spike: %v", err)
	}
	defer func() { _ = resp2.Body.Close() }()

	shedHdr := resp2.Header.Get(telemetry.HeaderShedFlags)
	if !strings.Contains(shedHdr, "activity_feed") {
		t.Fatalf("expected X-Depot-Shed-Flags to include activity_feed, got %q", shedHdr)
	}

	var detail app.GameDetailView
	if err := json.NewDecoder(resp2.Body).Decode(&detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if len(detail.Hops) < 2 || detail.Hops[0].Track != "green" {
		t.Fatalf("expected BFF green hop + catalog hop, got %+v", detail.Hops)
	}
}
