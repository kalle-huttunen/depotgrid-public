# Card: Web BFF, `singleflight` Stampede Cache, OpenFeature, and SSE Hub

## Purpose and Pillar Alignment

Serves as the browser backend-for-frontend: coalesces flash-sale read stampedes via Redis and `singleflight`, evaluates OpenFeature dark-launch cohorts and automatic enrichment load-shedding circuit breakers, aggregates `X-Depot-*` hop metadata across downstream RPCs, and streams live rollout state over SSE (Pillar 1: Blue/Green Preview & OpenFeature; Pillar 5: Unified OTel & Hop Telemetry).

## Owned Files and Interfaces

- REST & SSE endpoints (`services/web-bff/internal/api/`):
  - `GET /api/v1/games`, `GET /api/v1/games/{slug}` (catalog + conditional enrichments)
  - `POST /api/v1/checkout`, `GET /api/v1/wallet`, `POST /api/v1/wallet/credit`
  - `GET /api/v1/library` (entitlements + latest build manifest summary + `depotctl sync` snippet)
  - `GET /api/v1/telemetry/stream` (SSE cluster rollout, track, schema phase, and breaker feed)
  - `GET /health/startup`, `GET /health/live`, `GET /health/ready`
- Shared packages: `pkg/featureflags/`, `pkg/health/`, `pkg/telemetry/`
- Blue/Green manifest: `gitops/apps/base/web-bff-rollout.yaml` (`web-bff-live` `:8580`, `web-bff-preview` `:8581`)

## Data and Invariants

- Stateless pod tier backed by Redis 7: soft TTL (`CACHE_SOFT_TTL_MS=5000`) serves fresh cached game views; stale entries up to `CACHE_HARD_TTL_MS=60000` serve immediately while one background `singleflight` group refreshes `catalog-pricing`. Five hundred concurrent requests on a cold key execute exactly one upstream `GetGame` RPC (`X-Depot-Cache: COALESCED`).
- Independent enrichment shedding: `GetGame` fetches the four secondary widgets (`recommendations`, `reviews`, `activity_feed`, `player_counts`) in bounded parallel sub-contexts (`150 ms` deadline). When a widget's sliding-window p95 exceeds `120 ms`, error ratio exceeds `2%`, or its OpenFeature flag `shed.<widget>` is `true`, `web-bff` skips the RPC immediately, sets `bff_circuit_breaker_state{widget}=1`, lists the widget in `X-Depot-Shed-Flags`, and returns a clean degraded slot indicator in JSON.
- Header-targeted dark launches: requests carrying `X-Depot-Preview-Group: insiders` evaluate `dark_launch.bundle_pricing == true` via OpenFeature without changing pod state.

## Failure Modes and Drain Behavior

- Redis unavailable: `web-bff` logs a `WARN` with `trace_id`, sets `X-Depot-Cache: BYPASS`, falls back to in-memory `singleflight` coalescing so `catalog-pricing` remains protected from unbound fan-out, and keeps checkout/library functional.
- Blue/Green cutover (`make drill-bluegreen`): Green boots on `:8581` (`web-bff-preview`), passes the pre-promotion smoke `Job`, takes `:8580` atomically, and leaves Blue warm for `300 s` before clean `SIGTERM` drain.

## OTel Telemetry and Hop Headers

- Attaches `X-Depot-Track`, `X-Depot-Revision`, `X-Depot-Pod`, `X-Depot-Schema-Phase`, `X-Depot-Shed-Flags`, `X-Depot-Cache`, and `X-Depot-Trace-Id` to every response, plus a structured `hops[]` metadata array in JSON envelopes for the UI Hop Inspector drawer.
- Emits `bff_singleflight_coalesced_requests_total` and `bff_circuit_breaker_state{widget}`.

## Verification Commands

```bash
go test -race ./services/web-bff/... ./pkg/featureflags/... ./pkg/health/... ./pkg/telemetry/...
make drill-bluegreen
```
