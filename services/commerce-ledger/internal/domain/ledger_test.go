package domain

import (
	"testing"
	"time"
)

func TestBuildCheckoutPlanConservesEveryCentInDoubleEntryLedger(t *testing.T) {
	items := []PricedItem{
		{
			GameID:          "game-karelian-signal",
			Slug:            "karelian-signal",
			Title:           "Karelian Signal",
			CurrencyCode:    "EUR",
			UnitPriceCents:  2999,
			DiscountPercent: 40,
			FinalPriceCents: 1799,
		},
		{
			GameID:          "game-frostline-express",
			Slug:            "frostline-express",
			Title:           "Frostline Express",
			CurrencyCode:    "EUR",
			UnitPriceCents:  1999,
			DiscountPercent: 25,
			FinalPriceCents: 1499,
		},
	}

	plan, err := BuildCheckoutPlan("ord-1", "acct-player-01", "idem-1", PaymentWallet, items, true, time.Now())
	if err != nil {
		t.Fatalf("BuildCheckoutPlan: %v", err)
	}

	var debitSum, creditSum int64
	for _, l := range plan.LedgerEntries {
		debitSum += l.DebitCents
		creditSum += l.CreditCents
	}
	if debitSum != plan.TotalCents || debitSum != creditSum {
		t.Fatalf("unbalanced ledger: total=%d debit=%d credit=%d", plan.TotalCents, debitSum, creditSum)
	}
}
