# Card: Expand-and-Contract PostgreSQL Migrations and `sql-expand-lint`

## Purpose and Pillar Alignment

Guarantees zero-downtime PostgreSQL schema evolution while v1 (Blue or Stable) and v2 (Green or Canary) service replicas execute concurrently against the same database cluster (Pillar 2: Zero-Downtime Schema Migrations; Pillar 1: Stateful Progressive Delivery).

## Owned Files and Interfaces

- Additive expand phase:
  - `migrations/expand/001_catalog_baseline.sql`
  - `migrations/expand/002_commerce_ledger_outbox.sql`
  - `migrations/expand/003_depot_manifests_keys.sql`
  - `migrations/expand/004_regional_price_tiers.sql`
- Post-cutover contract phase:
  - `migrations/contract/004_drop_legacy_price_cents.sql`
- CI static analyzer: `cmd/sql-expand-lint/{main.go,main_test.go}`
- Trade-off record: [../adr/0003-expand-contract-migrations-and-outbox-dlq.md](../adr/0003-expand-contract-migrations-and-outbox-dlq.md)

## Data and Invariants

- Five DDL operations are banned inside `migrations/expand/*.sql` and fail `cmd/sql-expand-lint`:
  1. `DROP TABLE` or `DROP COLUMN`
  2. `RENAME TABLE` or `RENAME COLUMN`
  3. `ALTER COLUMN ... TYPE` that narrows width or changes wire representation
  4. `ADD COLUMN ... NOT NULL` without an inline constant `DEFAULT`
  5. `CREATE INDEX` without `CONCURRENTLY` on existing populated tables (outside initial table creation)
- Go query scan safety: `cmd/sql-expand-lint` also scans `services/**/*.go` and fails if any SQL string uses `SELECT *` or `RETURNING *`, ensuring additive columns never break positional `pgx` row scans on v1 pods.
- Shipped case study (`004`): `001` introduces `games.base_price_cents`. `expand/004_regional_price_tiers.sql` adds table `regional_price_tiers (game_id, region_code, currency_code, amount_cents, updated_at)`. During `SCHEMA_PHASE=expand-004`, v2 dual-writes both `games.base_price_cents` and `regional_price_tiers` while v1 reads and writes `games.base_price_cents`. Once v1 scales to zero, `contract/004_drop_legacy_price_cents.sql` drops `games.base_price_cents` (`SCHEMA_PHASE=contract-004`).

## Failure Modes and Drain Behavior

- Failed pre-rollout migration `Job`: Flux `dependsOn` blocks the application `Rollout` update from starting if the `expand` migration `Job` exits non-zero, leaving live v1 pods untouched on the prior schema.
- Rollback during `expand-004`: because `expand/004` is purely additive and v2 dual-writes `games.base_price_cents`, rolling `catalog-pricing` or `web-bff` back from v2 to v1 requires zero database rollback or downtime; every price written during v2's tenure remains readable by v1.

## OTel Telemetry and Hop Headers

- Services report their configured `SCHEMA_PHASE` (`expand-004` or `contract-004`) in `X-Depot-Schema-Phase` and structured startup JSON logs.

## Verification Commands

```bash
go test -race ./cmd/sql-expand-lint/...
go test -race -run TestExpandContractV1V2Compat ./services/catalog-pricing/...
```
