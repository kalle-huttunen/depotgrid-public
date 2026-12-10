-- 004_drop_legacy_price_cents.sql (contract phase: applied only in a follow-up PR after v1 pod count reaches zero)

ALTER TABLE games DROP COLUMN IF EXISTS base_price_cents;
