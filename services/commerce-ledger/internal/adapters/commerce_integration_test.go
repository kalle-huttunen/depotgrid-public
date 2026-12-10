package adapters

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"depotgrid/pkg/idempotency"
	"depotgrid/services/commerce-ledger/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestConcurrentIdempotentCheckoutAndBalancedLedgerTrigger(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping PostgreSQL commerce ledger integration test in -short mode")
	}

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		dsn = "postgres://depotgrid:local_compose_only@127.0.0.1:5436/depotgrid?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	uid, err := idempotency.NewUUID()
	if err != nil {
		t.Fatalf("uuid: %v", err)
	}
	schemaName := "test_ledger_" + strings.ReplaceAll(uid[:8], "-", "")

	adminPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Skipf("postgres pool unavailable (%v)", err)
	}
	defer adminPool.Close()
	if err := adminPool.Ping(ctx); err != nil {
		t.Skipf("postgres unreachable (%v)", err)
	}

	if _, err := adminPool.Exec(ctx, fmt.Sprintf("CREATE SCHEMA %s", pgx.Identifier{schemaName}.Sanitize())); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", pgx.Identifier{schemaName}.Sanitize()))
	})

	cfg, _ := pgxpool.ParseConfig(dsn)
	cfg.ConnConfig.RuntimeParams["search_path"] = schemaName
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("scoped pool: %v", err)
	}
	defer pool.Close()

	sqlBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "migrations", "expand", "002_commerce_ledger_outbox.sql"))
	if err != nil {
		t.Fatalf("read 002 migration: %v", err)
	}
	if _, err := pool.Exec(ctx, string(sqlBytes)); err != nil {
		t.Fatalf("apply 002 migration: %v", err)
	}

	if _, err := pool.Exec(ctx, `INSERT INTO accounts (id, handle, region_code, currency_code, wallet_balance_cents) VALUES ('acct-1', 'player-1', 'EU', 'EUR', 5000)`); err != nil {
		t.Fatalf("seed account: %v", err)
	}

	repo := NewPostgresLedgerRepo(pool)
	items := []domain.PricedItem{{
		GameID:          "game-karelian-signal",
		Slug:            "karelian-signal",
		Title:           "Karelian Signal",
		CurrencyCode:    "EUR",
		UnitPriceCents:  2999,
		DiscountPercent: 40,
		FinalPriceCents: 1799,
	}}
	reqHash := idempotency.HashRequest("acct-1", "EU", "wallet", "game-karelian-signal")

	// Fire 10 concurrent duplicate checkouts sharing idem-race-01.
	const workers = 10
	var wg sync.WaitGroup
	wg.Add(workers)
	errs := make(chan error, workers)
	orderIDs := make(chan string, workers)

	for i := 0; i < workers; i++ {
		idx := i
		go func() {
			defer wg.Done()
			plan, pErr := domain.BuildCheckoutPlan(
				fmt.Sprintf("ord-race-%d", idx),
				"acct-1",
				"idem-race-01",
				domain.PaymentWallet,
				items,
				false,
				time.Now().UTC(),
			)
			if pErr != nil {
				errs <- pErr
				return
			}
			rec, cErr := repo.ExecuteAtomicCheckout(ctx, reqHash, plan, nil)
			if cErr != nil {
				errs <- cErr
				return
			}
			orderIDs <- rec.OrderID
		}()
	}
	wg.Wait()
	close(errs)
	close(orderIDs)

	for e := range errs {
		t.Fatalf("concurrent checkout error: %v", e)
	}

	var firstOrderID string
	for oid := range orderIDs {
		if firstOrderID == "" {
			firstOrderID = oid
		} else if oid != firstOrderID {
			t.Fatalf("expected all idempotent callers to receive order %s, got %s", firstOrderID, oid)
		}
	}

	wallet, err := repo.GetWallet(ctx, "acct-1")
	if err != nil {
		t.Fatalf("GetWallet: %v", err)
	}
	if wallet.BalanceCents != 5000-1799 {
		t.Fatalf("expected wallet debited once to %d, got %d", 5000-1799, wallet.BalanceCents)
	}

	var outboxCount int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM outbox_events`).Scan(&outboxCount); err != nil || outboxCount != 1 {
		t.Fatalf("expected exactly 1 outbox event, got %d (err=%v)", outboxCount, err)
	}

	// Verify external PSP failure aborts the IN_PROGRESS reservation so a retry succeeds cleanly without double capture.
	cardHash := idempotency.HashRequest("acct-1", "EU", "simulated_card", "false", "game-karelian-signal")
	cardPlan, err := domain.BuildCheckoutPlan("ord-card-1", "acct-1", "idem-card-01", domain.PaymentSimulatedCard, items, false, time.Now().UTC())
	if err != nil {
		t.Fatalf("card plan: %v", err)
	}
	if _, err := repo.ExecuteAtomicCheckout(ctx, cardHash, cardPlan, func(context.Context) (string, error) {
		return "", fmt.Errorf("simulated PSP timeout")
	}); err == nil {
		t.Fatalf("expected PSP failure to return error")
	}
	pspCalls := 0
	cardRec, err := repo.ExecuteAtomicCheckout(ctx, cardHash, cardPlan, func(context.Context) (string, error) {
		pspCalls++
		return "psp-sim-01", nil
	})
	if err != nil || cardRec.IdempotentReplay || pspCalls != 1 {
		t.Fatalf("expected clean retry after PSP abort, got rec=%+v calls=%d err=%v", cardRec, pspCalls, err)
	}
	replayRec, err := repo.ExecuteAtomicCheckout(ctx, cardHash, cardPlan, func(context.Context) (string, error) {
		pspCalls++
		return "psp-sim-02", nil
	})
	if err != nil || !replayRec.IdempotentReplay || pspCalls != 1 {
		t.Fatalf("expected idempotent replay without second PSP call, got replay=%+v calls=%d err=%v", replayRec, pspCalls, err)
	}

	// Prove the deferred PostgreSQL constraint trigger aborts an unbalanced ledger write.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin unbalanced tx: %v", err)
	}
	_, _ = tx.Exec(ctx, `INSERT INTO ledger_entries (transaction_id, ledger_account, currency_code, debit_cents, credit_cents) VALUES ('tx-bad', 'buyer_wallet', 'EUR', 1000, 0)`)
	_, _ = tx.Exec(ctx, `INSERT INTO ledger_entries (transaction_id, ledger_account, currency_code, debit_cents, credit_cents) VALUES ('tx-bad', 'studio_payable', 'EUR', 0, 900)`)
	if commitErr := tx.Commit(ctx); commitErr == nil {
		t.Fatalf("expected PostgreSQL constraint trigger to abort unbalanced ledger commit")
	}
}
