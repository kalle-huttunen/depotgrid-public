package domain

import (
	"testing"
	"time"
)

func TestComputeRegionalPriceSelectsHighestActiveWindowWithIntegerMath(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	sales := []SaleWindow{
		{
			ID:              "sw-expired",
			CampaignName:    "Summer Replay",
			DiscountPercent: 75,
			StartsAt:        now.Add(-72 * time.Hour),
			EndsAt:          now.Add(-24 * time.Hour),
		},
		{
			ID:              "sw-weekend",
			CampaignName:    "Weekend Spotlight",
			DiscountPercent: 25,
			StartsAt:        now.Add(-2 * time.Hour),
			EndsAt:          now.Add(24 * time.Hour),
		},
		{
			ID:              "sw-autumn",
			CampaignName:    "Autumn Engine Sale",
			DiscountPercent: 40,
			StartsAt:        now.Add(-12 * time.Hour),
			EndsAt:          now.Add(48 * time.Hour),
		},
	}

	got := ComputeRegionalPrice("eu", "EUR", 2999, sales, now)
	if got.RegionCode != "EU" || got.DiscountPercent != 40 || got.FinalPriceCents != 1799 {
		t.Fatalf("unexpected regional price calculation: %+v", got)
	}
	if got.CampaignName != "Autumn Engine Sale" {
		t.Fatalf("expected Autumn Engine Sale, got %q", got.CampaignName)
	}
}

func TestFilterGamesMatchesSearchGenreAndSalePredicates(t *testing.T) {
	games := []Game{
		{
			Slug:    "karelian-signal",
			Title:   "Karelian Signal",
			Tagline: "Cold-wave radio survival",
			Genres:  []string{"Survival", "Tactical"},
			Studio:  Studio{DisplayName: "Northwind Foundry"},
			Price:   RegionalPrice{DiscountPercent: 40, FinalPriceCents: 1799},
		},
		{
			Slug:    "amber-foundry",
			Title:   "Amber Foundry",
			Tagline: "Automated clockwork logistics",
			Genres:  []string{"Simulation"},
			Studio:  Studio{DisplayName: "Baltic Clockwork"},
			Price:   RegionalPrice{DiscountPercent: 0, FinalPriceCents: 2499},
		},
	}

	onSale := FilterGames(games, ListFilter{OnSaleOnly: true})
	if len(onSale) != 1 || onSale[0].Slug != "karelian-signal" {
		t.Fatalf("expected only karelian-signal on sale, got %+v", onSale)
	}

	byGenre := FilterGames(games, ListFilter{Genre: "simulation"})
	if len(byGenre) != 1 || byGenre[0].Slug != "amber-foundry" {
		t.Fatalf("expected amber-foundry for simulation genre, got %+v", byGenre)
	}
}
