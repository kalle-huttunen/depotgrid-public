package app

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"

	depotgridv1 "depotgrid/gen/go/depotgrid/v1"
	"depotgrid/pkg/featureflags"
	"depotgrid/pkg/singlecache"
	"depotgrid/pkg/telemetry"
	"depotgrid/services/web-bff/internal/adapters"
	"depotgrid/services/web-bff/internal/domain"
)

// BFFMetrics tracks singleflight stampede savings and circuit-breaker open states.
type BFFMetrics interface {
	IncCoalesced(resource string)
	SetBreakerState(widget string, open bool)
}

// CatalogBrowseView shapes the storefront home response.
type CatalogBrowseView struct {
	Games                []*depotgridv1.GameSummary `json:"games"`
	ActiveCampaignBanner string                     `json:"active_campaign_banner"`
	BundlePricingActive  bool                       `json:"bundle_pricing_active"`
	CacheOutcome         string                     `json:"cache_outcome"`
	ShedWidgets          []string                   `json:"shed_widgets"`
	Hops                 []telemetry.HopRecord      `json:"hops"`
}

// GameDetailView shapes the game detail page with graceful widget shedding metadata.
type GameDetailView struct {
	Game                *depotgridv1.GameDetail           `json:"game"`
	BundlePricingActive bool                              `json:"bundle_pricing_active"`
	Recommendations     []*depotgridv1.RecommendationItem `json:"recommendations,omitempty"`
	Reviews             *depotgridv1.ReviewsSummary       `json:"reviews,omitempty"`
	ActivityFeed        []*depotgridv1.ActivityItem       `json:"activity_feed,omitempty"`
	PlayerCounts        map[string]int32                  `json:"player_counts,omitempty"`
	ShedWidgets         []string                          `json:"shed_widgets"`
	CacheOutcome        string                            `json:"cache_outcome"`
	Hops                []telemetry.HopRecord             `json:"hops"`
}

// LibraryEntryView merges a depot license with game metadata and a copyable depotctl command.
type LibraryEntryView struct {
	GameID             string `json:"game_id"`
	Slug               string `json:"slug"`
	Title              string `json:"title"`
	CoverSeed          string `json:"cover_seed"`
	StudioName         string `json:"studio_name"`
	SourceOrderID      string `json:"source_order_id"`
	GrantedAtUnixMs    int64  `json:"granted_at_unix_ms"`
	LatestBuildVersion string `json:"latest_build_version"`
	LatestSigningKeyID string `json:"latest_signing_key_id"`
	LatestTotalBytes   int64  `json:"latest_total_bytes"`
	LatestChunkCount   int32  `json:"latest_chunk_count"`
	DepotctlCommand    string `json:"depotctl_command"`
}

// LibraryView returns the player's owned games, active signing keys, and hop trace.
type LibraryView struct {
	AccountID   string                `json:"account_id"`
	Items       []LibraryEntryView    `json:"items"`
	SigningKeys []SigningKeySummary   `json:"signing_keys"`
	Hops        []telemetry.HopRecord `json:"hops"`
}

// Service coordinates BFF caching, circuit-breaker load shedding, OpenFeature, and SSE broadcasts.
type Service struct {
	meta        telemetry.ServiceMeta
	upstreams   *adapters.UpstreamClients
	cache       *singlecache.Cache
	flags       *featureflags.Client
	hub         *SSEHub
	metrics     BFFMetrics
	breakers    map[string]*domain.SlidingBreaker
	publicDepot string
}

// NewService initializes web-bff orchestration and per-widget sliding breakers.
func NewService(
	meta telemetry.ServiceMeta,
	upstreams *adapters.UpstreamClients,
	cache *singlecache.Cache,
	flags *featureflags.Client,
	hub *SSEHub,
	metrics BFFMetrics,
	p95Limit time.Duration,
	errRatio float64,
	publicDepotURL string,
) *Service {
	breakers := make(map[string]*domain.SlidingBreaker, 4)
	for _, w := range domain.AllWidgets() {
		breakers[w] = domain.NewSlidingBreaker(p95Limit, errRatio, 8*time.Second)
		if metrics != nil {
			metrics.SetBreakerState(w, false)
		}
	}
	if publicDepotURL == "" {
		publicDepotURL = "http://127.0.0.1:8580"
	}
	return &Service{
		meta:        meta,
		upstreams:   upstreams,
		cache:       cache,
		flags:       flags,
		hub:         hub,
		metrics:     metrics,
		breakers:    breakers,
		publicDepot: publicDepotURL,
	}
}

type cachedListPayload struct {
	Games  []*depotgridv1.GameSummary `json:"games"`
	Banner string                     `json:"banner"`
	Hop    telemetry.HopRecord        `json:"hop"`
}

// BrowseCatalog serves filtered game cards through Redis singleflight caching.
func (s *Service) BrowseCatalog(ctx context.Context, region, query, genre string, onSaleOnly bool, previewGroup string) (CatalogBrowseView, error) {
	start := time.Now()
	if region == "" {
		region = "EU"
	}
	cacheKey := fmt.Sprintf("bff:list:%s:%s:%s:%t", region, query, genre, onSaleOnly)
	raw, outcome, err := s.cache.GetOrLoad(ctx, cacheKey, func(lCtx context.Context) ([]byte, error) {
		resp, hop, rpcErr := s.upstreams.ListGames(lCtx, &depotgridv1.ListGamesRequest{
			RegionCode:  region,
			SearchQuery: query,
			GenreFilter: genre,
			OnSaleOnly:  onSaleOnly,
		})
		if rpcErr != nil {
			return nil, rpcErr
		}
		return json.Marshal(cachedListPayload{Games: resp.GetGames(), Banner: resp.GetActiveCampaignBanner(), Hop: hop})
	})
	if err != nil {
		return CatalogBrowseView{}, err
	}
	if outcome == singlecache.OutcomeCoalesced && s.metrics != nil {
		s.metrics.IncCoalesced("catalog_list")
	}

	var cached cachedListPayload
	if err := json.Unmarshal(raw, &cached); err != nil {
		return CatalogBrowseView{}, err
	}

	bundleActive := s.flags != nil && s.flags.BundlePricingEnabled(ctx, previewGroup)
	shed := s.currentShedWidgets(ctx)
	hops := []telemetry.HopRecord{
		s.selfHop(ctx, outcome, time.Since(start)),
		cached.Hop,
	}
	s.publishTelemetry(ctx, outcome, bundleActive, shed, nil, hops)

	return CatalogBrowseView{
		Games:                cached.Games,
		ActiveCampaignBanner: cached.Banner,
		BundlePricingActive:  bundleActive,
		CacheOutcome:         outcome,
		ShedWidgets:          shed,
		Hops:                 hops,
	}, nil
}

type cachedGamePayload struct {
	Game *depotgridv1.GameDetail `json:"game"`
	Hop  telemetry.HopRecord     `json:"hop"`
}

// GetGameDetail coalesces core game lookups while evaluating the four enrichment circuit breakers concurrently.
func (s *Service) GetGameDetail(ctx context.Context, slug, region, previewGroup string) (GameDetailView, error) {
	start := time.Now()
	if region == "" {
		region = "EU"
	}
	cacheKey := fmt.Sprintf("bff:game:%s:%s", region, slug)
	raw, outcome, err := s.cache.GetOrLoad(ctx, cacheKey, func(lCtx context.Context) ([]byte, error) {
		resp, hop, rpcErr := s.upstreams.GetGame(lCtx, &depotgridv1.GetGameRequest{Slug: slug, RegionCode: region})
		if rpcErr != nil {
			return nil, rpcErr
		}
		return json.Marshal(cachedGamePayload{Game: resp.GetGame(), Hop: hop})
	})
	if err != nil {
		return GameDetailView{}, err
	}
	if outcome == singlecache.OutcomeCoalesced && s.metrics != nil {
		s.metrics.IncCoalesced("game_detail")
	}

	var core cachedGamePayload
	if err := json.Unmarshal(raw, &core); err != nil {
		return GameDetailView{}, err
	}

	bundleActive := s.flags != nil && s.flags.BundlePricingEnabled(ctx, previewGroup)
	view := GameDetailView{
		Game:                core.Game,
		BundlePricingActive: bundleActive,
		CacheOutcome:        outcome,
	}

	now := time.Now().UTC()
	var mu sync.Mutex
	var shed []string
	var wg sync.WaitGroup

	runWidget := func(widget string, fn func(context.Context) (time.Duration, error)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			forced := s.flags != nil && s.flags.IsWidgetShed(ctx, widget)
			brk := s.breakers[widget]
			if brk.ShouldShed(now, forced) {
				if s.metrics != nil {
					s.metrics.SetBreakerState(widget, true)
				}
				mu.Lock()
				shed = append(shed, widget)
				mu.Unlock()
				return
			}

			wCtx, cancel := context.WithTimeout(ctx, 160*time.Millisecond)
			defer cancel()
			dur, wErr := fn(wCtx)
			tripped := brk.Record(dur, wErr != nil, time.Now().UTC())
			if s.metrics != nil {
				s.metrics.SetBreakerState(widget, tripped)
			}
			if wErr != nil || tripped {
				mu.Lock()
				if wErr != nil {
					shed = append(shed, widget)
				}
				mu.Unlock()
			}
		}()
	}

	runWidget(domain.WidgetRecommendations, func(wCtx context.Context) (time.Duration, error) {
		items, dur, wErr := s.upstreams.GetRecommendations(wCtx, slug, region)
		if wErr == nil {
			mu.Lock()
			view.Recommendations = items
			mu.Unlock()
		}
		return dur, wErr
	})
	runWidget(domain.WidgetReviews, func(wCtx context.Context) (time.Duration, error) {
		rev, dur, wErr := s.upstreams.GetReviews(wCtx, slug)
		if wErr == nil {
			mu.Lock()
			view.Reviews = rev
			mu.Unlock()
		}
		return dur, wErr
	})
	runWidget(domain.WidgetActivityFeed, func(wCtx context.Context) (time.Duration, error) {
		act, dur, wErr := s.upstreams.GetActivity(wCtx, slug)
		if wErr == nil {
			mu.Lock()
			view.ActivityFeed = act
			mu.Unlock()
		}
		return dur, wErr
	})
	runWidget(domain.WidgetPlayerCounts, func(wCtx context.Context) (time.Duration, error) {
		pc, dur, wErr := s.upstreams.GetPlayers(wCtx, slug)
		if wErr == nil {
			mu.Lock()
			view.PlayerCounts = map[string]int32{
				"current_players":  pc.GetCurrentPlayers(),
				"peak_24h_players": pc.GetPeak_24HPlayers(),
			}
			mu.Unlock()
		}
		return dur, wErr
	})
	wg.Wait()

	sort.Strings(shed)
	view.ShedWidgets = shed
	view.Hops = []telemetry.HopRecord{
		s.selfHop(ctx, outcome, time.Since(start)),
		core.Hop,
	}
	s.publishTelemetry(ctx, outcome, bundleActive, shed, nil, view.Hops)
	return view, nil
}

// Checkout forwards purchase execution to commerce-ledger with OpenFeature dark-launch bundle state.
func (s *Service) Checkout(ctx context.Context, accountID, idemKey, region, paymentMethod string, gameIDs []string, previewGroup string) (*depotgridv1.OrderReceipt, []telemetry.HopRecord, error) {
	start := time.Now()
	bundleActive := s.flags != nil && s.flags.BundlePricingEnabled(ctx, previewGroup)
	cart := make([]*depotgridv1.CartItem, 0, len(gameIDs))
	for _, gid := range gameIDs {
		cart = append(cart, &depotgridv1.CartItem{GameId: gid})
	}
	resp, hop, err := s.upstreams.Checkout(ctx, &depotgridv1.CheckoutRequest{
		AccountId:          accountID,
		IdempotencyKey:     idemKey,
		RegionCode:         region,
		PaymentMethod:      paymentMethod,
		Items:              cart,
		ApplyBundlePreview: bundleActive,
	})
	hops := []telemetry.HopRecord{s.selfHop(ctx, singlecache.OutcomeBypass, time.Since(start)), hop}
	if err != nil {
		return nil, hops, err
	}
	s.publishTelemetry(ctx, singlecache.OutcomeBypass, bundleActive, s.currentShedWidgets(ctx), nil, hops)
	return resp.GetReceipt(), hops, nil
}

func (s *Service) GetWallet(ctx context.Context, accountID string) (*depotgridv1.GetWalletBalanceResponse, []telemetry.HopRecord, error) {
	start := time.Now()
	resp, hop, err := s.upstreams.GetWallet(ctx, accountID)
	return resp, []telemetry.HopRecord{s.selfHop(ctx, singlecache.OutcomeBypass, time.Since(start)), hop}, err
}

func (s *Service) CreditWallet(ctx context.Context, accountID, idemKey string, amountCents int64) (*depotgridv1.CreditDemoWalletResponse, []telemetry.HopRecord, error) {
	start := time.Now()
	resp, hop, err := s.upstreams.CreditWallet(ctx, accountID, idemKey, amountCents)
	return resp, []telemetry.HopRecord{s.selfHop(ctx, singlecache.OutcomeBypass, time.Since(start)), hop}, err
}

// GetLibrary merges player entitlements from depot-service with catalog game titles and active signing keys.
func (s *Service) GetLibrary(ctx context.Context, accountID, region string) (LibraryView, error) {
	start := time.Now()
	entResp, depotHop, err := s.upstreams.ListEntitlements(ctx, accountID)
	if err != nil {
		return LibraryView{}, err
	}
	catResp, catHop, err := s.upstreams.ListGames(ctx, &depotgridv1.ListGamesRequest{RegionCode: region})
	if err != nil {
		return LibraryView{}, err
	}
	keysResp, _, _ := s.upstreams.ListSigningKeys(ctx)

	gamesByID := make(map[string]*depotgridv1.GameSummary, len(catResp.GetGames()))
	for _, g := range catResp.GetGames() {
		gamesByID[g.GetId()] = g
	}

	items := make([]LibraryEntryView, 0, len(entResp.GetEntitlements()))
	for _, e := range entResp.GetEntitlements() {
		slug := e.GetGameId()
		title := e.GetGameId()
		cover := e.GetGameId()
		studio := "DepotGrid Studio"
		if g, ok := gamesByID[e.GetGameId()]; ok {
			slug = g.GetSlug()
			title = g.GetTitle()
			cover = g.GetCoverSeed()
			studio = g.GetStudio().GetDisplayName()
		}
		cmd := fmt.Sprintf("./bin/depotctl sync --rpc-url %s --account-id %s --game-id %s --dir ./downloads/%s",
			s.publicDepot, accountID, e.GetGameId(), slug)
	if e.GetLatestBuildVersion() == "" {
			cmd = ""
		}
		items = append(items, LibraryEntryView{
			GameID:             e.GetGameId(),
			Slug:               slug,
			Title:              title,
			CoverSeed:          cover,
			StudioName:         studio,
			SourceOrderID:      e.GetSourceOrderId(),
			GrantedAtUnixMs:    e.GetGrantedAtUnixMs(),
			LatestBuildVersion: e.GetLatestBuildVersion(),
			LatestSigningKeyID: e.GetLatestSigningKeyId(),
			LatestTotalBytes:   e.GetLatestTotalBytes(),
			LatestChunkCount:   e.GetLatestChunkCount(),
			DepotctlCommand:    cmd,
		})
	}

	var keySummaries []SigningKeySummary
	for _, k := range keysResp {
		keySummaries = append(keySummaries, SigningKeySummary{KeyID: k.GetKeyId(), Status: k.GetStatus()})
	}

	hops := []telemetry.HopRecord{s.selfHop(ctx, singlecache.OutcomeBypass, time.Since(start)), depotHop, catHop}
	s.publishTelemetry(ctx, singlecache.OutcomeBypass, false, s.currentShedWidgets(ctx), keySummaries, hops)

	return LibraryView{
		AccountID:   accountID,
		Items:       items,
		SigningKeys: keySummaries,
		Hops:        hops,
	}, nil
}

func (s *Service) currentShedWidgets(ctx context.Context) []string {
	now := time.Now().UTC()
	var shed []string
	for _, w := range domain.AllWidgets() {
		forced := s.flags != nil && s.flags.IsWidgetShed(ctx, w)
		tripped := s.breakers[w].ShouldShed(now, forced)
		if s.metrics != nil {
			s.metrics.SetBreakerState(w, tripped)
		}
		if tripped {
			shed = append(shed, w)
		}
	}
	sort.Strings(shed)
	return shed
}

// CurrentSnapshot returns the latest SSE snapshot refreshed with live breaker and flag states so expired opens clear immediately.
func (s *Service) CurrentSnapshot(ctx context.Context) TelemetrySnapshot {
	snap := s.hub.Latest()
	shed := s.currentShedWidgets(ctx)
	states := make(map[string]bool, 4)
	for _, w := range domain.AllWidgets() {
		states[w] = false
	}
	for _, sw := range shed {
		states[sw] = true
	}
	snap.ShedWidgets = shed
	snap.BreakerStates = states
	snap.UpdatedAtUnixMs = time.Now().UTC().UnixMilli()
	return snap
}

// BroadcastRefreshedTelemetry pushes current breaker and flag states to all connected SSE clients.
func (s *Service) BroadcastRefreshedTelemetry(ctx context.Context) {
	if s.hub == nil {
		return
	}
	s.hub.Publish(s.CurrentSnapshot(ctx))
}

func (s *Service) selfHop(ctx context.Context, cacheOutcome string, elapsed time.Duration) telemetry.HopRecord {
	return telemetry.HopRecord{
		Service:     s.meta.ServiceName,
		Version:     s.meta.ServiceVersion,
		Track:       s.meta.Track,
		Pod:         s.meta.PodName,
		SchemaPhase: s.meta.SchemaPhase,
		Cache:       cacheOutcome,
		LatencyMs:   float64(elapsed.Microseconds()) / 1000.0,
		TraceID:     telemetry.TraceIDFromContext(ctx),
	}
}

func (s *Service) publishTelemetry(ctx context.Context, cacheOutcome string, bundleActive bool, shed []string, keys []SigningKeySummary, hops []telemetry.HopRecord) {
	if s.hub == nil {
		return
	}
	states := make(map[string]bool, 4)
	for _, w := range domain.AllWidgets() {
		states[w] = false
	}
	for _, sw := range shed {
		states[sw] = true
	}
	s.hub.Publish(TelemetrySnapshot{
		Track:               s.meta.Track,
		Revision:            s.meta.ServiceVersion,
		Pod:                 s.meta.PodName,
		SchemaPhase:         s.meta.SchemaPhase,
		TraceID:             telemetry.TraceIDFromContext(ctx),
		CacheOutcome:        cacheOutcome,
		BundlePricingActive: bundleActive,
		ShedWidgets:         shed,
		BreakerStates:       states,
		SigningKeys:         keys,
		Hops:                hops,
	})
}
