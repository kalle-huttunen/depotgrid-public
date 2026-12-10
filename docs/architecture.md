# Architecture

DepotGrid is a cloud-native digital game storefront, content-addressed binary distribution depot (`depotctl`), double-entry commerce ledger, and pull-based Kubernetes delivery platform. It models the operational mechanics required by a large game store: flash-sale read/write traffic asymmetry, off-cluster multi-gigabyte binary patching, strict monetary invariants, supply-chain admission enforcement, and zero-downtime stateful rollouts.

## System Overview and Five Cloud-Native Pillars

Infrastructure, progressive delivery, distributed data consistency, runtime security, and SLO observability operate as one closed feedback loop across five pillars:

| # | Pillar | Core Components | Primary Directories |
|---|---|---|---|
| 1 | Progressive Delivery and GitOps | Flux pull reconciliation (`@sha256` digests), Argo Rollouts (Blue/Green preview and Gateway API Canary), OpenFeature Go SDK | `gitops/`, `scripts/bump-gitops-digest.sh`, `pkg/featureflags/` |
| 2 | Cloud-Native App and Data | Twelve-Factor `SIGTERM` drain, separated `/health/{startup,live,ready}` probes, double-entry ledger, NATS outbox + DLQ, expand-contract SQL, FastCDC depot | `services/`, `cmd/depotctl/`, `pkg/{health,idempotency,outbox,chunker}/`, `migrations/` |
| 3 | Infra, Networking and Elasticity | Reproducible `k3d` bootstrap, OpenTofu cloud reference, Envoy Gateway API L7 traffic splitting and rate limits, KEDA NATS-lag and RPS scaling, PDBs | `infra/`, `gitops/platform/`, `gitops/apps/base/` |
| 4 | Security and Supply Chain | Distroless `UID 65532` read-only rootfs containers, Syft CycloneDX SBOM + Trivy + Sigstore Cosign + SLSA provenance, Kyverno `Enforce` policies, default-deny `NetworkPolicy` | `Dockerfile`, `scripts/local-cosign-sign.sh`, `gitops/platform/kyverno-policies.yaml`, `.github/workflows/` |
| 5 | Observability, SRE and Resilience | Unified OpenTelemetry Go SDK (`trace_id` JSON logs, metrics, Tempo traces) -> OTel Collector -> Prometheus, Tempo, and Grafana; multi-window SLO burn-rate gates; UI Ops Bar; `k6` + pod-kill drills | `pkg/telemetry/`, `docs/slo-and-observability.md`, `web/src/components/telemetry/`, `scenarios/` |

Trade-offs and deliberate local omissions (such as omitting a DinD service mesh or a fake-backed External Secrets Operator) are documented in [docs/adr/](adr/).

## Control Plane versus Binary Data Plane

Application pods handle metadata, pricing, checkout transactions, and short-lived authorization tokens. Multi-megabyte binary game chunks move directly between `depotctl` and S3-compatible object storage (Silo/MinIO locally, CDN-fronted object storage in cloud deployments). See also the full visual blueprint in [diagrams/architecture-and-workflows.svg](diagrams/architecture-and-workflows.svg).

```mermaid
flowchart LR
  subgraph Clients["Clients"]
    Browser["Browser Storefront (React 19 SPA + Telemetry Bar)"]
    CLI["depotctl CLI (FastCDC + Zstd + Ed25519)"]
  end

  subgraph Edge["Gateway API and BFF Tier"]
    GW["Envoy Gateway (:8580 Live / :8581 Preview)"]
    BFF["web-bff (Blue/Green Rollout + 4 Sliding Breakers)"]
    Redis["Redis 7 (singleflight Cache + OpenFeature Flags)"]
  end

  subgraph Services["Core Go Services (Distroless UID 65532 + Default-Deny NetPol)"]
    Cat["catalog-pricing (KEDA RPS Scaled)"]
    Com["commerce-ledger (Gateway API Canary)"]
    Dep["depot-service (Canary + KEDA NATS-Lag Scaled)"]
  end

  subgraph State["State, Messaging, Binary Depot and Observability"]
    PG["PostgreSQL 16 (Expand-Contract SQL + Double-Entry Trigger)"]
    NATS["NATS JetStream (COMMERCE_ORDERS + COMMERCE_DLQ)"]
    S3["S3 / CDN Object Depot (chunks/aa/sha256.zst)"]
    OTel["OTel Collector -> Tempo + Prometheus :8590 + Grafana :8591"]
  end

  Browser -->|"HTTP + SSE"| GW
  CLI -->|"Connect-RPC"| GW
  GW -->|"Live / Preview"| BFF
  BFF -->|"Coalesce + Flags"| Redis
  BFF -->|"Connect-RPC"| Cat
  BFF -->|"East-West via Gateway"| GW
  GW -->|"Weighted HTTPRoute (95/5)"| Com
  GW -->|"Weighted HTTPRoute"| Dep
  Com -->|"ResolveCartPrices"| Cat
  Cat --> PG
  Com -->|"Atomic Order + Ledger + Outbox"| PG
  Dep -->|"Entitlements + Keyring + Manifests"| PG
  Com -->|"Outbox Poller (Nats-Msg-Id)"| NATS
  NATS -->|"Durable Consumer / DLQ Isolation"| Dep
  CLI -.->|"Direct Pre-Signed HTTPS PUT / GET (0 bytes via Go pods)"| S3
  BFF -.-> OTel
  Cat -.-> OTel
  Com -.-> OTel
  Dep -.-> OTel
```

## Service Boundaries and Four-Layer Internal Code Layout

Four deployable Go 1.23 services and one CLI share strict boundaries:

- `services/web-bff`: serves the React 19 single-page storefront, coalesces concurrent catalog reads via Redis `singleflight`, evaluates OpenFeature dark-launch (`X-Depot-Preview-Group`) and load-shedding flags (`shed.*`), aggregates `X-Depot-*` hop headers, and broadcasts live rollout/breaker state over `GET /api/v1/telemetry/stream`.
- `services/catalog-pricing`: owns studios, games, full-text search, regional price tiers, scheduled flash-sale discount windows, and secondary enrichment RPCs (`GetRecommendations`, `GetReviewsSummary`, `GetActivityFeed`, `GetPlayerCounts`).
- `services/commerce-ledger`: validates carts, enforces `Idempotency-Key` locks, invokes the deterministic PSP simulator, writes balanced `BIGINT` `_cents` double-entry ledger rows, and commits `outbox_events` atomically for NATS JetStream publication.
- `services/depot-service`: consumes `commerce.order.completed.v1` idempotently to grant player entitlements (isolating poison pills into `commerce.order.dlq.v1`), manages active and grace-window Ed25519 manifest signing keys, deduplicates chunk lists, and mints pre-signed MinIO `PUT` and `GET` URLs.
- `cmd/depotctl`: publisher and player CLI supporting `keygen`, `push` (FastCDC slicing, Zstd compression, chunk dedup upload, Ed25519 manifest signing), `sync` (local chunk reuse and delta download), and `dlq-replay`.

Every Go service under `services/*` enforces four inward-pointing internal packages:

```text
internal/api       Connect-RPC & HTTP handlers, input validation, OTel spans, X-Depot-* headers
     |
     v
internal/app       Use-case orchestration, transaction boundaries, OpenFeature, outbox writes
     |
     v
internal/domain    Pure business rules, pricing math, ledger invariants (zero infra imports)
     ^
     |
internal/adapters  pgx/v5 repositories (explicit columns, zero SELECT *), Redis, NATS, MinIO
```

## PostgreSQL Schema Ownership and Data Invariants

All monetary columns store integer minor units (`BIGINT` `_cents`) paired with `CHAR(3)` ISO currency codes, and all timestamps use `TIMESTAMPTZ` in UTC. Schema evolution follows expand-and-contract (`migrations/expand/` versus `migrations/contract/`), enforced in CI by `cmd/sql-expand-lint`.

| Logical Domain | Tables | Key Invariants |
|---|---|---|
| Catalog (`001`, `004`) | `studios`, `games`, `sale_windows`, `game_enrichments`, `regional_price_tiers` | `expand/004_regional_price_tiers.sql` coexists with `games.base_price_cents` during dual-read/dual-write rollout until `contract/004_drop_legacy_price_cents.sql` runs post-cutover |
| Commerce (`002`) | `accounts`, `orders`, `order_items`, `ledger_entries`, `idempotency_keys`, `outbox_events` | Deferred constraint trigger `trg_ledger_transaction_balanced` aborts any commit where `SUM(debit_cents) != SUM(credit_cents)` or `<= 0` per `transaction_id`; `orders` and `outbox_events` commit in one transaction |
| Depot (`003`) | `entitlements`, `signing_keys`, `depot_chunks`, `depot_builds` | `entitlements` primary key `(account_id, game_id)` makes duplicate NATS deliveries idempotent; `depot_builds` manifests require a valid Ed25519 signature from a key in `active` or `grace` status |

## Local `k3d` Memory Budget (14 GiB Host Target)

`gitops/clusters/k3d-local/resource-caps.yaml` bounds container memory so `make up` runs comfortably inside ~2.1 GiB steady-state RAM (`< 2.6 GiB` under `k6` flash-sale load):

| Subsystem | Footprint | Notes |
|---|---|---|
| `k3s` server + kubelet (`k3d`) | ~520 MiB | Includes built-in NetworkPolicy enforcement |
| Flux (`source` + `kustomize`) + `git-http` | ~125 MiB | Pull-based GitOps without full Argo CD's ~1.8 GiB footprint |
| Envoy Gateway + Argo Rollouts + KEDA | ~420 MiB | Gateway API L7 splitting, Blue/Green + Canary controller, lag/RPS scaling |
| Kyverno admission controller | ~135 MiB | `Enforce` policies active; background scan reports disabled locally |
| PostgreSQL 16 + Redis 7 + NATS + MinIO | ~275 MiB | Tuned local buffers (`shared_buffers=64MB`, Redis `64mb`, NATS `64MB`) |
| OTel Collector + Prometheus + Tempo + Grafana | ~430 MiB | `2h` local metric/trace retention; Tempo single-binary; Loki omitted |
| 8 distroless Go pods (4 services x 2 replicas) | ~200 MiB | Static Go 1.23 binaries (~20–30 MiB RSS per replica) |

## Reading Order by Engineering Task

| Working on... | Read in order |
|---|---|
| Architectural trade-offs | [docs/adr/0001-pull-gitops-flux-and-monorepo-boundary.md](adr/0001-pull-gitops-flux-and-monorepo-boundary.md) through [0005](adr/0005-off-cluster-fastcdc-depot-and-otel-burnrate-loop.md) |
| Release, migration, or key workflows | [docs/workflows.md](workflows.md) -> [docs/runbooks/](runbooks/) |
| SLO burn rates, OTel, or UI telemetry | [docs/slo-and-observability.md](slo-and-observability.md) -> [cards/web-bff-and-telemetry.md](cards/web-bff-and-telemetry.md) |
| Catalog, pricing, or schema evolution | [cards/catalog-and-shedding.md](cards/catalog-and-shedding.md) -> [cards/schema-migrations.md](cards/schema-migrations.md) |
| Checkout ledger, outbox, or DLQ | [cards/commerce-ledger.md](cards/commerce-ledger.md) -> [cards/depot-and-chunking.md](cards/depot-and-chunking.md) |
| FastCDC chunking or `depotctl` CLI | [cards/depot-and-chunking.md](cards/depot-and-chunking.md) |
| Storefront React UI or Hop Inspector | [cards/storefront-ui.md](cards/storefront-ui.md) |
| GitOps, Kyverno, Cosign, or `make up` | [cards/gitops-security-and-mesh-boundary.md](cards/gitops-security-and-mesh-boundary.md) -> [docs/configuration.md](configuration.md) |
| `k6` load drills or Playwright tests | [cards/sre-drills-and-e2e.md](cards/sre-drills-and-e2e.md) -> [docs/runbooks/](runbooks/) |

## Subsystem Cards and Runbooks Index

- [cards/catalog-and-shedding.md](cards/catalog-and-shedding.md): catalog metadata, regional pricing tiers, and enrichment fault hooks
- [cards/commerce-ledger.md](cards/commerce-ledger.md): `Idempotency-Key` locks, PSP fault simulator, double-entry ledger trigger, and transactional outbox
- [cards/depot-and-chunking.md](cards/depot-and-chunking.md): FastCDC slicing, Zstd compression, Ed25519 keyring, NATS DLQ consumer, and `depotctl`
- [cards/web-bff-and-telemetry.md](cards/web-bff-and-telemetry.md): Redis `singleflight`, OpenFeature flags, `X-Depot-*` hop headers, and SSE stream
- [cards/storefront-ui.md](cards/storefront-ui.md): React 19 routes, deterministic procedural SVG covers, `TelemetryProvider`, and Hop Inspector
- [cards/schema-migrations.md](cards/schema-migrations.md): `migrations/expand/` versus `migrations/contract/`, `cmd/sql-expand-lint`, explicit-column rule, and `004` v1/v2 compatibility
- [cards/gitops-security-and-mesh-boundary.md](cards/gitops-security-and-mesh-boundary.md): Flux, Envoy Gateway, Argo Rollouts, KEDA, Kyverno Cosign gates, NetPol, and OpenTofu
- [cards/sre-drills-and-e2e.md](cards/sre-drills-and-e2e.md): Playwright `1440x980` suite, screenshots, `k6` load profiles, and `scenarios/drill-*.sh`
- [runbooks/01-bluegreen-storefront-cutover.md](runbooks/01-bluegreen-storefront-cutover.md): `web-bff` preview verification, live promotion, warm standby, and emergency undo
- [runbooks/02-canary-auto-rollback.md](runbooks/02-canary-auto-rollback.md): `commerce-ledger` canary SLO burn-rate gates and automatic rollback
- [runbooks/03-flash-sale-shedding-and-pod-kill.md](runbooks/03-flash-sale-shedding-and-pod-kill.md): stampede caching, OpenFeature shedding, KEDA scale-out, and `SIGTERM` pod-kill drain
- [runbooks/04-kyverno-supply-chain-gate.md](runbooks/04-kyverno-supply-chain-gate.md): Cosign signature enforcement and Kyverno policy rejection checks
- [runbooks/05-key-rotation-and-dlq-replay.md](runbooks/05-key-rotation-and-dlq-replay.md): Ed25519 grace-window key rotation and `commerce.order.dlq.v1` replay
