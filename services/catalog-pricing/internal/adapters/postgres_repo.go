package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"depotgrid/services/catalog-pricing/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	SchemaPhaseV1Legacy    = "v1-legacy"
	SchemaPhaseExpand004   = "expand-004"
	SchemaPhaseContract004 = "contract-004"
)

// PostgresRepo implements app.Repository with explicit SQL columns and expand-contract phase awareness.
type PostgresRepo struct {
	pool        *pgxpool.Pool
	schemaPhase string
}

// NewPostgresRepo builds a repository operating in v1-legacy, expand-004, or contract-004 schema mode.
func NewPostgresRepo(pool *pgxpool.Pool, schemaPhase string) *PostgresRepo {
	if schemaPhase == "" {
		schemaPhase = SchemaPhaseExpand004
	}
	return &PostgresRepo{pool: pool, schemaPhase: schemaPhase}
}

// UpsertRegionalPrice demonstrates expand-phase dual writing versus v1-legacy and contract-004 writes.
func (r *PostgresRepo) UpsertRegionalPrice(ctx context.Context, gameID, regionCode, currencyCode string, amountCents int64) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	switch r.schemaPhase {
	case SchemaPhaseV1Legacy:
		const q = `UPDATE games SET base_price_cents = $2, default_currency = $3 WHERE id = $1`
		if _, err := tx.Exec(ctx, q, gameID, amountCents, currencyCode); err != nil {
			return fmt.Errorf("v1 update base_price_cents: %w", err)
		}
	case SchemaPhaseContract004:
		const q = `
INSERT INTO regional_price_tiers (game_id, region_code, currency_code, amount_cents, updated_at)
VALUES ($1, $2, $3, $4, NOW())
ON CONFLICT (game_id, region_code)
DO UPDATE SET currency_code = EXCLUDED.currency_code, amount_cents = EXCLUDED.amount_cents, updated_at = NOW()`
		if _, err := tx.Exec(ctx, q, gameID, domain.NormalizeRegion(regionCode), currencyCode, amountCents); err != nil {
			return fmt.Errorf("contract upsert regional_price_tiers: %w", err)
		}
	default:
		// expand-004 dual-write: updates regional_price_tiers AND keeps legacy EU base_price_cents synchronized for v1 pods.
		const tierSQL = `
INSERT INTO regional_price_tiers (game_id, region_code, currency_code, amount_cents, updated_at)
VALUES ($1, $2, $3, $4, NOW())
ON CONFLICT (game_id, region_code)
DO UPDATE SET currency_code = EXCLUDED.currency_code, amount_cents = EXCLUDED.amount_cents, updated_at = NOW()`
		normRegion := domain.NormalizeRegion(regionCode)
		if _, err := tx.Exec(ctx, tierSQL, gameID, normRegion, currencyCode, amountCents); err != nil {
			return fmt.Errorf("expand upsert regional_price_tiers: %w", err)
		}
		if normRegion == "EU" {
			const legacySQL = `UPDATE games SET base_price_cents = $2, default_currency = $3 WHERE id = $1`
			if _, err := tx.Exec(ctx, legacySQL, gameID, amountCents, currencyCode); err != nil {
				return fmt.Errorf("expand dual-write base_price_cents: %w", err)
			}
		}
	}
	return tx.Commit(ctx)
}

func (r *PostgresRepo) ListGames(ctx context.Context, regionCode string, now time.Time) ([]domain.Game, error) {
	games, err := r.queryGames(ctx, "", "", regionCode, now)
	if err != nil {
		return nil, err
	}
	return games, nil
}

func (r *PostgresRepo) GetGameBySlug(ctx context.Context, slug, regionCode string, now time.Time) (domain.Game, error) {
	games, err := r.queryGames(ctx, "g.slug = $1", slug, regionCode, now)
	if err != nil {
		return domain.Game{}, err
	}
	if len(games) == 0 {
		return domain.Game{}, domain.ErrGameNotFound
	}
	return games[0], nil
}

func (r *PostgresRepo) GetGameByID(ctx context.Context, gameID, regionCode string, now time.Time) (domain.Game, error) {
	games, err := r.queryGames(ctx, "g.id = $1", gameID, regionCode, now)
	if err != nil {
		return domain.Game{}, err
	}
	if len(games) == 0 {
		return domain.Game{}, domain.ErrGameNotFound
	}
	return games[0], nil
}

func (r *PostgresRepo) queryGames(ctx context.Context, whereClause, arg1, regionCode string, now time.Time) ([]domain.Game, error) {
	normRegion := domain.NormalizeRegion(regionCode)
	sqlText, args := r.buildGameSelectSQL(whereClause, arg1, normRegion)

	rows, err := r.pool.Query(ctx, sqlText, args...)
	if err != nil {
		return nil, fmt.Errorf("query games (%s): %w", r.schemaPhase, err)
	}
	defer rows.Close()

	var games []domain.Game
	var gameIDs []string
	for rows.Next() {
		var g domain.Game
		var currency string
		var baseCents int64
		if scanErr := rows.Scan(
			&g.ID,
			&g.Slug,
			&g.Title,
			&g.Tagline,
			&g.Description,
			&g.Genres,
			&g.CoverSeed,
			&g.ReleasedAt,
			&g.Studio.ID,
			&g.Studio.Slug,
			&g.Studio.DisplayName,
			&g.Studio.CountryCode,
			&currency,
			&baseCents,
		); scanErr != nil {
			return nil, fmt.Errorf("scan game row: %w", scanErr)
		}
		g.Price = domain.RegionalPrice{
			RegionCode:     normRegion,
			CurrencyCode:   currency,
			BasePriceCents: baseCents,
		}
		games = append(games, g)
		gameIDs = append(gameIDs, g.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(games) == 0 {
		return nil, nil
	}

	salesByGame, err := r.loadSalesForGames(ctx, gameIDs)
	if err != nil {
		return nil, err
	}
	for i := range games {
		p := games[i].Price
		games[i].Price = domain.ComputeRegionalPrice(p.RegionCode, p.CurrencyCode, p.BasePriceCents, salesByGame[games[i].ID], now)
	}
	return games, nil
}

func (r *PostgresRepo) buildGameSelectSQL(whereClause, arg1, regionCode string) (string, []any) {
	switch r.schemaPhase {
	case SchemaPhaseV1Legacy:
		q := `
SELECT g.id, g.slug, g.title, g.tagline, g.description, g.genres, g.cover_seed, g.released_at,
       s.id, s.slug, s.display_name, s.country_code,
       g.default_currency, COALESCE(g.base_price_cents, 0)
  FROM games g
  JOIN studios s ON s.id = g.studio_id`
		if whereClause != "" {
			return q + " WHERE " + whereClause + " ORDER BY g.title ASC", []any{arg1}
		}
		return q + " ORDER BY g.title ASC", nil

	case SchemaPhaseContract004:
		paramIdx := "$1"
		args := []any{regionCode}
		whereSQL := ""
		if whereClause != "" {
			whereSQL = " WHERE " + whereClause
			paramIdx = "$2"
			args = []any{arg1, regionCode}
		}
		q := fmt.Sprintf(`
SELECT g.id, g.slug, g.title, g.tagline, g.description, g.genres, g.cover_seed, g.released_at,
       s.id, s.slug, s.display_name, s.country_code,
       COALESCE(rt.currency_code, eu.currency_code, g.default_currency),
       COALESCE(rt.amount_cents, eu.amount_cents, 0)
  FROM games g
  JOIN studios s ON s.id = g.studio_id
  LEFT JOIN regional_price_tiers rt ON rt.game_id = g.id AND rt.region_code = %s
  LEFT JOIN regional_price_tiers eu ON eu.game_id = g.id AND eu.region_code = 'EU'%s
 ORDER BY g.title ASC`, paramIdx, whereSQL)
		return q, args

	default:
		// expand-004 dual-read: prefers regional_price_tiers for requested region, falls back to EU tier or legacy base_price_cents.
		paramIdx := "$1"
		args := []any{regionCode}
		whereSQL := ""
		if whereClause != "" {
			whereSQL = " WHERE " + whereClause
			paramIdx = "$2"
			args = []any{arg1, regionCode}
		}
		q := fmt.Sprintf(`
SELECT g.id, g.slug, g.title, g.tagline, g.description, g.genres, g.cover_seed, g.released_at,
       s.id, s.slug, s.display_name, s.country_code,
       COALESCE(rt.currency_code, eu.currency_code, g.default_currency),
       COALESCE(rt.amount_cents, eu.amount_cents, g.base_price_cents, 0)
  FROM games g
  JOIN studios s ON s.id = g.studio_id
  LEFT JOIN regional_price_tiers rt ON rt.game_id = g.id AND rt.region_code = %s
  LEFT JOIN regional_price_tiers eu ON eu.game_id = g.id AND eu.region_code = 'EU'%s
 ORDER BY g.title ASC`, paramIdx, whereSQL)
		return q, args
	}
}

func (r *PostgresRepo) loadSalesForGames(ctx context.Context, gameIDs []string) (map[string][]domain.SaleWindow, error) {
	const q = `
SELECT id, game_id, campaign_name, discount_percent, starts_at, ends_at
  FROM sale_windows
 WHERE game_id = ANY($1)`
	rows, err := r.pool.Query(ctx, q, gameIDs)
	if err != nil {
		return nil, fmt.Errorf("query sale_windows: %w", err)
	}
	defer rows.Close()

	out := make(map[string][]domain.SaleWindow, len(gameIDs))
	for rows.Next() {
		var sw domain.SaleWindow
		if scanErr := rows.Scan(&sw.ID, &sw.GameID, &sw.CampaignName, &sw.DiscountPercent, &sw.StartsAt, &sw.EndsAt); scanErr != nil {
			return nil, scanErr
		}
		out[sw.GameID] = append(out[sw.GameID], sw)
	}
	return out, rows.Err()
}

func (r *PostgresRepo) GetRecommendations(ctx context.Context, slug, regionCode string, now time.Time) ([]domain.Recommendation, error) {
	const q = `
SELECT ge.recommended_slugs
  FROM game_enrichments ge
  JOIN games g ON g.id = ge.game_id
 WHERE g.slug = $1`
	var slugs []string
	if err := r.pool.QueryRow(ctx, q, slug).Scan(&slugs); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrGameNotFound
		}
		return nil, err
	}
	all, err := r.ListGames(ctx, regionCode, now)
	if err != nil {
		return nil, err
	}
	bySlug := make(map[string]domain.Game, len(all))
	for _, g := range all {
		bySlug[g.Slug] = g
	}
	var recs []domain.Recommendation
	for _, recSlug := range slugs {
		if g, ok := bySlug[recSlug]; ok {
			recs = append(recs, domain.Recommendation{
				Slug:            g.Slug,
				Title:           g.Title,
				Tagline:         g.Tagline,
				CoverSeed:       g.CoverSeed,
				FinalPriceCents: g.Price.FinalPriceCents,
				CurrencyCode:    g.Price.CurrencyCode,
			})
		}
	}
	return recs, nil
}

func (r *PostgresRepo) GetReviewsSummary(ctx context.Context, slug string) (domain.ReviewsSummary, error) {
	const q = `
SELECT ge.positive_ratings, ge.total_ratings, ge.headline
  FROM game_enrichments ge
  JOIN games g ON g.id = ge.game_id
 WHERE g.slug = $1`
	var pos, total int32
	var headline string
	if err := r.pool.QueryRow(ctx, q, slug).Scan(&pos, &total, &headline); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ReviewsSummary{}, domain.ErrGameNotFound
		}
		return domain.ReviewsSummary{}, err
	}
	return domain.ComputeReviewsSummary(pos, total, headline), nil
}

func (r *PostgresRepo) GetActivityFeed(ctx context.Context, slug string) ([]domain.ActivityItem, error) {
	const q = `
SELECT ge.recent_activity_json
  FROM game_enrichments ge
  JOIN games g ON g.id = ge.game_id
 WHERE g.slug = $1`
	var raw []byte
	if err := r.pool.QueryRow(ctx, q, slug).Scan(&raw); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrGameNotFound
		}
		return nil, err
	}
	var items []domain.ActivityItem
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("decode activity json: %w", err)
	}
	return items, nil
}

func (r *PostgresRepo) GetPlayerCounts(ctx context.Context, slug string) (domain.PlayerCounts, error) {
	const q = `
SELECT ge.simulated_players, ge.peak_24h_players
  FROM game_enrichments ge
  JOIN games g ON g.id = ge.game_id
 WHERE g.slug = $1`
	var pc domain.PlayerCounts
	if err := r.pool.QueryRow(ctx, q, slug).Scan(&pc.CurrentPlayers, &pc.Peak24hPlayers); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PlayerCounts{}, domain.ErrGameNotFound
		}
		return domain.PlayerCounts{}, err
	}
	return pc, nil
}
