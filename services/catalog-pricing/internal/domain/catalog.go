package domain

import (
	"errors"
	"strings"
	"time"
)

var (
	// ErrGameNotFound indicates no game matched the requested slug or ID.
	ErrGameNotFound = errors.New("game not found")
	// ErrInvalidInput indicates a malformed request parameter.
	ErrInvalidInput = errors.New("invalid catalog input")
)

// Studio describes a fictional game developer studio.
type Studio struct {
	ID          string
	Slug        string
	DisplayName string
	CountryCode string
}

// SaleWindow defines a scheduled promotional discount percentage.
type SaleWindow struct {
	ID              string
	GameID          string
	CampaignName    string
	DiscountPercent int32
	StartsAt        time.Time
	EndsAt          time.Time
}

// RegionalPrice holds integer minor-unit pricing before and after active sale discounts.
type RegionalPrice struct {
	RegionCode      string
	CurrencyCode    string
	BasePriceCents  int64
	DiscountPercent int32
	FinalPriceCents int64
	CampaignName    string
}

// Game represents a catalog game aggregate.
type Game struct {
	ID          string
	Slug        string
	Title       string
	Tagline     string
	Description string
	Genres      []string
	CoverSeed   string
	ReleasedAt  time.Time
	Studio      Studio
	Price       RegionalPrice
}

// Recommendation summarizes a related title for the game detail view.
type Recommendation struct {
	Slug            string
	Title           string
	Tagline         string
	CoverSeed       string
	FinalPriceCents int64
	CurrencyCode    string
}

// ReviewsSummary aggregates verified player ratings.
type ReviewsSummary struct {
	PositiveRatings int32
	TotalRatings    int32
	PositivePercent int32
	Headline        string
}

// ActivityItem describes one studio patch note or community announcement.
type ActivityItem struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Summary     string `json:"summary"`
	PublishedAt int64  `json:"published_at_unix_ms"`
}

// PlayerCounts holds concurrent player telemetry.
type PlayerCounts struct {
	CurrentPlayers int32
	Peak24hPlayers int32
}

// ListFilter specifies optional catalog browse filters.
type ListFilter struct {
	RegionCode  string
	SearchQuery string
	Genre       string
	OnSaleOnly  bool
}

// NormalizeRegion returns a canonical two-letter uppercase region code, defaulting to EU.
func NormalizeRegion(region string) string {
	trimmed := strings.ToUpper(strings.TrimSpace(region))
	if trimmed == "" {
		return "EU"
	}
	return trimmed
}

// ComputeRegionalPrice selects the highest active discount window at now using integer minor-unit math.
func ComputeRegionalPrice(regionCode, currencyCode string, baseCents int64, sales []SaleWindow, now time.Time) RegionalPrice {
	if baseCents < 0 {
		baseCents = 0
	}
	var bestPct int32
	var bestCampaign string
	for _, sw := range sales {
		if (now.Equal(sw.StartsAt) || now.After(sw.StartsAt)) && now.Before(sw.EndsAt) {
			if sw.DiscountPercent > bestPct {
				bestPct = sw.DiscountPercent
				bestCampaign = sw.CampaignName
			}
		}
	}
	if bestPct < 0 {
		bestPct = 0
	}
	if bestPct > 95 {
		bestPct = 95
	}
	finalCents := (baseCents * int64(100-bestPct)) / 100
	return RegionalPrice{
		RegionCode:      NormalizeRegion(regionCode),
		CurrencyCode:    currencyCode,
		BasePriceCents:  baseCents,
		DiscountPercent: bestPct,
		FinalPriceCents: finalCents,
		CampaignName:    bestCampaign,
	}
}

// ComputeReviewsSummary derives positive rating percentage and summary label.
func ComputeReviewsSummary(positive, total int32, customHeadline string) ReviewsSummary {
	if total <= 0 {
		return ReviewsSummary{Headline: "No ratings yet"}
	}
	if positive < 0 {
		positive = 0
	}
	if positive > total {
		positive = total
	}
	pct := (positive * 100) / total
	headline := customHeadline
	if headline == "" {
		switch {
		case pct >= 90:
			headline = "Overwhelmingly Positive"
		case pct >= 75:
			headline = "Very Positive"
		case pct >= 60:
			headline = "Mostly Positive"
		default:
			headline = "Mixed"
		}
	}
	return ReviewsSummary{
		PositiveRatings: positive,
		TotalRatings:    total,
		PositivePercent: pct,
		Headline:        headline,
	}
}

// FilterGames applies search, genre, and active-discount predicates deterministically.
func FilterGames(games []Game, f ListFilter) []Game {
	q := strings.ToLower(strings.TrimSpace(f.SearchQuery))
	genre := strings.ToLower(strings.TrimSpace(f.Genre))
	out := make([]Game, 0, len(games))

	for _, g := range games {
		if f.OnSaleOnly && g.Price.DiscountPercent <= 0 {
			continue
		}
		if genre != "" {
			matchedGenre := false
			for _, candidate := range g.Genres {
				if strings.EqualFold(candidate, genre) {
					matchedGenre = true
					break
				}
			}
			if !matchedGenre {
				continue
			}
		}
		if q != "" {
			haystack := strings.ToLower(g.Title + " " + g.Tagline + " " + g.Studio.DisplayName)
			if !strings.Contains(haystack, q) {
				continue
			}
		}
		out = append(out, g)
	}
	return out
}
