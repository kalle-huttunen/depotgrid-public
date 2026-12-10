-- 001_catalog_baseline.sql (expand phase: purely additive baseline tables)

CREATE TABLE IF NOT EXISTS studios (
    id TEXT PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL,
    country_code CHAR(2) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS games (
    id TEXT PRIMARY KEY,
    studio_id TEXT NOT NULL REFERENCES studios(id),
    slug TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL,
    tagline TEXT NOT NULL,
    description TEXT NOT NULL,
    genres TEXT[] NOT NULL DEFAULT '{}',
    cover_seed TEXT NOT NULL,
    base_price_cents BIGINT DEFAULT 0,
    default_currency CHAR(3) NOT NULL DEFAULT 'EUR',
    released_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS sale_windows (
    id TEXT PRIMARY KEY,
    game_id TEXT NOT NULL REFERENCES games(id),
    campaign_name TEXT NOT NULL,
    discount_percent INT NOT NULL CHECK (discount_percent >= 0 AND discount_percent <= 95),
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS game_enrichments (
    game_id TEXT PRIMARY KEY REFERENCES games(id),
    positive_ratings INT NOT NULL DEFAULT 0,
    total_ratings INT NOT NULL DEFAULT 0,
    headline TEXT NOT NULL DEFAULT '',
    recent_activity_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    recommended_slugs TEXT[] NOT NULL DEFAULT '{}',
    simulated_players INT NOT NULL DEFAULT 0,
    peak_24h_players INT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
