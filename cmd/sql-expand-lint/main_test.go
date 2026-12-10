package main

import (
	"path/filepath"
	"testing"
)

func TestLintExpandSQLRejectsDestructiveOperations(t *testing.T) {
	cases := []struct {
		name string
		sql  string
	}{
		{
			name: "drop column",
			sql:  "ALTER TABLE games DROP COLUMN base_price_cents;",
		},
		{
			name: "rename column",
			sql:  "ALTER TABLE games RENAME COLUMN base_price_cents TO legacy_price_cents;",
		},
		{
			name: "alter column type",
			sql:  "ALTER TABLE games ALTER COLUMN base_price_cents TYPE INT;",
		},
		{
			name: "add not null without default",
			sql:  "ALTER TABLE games ADD COLUMN tier_code TEXT NOT NULL;",
		},
		{
			name: "non-concurrent index",
			sql:  "CREATE INDEX idx_games_studio ON games(studio_id);",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := LintExpandSQL("099_bad.sql", tc.sql)
			if len(got) == 0 {
				t.Fatalf("expected violation for %q, got none", tc.sql)
			}
		})
	}
}

func TestLintExpandSQLAllowsAdditiveOperations(t *testing.T) {
	validSQL := `
-- Additive table, nullable column, defaulted not-null column, and concurrent index
CREATE TABLE IF NOT EXISTS regional_price_tiers (
    game_id TEXT NOT NULL,
    region_code TEXT NOT NULL,
    amount_cents BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (game_id, region_code)
);
ALTER TABLE games ADD COLUMN IF NOT EXISTS badge_label TEXT;
ALTER TABLE games ADD COLUMN IF NOT EXISTS schema_version INT NOT NULL DEFAULT 2;
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_orders_account ON orders(account_id);
`
	if got := LintExpandSQL("004_good.sql", validSQL); len(got) != 0 {
		t.Fatalf("expected zero violations, got %v", got)
	}
}

func TestLintGoSQLQueriesForbidsSelectStar(t *testing.T) {
	badGo := `package adapters
const q1 = "SELECT * FROM games WHERE slug = $1"
const q2 = "INSERT INTO orders (id) VALUES ($1) RETURNING *"
`
	got := LintGoSQLQueries("repo.go", badGo)
	if len(got) != 2 {
		t.Fatalf("expected 2 violations, got %d: %v", len(got), got)
	}

	goodGo := `package adapters
const q = "SELECT id, slug, title, base_price_cents FROM games WHERE slug = $1"
`
	if got := LintGoSQLQueries("repo.go", goodGo); len(got) != 0 {
		t.Fatalf("expected 0 violations, got %v", got)
	}
}

func TestActualRepositoryExpandMigrationsPass(t *testing.T) {
	expandDir := filepath.Join("..", "..", "migrations", "expand")
	violations, err := lintDirectories(expandDir, "")
	if err != nil {
		t.Fatalf("lintDirectories failed: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("repository expand migrations failed lint: %v", violations)
	}
}
