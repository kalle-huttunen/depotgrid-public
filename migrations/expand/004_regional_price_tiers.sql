-- 004_regional_price_tiers.sql (expand phase: additive multi-region price matrix alongside games.base_price_cents)

CREATE TABLE IF NOT EXISTS regional_price_tiers (
    game_id TEXT NOT NULL REFERENCES games(id),
    region_code TEXT NOT NULL,
    currency_code CHAR(3) NOT NULL,
    amount_cents BIGINT NOT NULL CHECK (amount_cents >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (game_id, region_code)
);

INSERT INTO regional_price_tiers (game_id, region_code, currency_code, amount_cents)
SELECT id, 'EU', default_currency, COALESCE(base_price_cents, 0)
  FROM games
ON CONFLICT (game_id, region_code) DO NOTHING;
