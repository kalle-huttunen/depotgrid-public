package api

import (
	"context"
	"errors"
	"time"

	depotgridv1 "depotgrid/gen/go/depotgrid/v1"
	"depotgrid/gen/go/depotgrid/v1/depotgridv1connect"
	"depotgrid/services/catalog-pricing/internal/app"
	"depotgrid/services/catalog-pricing/internal/domain"

	"connectrpc.com/connect"
)

const rpcTimeout = 3 * time.Second

// Handler exposes CatalogService over Connect-RPC.
type Handler struct {
	depotgridv1connect.UnimplementedCatalogServiceHandler
	svc *app.Service
}

// NewHandler wraps app.Service as a Connect-RPC handler.
func NewHandler(svc *app.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) ListGames(ctx context.Context, req *connect.Request[depotgridv1.ListGamesRequest]) (*connect.Response[depotgridv1.ListGamesResponse], error) {
	cCtx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()

	games, banner, err := h.svc.ListGames(cCtx, domain.ListFilter{
		RegionCode:  req.Msg.GetRegionCode(),
		SearchQuery: req.Msg.GetSearchQuery(),
		Genre:       req.Msg.GetGenreFilter(),
		OnSaleOnly:  req.Msg.GetOnSaleOnly(),
	})
	if err != nil {
		return nil, mapConnectErr(err)
	}

	summaries := make([]*depotgridv1.GameSummary, 0, len(games))
	for _, g := range games {
		summaries = append(summaries, toProtoSummary(g))
	}
	return connect.NewResponse(&depotgridv1.ListGamesResponse{
		Games:                summaries,
		ActiveCampaignBanner: banner,
	}), nil
}

func (h *Handler) GetGame(ctx context.Context, req *connect.Request[depotgridv1.GetGameRequest]) (*connect.Response[depotgridv1.GetGameResponse], error) {
	cCtx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()

	g, err := h.svc.GetGame(cCtx, req.Msg.GetSlug(), req.Msg.GetRegionCode())
	if err != nil {
		return nil, mapConnectErr(err)
	}
	return connect.NewResponse(&depotgridv1.GetGameResponse{Game: toProtoDetail(g)}), nil
}

func (h *Handler) GetRegionalPrice(ctx context.Context, req *connect.Request[depotgridv1.GetRegionalPriceRequest]) (*connect.Response[depotgridv1.GetRegionalPriceResponse], error) {
	cCtx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()

	g, err := h.svc.GetRegionalPrice(cCtx, req.Msg.GetGameId(), req.Msg.GetRegionCode())
	if err != nil {
		return nil, mapConnectErr(err)
	}
	return connect.NewResponse(&depotgridv1.GetRegionalPriceResponse{
		GameId: g.ID,
		Slug:   g.Slug,
		Title:  g.Title,
		Price:  toProtoPrice(g.Price),
	}), nil
}

func (h *Handler) GetRecommendations(ctx context.Context, req *connect.Request[depotgridv1.GetRecommendationsRequest]) (*connect.Response[depotgridv1.GetRecommendationsResponse], error) {
	cCtx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()

	recs, err := h.svc.GetRecommendations(cCtx, req.Msg.GetSlug(), req.Msg.GetRegionCode())
	if err != nil {
		return nil, mapConnectErr(err)
	}
	out := make([]*depotgridv1.RecommendationItem, 0, len(recs))
	for _, r := range recs {
		out = append(out, &depotgridv1.RecommendationItem{
			Slug:            r.Slug,
			Title:           r.Title,
			Tagline:         r.Tagline,
			CoverSeed:       r.CoverSeed,
			FinalPriceCents: r.FinalPriceCents,
			CurrencyCode:    r.CurrencyCode,
		})
	}
	return connect.NewResponse(&depotgridv1.GetRecommendationsResponse{Items: out}), nil
}

func (h *Handler) GetReviewsSummary(ctx context.Context, req *connect.Request[depotgridv1.GetReviewsSummaryRequest]) (*connect.Response[depotgridv1.GetReviewsSummaryResponse], error) {
	cCtx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()

	rev, err := h.svc.GetReviewsSummary(cCtx, req.Msg.GetSlug())
	if err != nil {
		return nil, mapConnectErr(err)
	}
	return connect.NewResponse(&depotgridv1.GetReviewsSummaryResponse{
		Summary: &depotgridv1.ReviewsSummary{
			PositiveRatings: rev.PositiveRatings,
			TotalRatings:    rev.TotalRatings,
			PositivePercent: rev.PositivePercent,
			Headline:        rev.Headline,
		},
	}), nil
}

func (h *Handler) GetActivityFeed(ctx context.Context, req *connect.Request[depotgridv1.GetActivityFeedRequest]) (*connect.Response[depotgridv1.GetActivityFeedResponse], error) {
	cCtx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()

	items, err := h.svc.GetActivityFeed(cCtx, req.Msg.GetSlug())
	if err != nil {
		return nil, mapConnectErr(err)
	}
	out := make([]*depotgridv1.ActivityItem, 0, len(items))
	for _, it := range items {
		out = append(out, &depotgridv1.ActivityItem{
			Id:                it.ID,
			Kind:              it.Kind,
			Summary:           it.Summary,
			PublishedAtUnixMs: it.PublishedAt,
		})
	}
	return connect.NewResponse(&depotgridv1.GetActivityFeedResponse{Items: out}), nil
}

func (h *Handler) GetPlayerCounts(ctx context.Context, req *connect.Request[depotgridv1.GetPlayerCountsRequest]) (*connect.Response[depotgridv1.GetPlayerCountsResponse], error) {
	cCtx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()

	pc, err := h.svc.GetPlayerCounts(cCtx, req.Msg.GetSlug())
	if err != nil {
		return nil, mapConnectErr(err)
	}
	return connect.NewResponse(&depotgridv1.GetPlayerCountsResponse{
		CurrentPlayers:  pc.CurrentPlayers,
		Peak_24HPlayers: pc.Peak24hPlayers,
	}), nil
}

func toProtoStudio(s domain.Studio) *depotgridv1.Studio {
	return &depotgridv1.Studio{
		Id:          s.ID,
		Slug:        s.Slug,
		DisplayName: s.DisplayName,
		CountryCode: s.CountryCode,
	}
}

func toProtoPrice(p domain.RegionalPrice) *depotgridv1.RegionalPrice {
	return &depotgridv1.RegionalPrice{
		RegionCode:      p.RegionCode,
		CurrencyCode:    p.CurrencyCode,
		BasePriceCents:  p.BasePriceCents,
		DiscountPercent: p.DiscountPercent,
		FinalPriceCents: p.FinalPriceCents,
		CampaignName:    p.CampaignName,
	}
}

func toProtoSummary(g domain.Game) *depotgridv1.GameSummary {
	return &depotgridv1.GameSummary{
		Id:        g.ID,
		Slug:      g.Slug,
		Title:     g.Title,
		Tagline:   g.Tagline,
		Genres:    g.Genres,
		CoverSeed: g.CoverSeed,
		Studio:    toProtoStudio(g.Studio),
		Price:     toProtoPrice(g.Price),
	}
}

func toProtoDetail(g domain.Game) *depotgridv1.GameDetail {
	return &depotgridv1.GameDetail{
		Id:               g.ID,
		Slug:             g.Slug,
		Title:            g.Title,
		Tagline:          g.Tagline,
		Description:      g.Description,
		Genres:           g.Genres,
		CoverSeed:        g.CoverSeed,
		ReleasedAtUnixMs: g.ReleasedAt.UnixMilli(),
		Studio:           toProtoStudio(g.Studio),
		Price:            toProtoPrice(g.Price),
	}
}

func mapConnectErr(err error) error {
	switch {
	case errors.Is(err, domain.ErrGameNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, domain.ErrInvalidInput):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}
