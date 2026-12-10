package app

import (
	"context"
	"strings"
	"time"

	"depotgrid/services/catalog-pricing/internal/domain"
)

// Repository defines storage operations required by CatalogService use cases.
type Repository interface {
	ListGames(ctx context.Context, regionCode string, now time.Time) ([]domain.Game, error)
	GetGameBySlug(ctx context.Context, slug, regionCode string, now time.Time) (domain.Game, error)
	GetGameByID(ctx context.Context, gameID, regionCode string, now time.Time) (domain.Game, error)
	GetRecommendations(ctx context.Context, slug, regionCode string, now time.Time) ([]domain.Recommendation, error)
	GetReviewsSummary(ctx context.Context, slug string) (domain.ReviewsSummary, error)
	GetActivityFeed(ctx context.Context, slug string) ([]domain.ActivityItem, error)
	GetPlayerCounts(ctx context.Context, slug string) (domain.PlayerCounts, error)
}

// FaultPolicy exposes dynamic latency injection for flash-sale circuit-breaker drills.
type FaultPolicy interface {
	EnrichmentLatency(ctx context.Context) time.Duration
}

// Service orchestrates catalog queries and isolates sheddable enrichment faults.
type Service struct {
	repo   Repository
	faults FaultPolicy
	clock  func() time.Time
}

// NewService constructs a catalog application service.
func NewService(repo Repository, faults FaultPolicy) *Service {
	return &Service{
		repo:   repo,
		faults: faults,
		clock:  func() time.Time { return time.Now().UTC() },
	}
}

// ListGames returns filtered regional catalog summaries and any active sale campaign banner.
func (s *Service) ListGames(ctx context.Context, filter domain.ListFilter) ([]domain.Game, string, error) {
	region := domain.NormalizeRegion(filter.RegionCode)
	all, err := s.repo.ListGames(ctx, region, s.clock())
	if err != nil {
		return nil, "", err
	}
	var activeBanner string
	for _, g := range all {
		if g.Price.CampaignName != "" {
			activeBanner = g.Price.CampaignName
			break
		}
	}
	filtered := domain.FilterGames(all, filter)
	return filtered, activeBanner, nil
}

// GetGame returns full details and regional sale price for slug.
func (s *Service) GetGame(ctx context.Context, slug, regionCode string) (domain.Game, error) {
	cleanSlug := strings.TrimSpace(slug)
	if cleanSlug == "" {
		return domain.Game{}, domain.ErrInvalidInput
	}
	return s.repo.GetGameBySlug(ctx, cleanSlug, domain.NormalizeRegion(regionCode), s.clock())
}

// GetRegionalPrice looks up authoritative checkout pricing by game ID and region.
func (s *Service) GetRegionalPrice(ctx context.Context, gameID, regionCode string) (domain.Game, error) {
	cleanID := strings.TrimSpace(gameID)
	if cleanID == "" {
		return domain.Game{}, domain.ErrInvalidInput
	}
	return s.repo.GetGameByID(ctx, cleanID, domain.NormalizeRegion(regionCode), s.clock())
}

// GetRecommendations fetches related games for slug.
func (s *Service) GetRecommendations(ctx context.Context, slug, regionCode string) ([]domain.Recommendation, error) {
	if strings.TrimSpace(slug) == "" {
		return nil, domain.ErrInvalidInput
	}
	return s.repo.GetRecommendations(ctx, slug, domain.NormalizeRegion(regionCode), s.clock())
}

// GetReviewsSummary fetches aggregated player rating metrics for slug.
func (s *Service) GetReviewsSummary(ctx context.Context, slug string) (domain.ReviewsSummary, error) {
	if strings.TrimSpace(slug) == "" {
		return domain.ReviewsSummary{}, domain.ErrInvalidInput
	}
	return s.repo.GetReviewsSummary(ctx, slug)
}

// GetActivityFeed fetches recent patch notes and applies optional drill latency.
func (s *Service) GetActivityFeed(ctx context.Context, slug string) ([]domain.ActivityItem, error) {
	if strings.TrimSpace(slug) == "" {
		return nil, domain.ErrInvalidInput
	}
	if err := s.applyEnrichmentFault(ctx); err != nil {
		return nil, err
	}
	return s.repo.GetActivityFeed(ctx, slug)
}

// GetPlayerCounts fetches concurrent player counts and applies optional drill latency.
func (s *Service) GetPlayerCounts(ctx context.Context, slug string) (domain.PlayerCounts, error) {
	if strings.TrimSpace(slug) == "" {
		return domain.PlayerCounts{}, domain.ErrInvalidInput
	}
	if err := s.applyEnrichmentFault(ctx); err != nil {
		return domain.PlayerCounts{}, err
	}
	return s.repo.GetPlayerCounts(ctx, slug)
}

func (s *Service) applyEnrichmentFault(ctx context.Context) error {
	if s.faults == nil {
		return nil
	}
	delay := s.faults.EnrichmentLatency(ctx)
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
