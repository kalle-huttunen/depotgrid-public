package adapters

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"depotgrid/pkg/idempotency"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestExpandContractV1V2Compat(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping PostgreSQL expand-contract integration test in -short mode")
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
	schemaName := "test_compat_" + strings.ReplaceAll(uid[:8], "-", "")

	adminPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Skipf("postgres pool unavailable (%v)", err)
	}
	defer adminPool.Close()
	if err := adminPool.Ping(ctx); err != nil {
		t.Skipf("postgres unreachable for integration test (%v)", err)
	}

	if _, err := adminPool.Exec(ctx, fmt.Sprintf("CREATE SCHEMA %s", pgx.Identifier{schemaName}.Sanitize())); err != nil {
		t.Fatalf("create isolated schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", pgx.Identifier{schemaName}.Sanitize()))
	})

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schemaName
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("scoped pool: %v", err)
	}
	defer pool.Close()

	migrationsRoot := filepath.Join("..", "..", "..", "..", "migrations")
	for _, f := range []string{"001_catalog_baseline.sql", "004_regional_price_tiers.sql"} {
		sqlBytes, readErr := os.ReadFile(filepath.Join(migrationsRoot, "expand", f))
		if readErr != nil {
			t.Fatalf("read migration %s: %v", f, readErr)
		}
		if _, execErr := pool.Exec(ctx, string(sqlBytes)); execErr != nil {
			t.Fatalf("apply %s: %v", f, execErr)
		}
	}

	_, err = pool.Exec(ctx, `INSERT INTO studios (id, slug, display_name, country_code) VALUES ('st-1', 'northwind', 'Northwind Foundry', 'FI')`)
	if err != nil {
		t.Fatalf("insert studio: %v", err)
	}
	_, err = pool.Exec(ctx, `
INSERT INTO games (id, studio_id, slug, title, tagline, description, genres, cover_seed, base_price_cents, default_currency)
VALUES ('g-1', 'st-1', 'karelian-signal', 'Karelian Signal', 'Tag', 'Desc', ARRAY['Survival'], 'seed-1', 2999, 'EUR')`)
	if err != nil {
		t.Fatalf("insert game: %v", err)
	}

	// Phase 1: v1 (Blue) and v2 (Green / Canary in expand-004) run concurrently on the expanded database.
	v1Repo := NewPostgresRepo(pool, SchemaPhaseV1Legacy)
	v2ExpandRepo := NewPostgresRepo(pool, SchemaPhaseExpand004)
	now := time.Now().UTC()

	if err := v2ExpandRepo.UpsertRegionalPrice(ctx, "g-1", "US", "USD", 3199); err != nil {
		t.Fatalf("v2 upsert US price: %v", err)
	}
	if err := v2ExpandRepo.UpsertRegionalPrice(ctx, "g-1", "EU", "EUR", 2799); err != nil {
		t.Fatalf("v2 dual-write EU price: %v", err)
	}

	// v1 pod must read the dual-written 2799 EUR price without knowing regional_price_tiers exists.
	gV1, err := v1Repo.GetGameBySlug(ctx, "karelian-signal", "EU", now)
	if err != nil {
		t.Fatalf("v1 read during expand-004 failed: %v", err)
	}
	if gV1.Price.BasePriceCents != 2799 {
		t.Fatalf("expected v1 to observe dual-written 2799 cents, got %d", gV1.Price.BasePriceCents)
	}

	// v2 pod reads 3199 USD for US and 2799 EUR for EU concurrently.
	gUS, err := v2ExpandRepo.GetGameBySlug(ctx, "karelian-signal", "US", now)
	if err != nil {
		t.Fatalf("v2 US read failed: %v", err)
	}
	if gUS.Price.BasePriceCents != 3199 || gUS.Price.CurrencyCode != "USD" {
		t.Fatalf("expected 3199 USD from v2 expand read, got %+v", gUS.Price)
	}

	// Phase 2: Once v1 scales to zero, apply migrations/contract/004_drop_legacy_price_cents.sql.
	contractSQL, err := os.ReadFile(filepath.Join(migrationsRoot, "contract", "004_drop_legacy_price_cents.sql"))
	if err != nil {
		t.Fatalf("read contract migration: %v", err)
	}
	if _, err := pool.Exec(ctx, string(contractSQL)); err != nil {
		t.Fatalf("apply contract 004: %v", err)
	}

	v2ContractRepo := NewPostgresRepo(pool, SchemaPhaseContract004)
	gAfterContract, err := v2ContractRepo.GetGameBySlug(ctx, "karelian-signal", "US", now)
	if err != nil {
		t.Fatalf("contract-004 read after dropping base_price_cents failed: %v", err)
	}
	if gAfterContract.Price.BasePriceCents != 3199 || gAfterContract.Price.CurrencyCode != "USD" {
		t.Fatalf("unexpected post-contract price: %+v", gAfterContract.Price)
	}
}
