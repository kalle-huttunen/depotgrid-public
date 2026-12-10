# Card: Catalog, Regional Pricing, and Enrichment Shedding Hooks

## Purpose and Pillar Alignment

Owns read-heavy game discovery, full-text search, regional price tiers, scheduled flash-sale discount windows, and secondary enrichment RPCs (Pillar 2: Cloud-Native App & Data; Pillar 3: KEDA RPS Elasticity). Isolates enrichment query costs behind independent RPC procedures so `web-bff` can shed non-essential widgets during seasonal stampedes without touching core game or price lookups.

## Owned Files and Interfaces

- Protobuf contract: `proto/depotgrid/v1/catalog.proto` (`depotgrid.v1.CatalogService`)
  - Core path RPCs: `ListGames`, `GetGame`, `GetRegionalPrice`
  - Sheddable enrichment RPCs: `GetRecommendations`, `GetReviewsSummary`, `GetActivityFeed`, `GetPlayerCounts`
- Service implementation: `services/catalog-pricing/cmd/server/main.go` and `services/catalog-pricing/internal/{api,app,domain,adapters}/`
- Seed tool: `cmd/seed/main.go` (seeds four fictional studios, eight fictional indie games, active flash-sale campaigns, regional price tiers, and enrichment rows)

## Data and Invariants

- Tables (`migrations/expand/001_catalog_baseline.sql` and `004_regional_price_tiers.sql`): `studios`, `games`, `sale_windows`, `game_enrichments`, `regional_price_tiers`.
- Explicit SQL column lists only (`SELECT *` is prohibited by `cmd/sql-expand-lint` so `expand` migrations never break running v1 pods).
- Price calculation in `internal/domain`: resolves regional base price in `BIGINT` `_cents` (dual-reading `regional_price_tiers` with fallback to `games.base_price_cents` during `expand-004`), applies the highest active `sale_windows.discount_percent` where `starts_at <= now() < ends_at`, and rounds deterministically using integer arithmetic.

## Failure Modes and Drain Behavior

- Enrichment latency spike (simulated via OpenFeature `fault.enrichment_latency_ms` during `make drill-flash-sale`): affects only `GetActivityFeed` and `GetPlayerCounts`; `web-bff` trips `shed.activity_feed` and `shed.player_counts` once p95 exceeds `120 ms`, dropping enrichment load while `GetGame` and `GetRegionalPrice` continue serving under `20 ms`.
- Probes: `/health/live` verifies HTTP loop liveness without database queries; `/health/ready` flips to `503` on `SIGTERM` for `DRAIN_PRE_WAIT_MS` (`2000 ms`) before draining active RPCs.
- Scaling: KEDA `ScaledObject` scales `catalog-pricing` replicas horizontally on Prometheus RPC request rate alongside a minimum-quorum `PodDisruptionBudget`.

## OTel Telemetry and Hop Headers

- Emits `depotgrid_rpc_requests_total{service="catalog-pricing",procedure,code,track}` and `depotgrid_rpc_duration_seconds`.
- Echoes `X-Depot-Track`, `X-Depot-Revision`, `X-Depot-Pod`, and `X-Depot-Schema-Phase` metadata back to `web-bff` and `commerce-ledger` for Hop Inspector aggregation.

## Verification Commands

```bash
go test -race ./services/catalog-pricing/... ./cmd/seed/...
make drill-flash-sale
```
