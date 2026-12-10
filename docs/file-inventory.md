# Repository File Inventory

One-line-per-file inventory of tracked repository files. Every task that creates, splits, renames, or removes a tracked file updates this inventory in the same commit.

## Root and Build Configuration

- `.dockerignore`: excludes `.git`, `.local-cluster`, build binaries, `node_modules`, and screenshots from container build contexts.
- `.env.example`: safe localhost default environment variables for Compose and `k3d` execution.
- `.gitignore`: ignores `.env`, `.local-cluster/`, build binaries, `node_modules/`, TypeScript build caches, Playwright artifacts, and OpenTofu state.
- `.golangci.yml`: Go static analysis configuration enforcing error handling, context propagation, and formatting rules.
- `buf.gen.yaml`: Protobuf and Connect-RPC Go code generation pipeline definition.
- `buf.yaml`: Protobuf module lint and breaking-change compatibility rules (`FILE` category).
- `docker-compose.yml`: sub-1 GiB inner-loop local stack running PostgreSQL 16, Redis 7, NATS JetStream, S3 object storage, and the four Go services.
- `Dockerfile`: multi-stage build producing static Go binaries and Vite assets on `gcr.io/distroless/static-debian12:nonroot` (`UID 65532`).
- `go.mod`: Go module definition and pinned dependencies for Connect-RPC, `pgx/v5`, Redis, NATS, MinIO SDK, OpenFeature, OpenTelemetry, Zstd, and Prometheus.
- `go.sum`: cryptographic checksums for all Go module dependencies.
- `LICENSE`: copyright and view-only reference licence notice.
- `Makefile`: canonical developer and operator entry points (`up`, `down`, `compose-up`, `lint`, `test`, `test-integration`, `proto`, `seed`, and `drill-*`).
- `README.md`: five-pillar overview, `1440x980` UI views, Day-2 drill summary, tech stack, quick start, and ADR links.

## CI and GitOps Release Workflows (`.github/workflows/`)

- `.github/workflows/ci.yml`: pull-request pipeline running 500-line file-size gate, SQL expand linter, `buf`, `golangci-lint`, Go race unit + integration tests, React strict TS/Vitest/Vite build, OpenTofu validate, `kubeconform`, and `kyverno apply`.
- `.github/workflows/gitops-release.yml`: immutable distroless image build, Syft CycloneDX SBOM, Trivy scan, keyless Sigstore Cosign signing, and `@sha256` GitOps manifest update workflow (zero `kubectl apply`).

## Core Architecture, ADRs, Cards, Runbooks, and Screenshots (`docs/`)

- `docs/architecture.md`: five-pillar system overview, control-plane versus binary data-plane split, four-layer Go package layout, PostgreSQL table ownership, `k3d` memory budget, and reading order.
- `docs/configuration.md`: host port table, environment variables grouped by service, OpenFeature flag catalog, and `Makefile` command reference.
- `docs/file-inventory.md`: living one-line-per-file repository inventory.
- `docs/slo-and-observability.md`: unified OpenTelemetry pipeline, 30-day SLO targets, multi-window `14.4x` and `6x` Prometheus burn-rate rules, separated health probes, and `X-Depot-*` hop headers.
- `docs/workflows.md`: pull-based Flux GitOps loop, Blue/Green preview cutover, Gateway API Canary, OpenFeature decoupling, expand-and-contract SQL migrations, NATS outbox/DLQ, and Ed25519 key rotation.
- `docs/adr/0001-pull-gitops-flux-and-monorepo-boundary.md`: pull-based Flux `@sha256` reconciliation versus CI `kubectl apply` and full Argo CD, plus monorepo `gitops/` separation.
- `docs/adr/0002-bluegreen-vs-canary-and-openfeature.md`: Blue/Green preview cutover for `web-bff` asset consistency versus Envoy Gateway API Canary for transactional services, plus OpenFeature release decoupling.
- `docs/adr/0003-expand-contract-migrations-and-outbox-dlq.md`: CI-enforced additive `migrations/expand/`, explicit SQL column lists, transactional outbox atomicity, and NATS JetStream DLQ isolation.
- `docs/adr/0004-gateway-netpol-kyverno-over-local-mesh-and-eso.md`: Envoy Gateway API, default-deny `NetworkPolicy`, and Kyverno Cosign verification versus local DinD service meshes and fake-backed ESO.
- `docs/adr/0005-off-cluster-fastcdc-depot-and-otel-burnrate-loop.md`: FastCDC content-addressed binary depot via pre-signed object storage URLs and unified OTel + Tempo + multi-window SLO burn-rate rollback loop.
- `docs/cards/catalog-and-shedding.md`: `CatalogService` RPCs, regional price calculation, fictional indie seed, KEDA RPS scaling, and enrichment fault hooks.
- `docs/cards/commerce-ledger.md`: `CommerceService` checkout, `Idempotency-Key` locks, PSP simulator, `BIGINT` double-entry ledger trigger, and transactional NATS outbox.
- `docs/cards/depot-and-chunking.md`: `DepotService` entitlements, NATS DLQ isolation, Ed25519 active/grace keyring, FastCDC + Zstd chunking, pre-signed S3 URLs, and `depotctl`.
- `docs/cards/gitops-security-and-mesh-boundary.md`: Flux GitOps, Envoy Gateway API, Argo Rollouts, KEDA, distroless Cosign verification, Kyverno `Enforce` policies, default-deny `NetworkPolicy`, and OpenTofu.
- `docs/cards/schema-migrations.md`: `migrations/expand/` versus `migrations/contract/`, `cmd/sql-expand-lint` rules, `SELECT *` ban, and `004` v1/v2 concurrent compatibility test.
- `docs/cards/sre-drills-and-e2e.md`: `k6` flash-sale and canary load scripts, five self-resetting `scenarios/drill-*.sh` runners, and Playwright `1440x980` screenshot suite.
- `docs/cards/storefront-ui.md`: strict-TypeScript React 19 views, procedural SVG cover generator, isolated `TelemetryProvider`, Platform Telemetry Bar, and Hop Inspector drawer.
- `docs/cards/web-bff-and-telemetry.md`: REST BFF, Redis `singleflight` stampede coalescing, OpenFeature dark-launch and shedding flags, `X-Depot-*` hop headers, and SSE hub.
- `docs/diagrams/architecture-and-workflows.svg`: dark-slate `1440x1040` vector diagram mapping the runtime control/binary data planes and closed-loop GitOps, Kyverno, Blue/Green, and SLO Canary rollback workflows.
- `docs/runbooks/01-bluegreen-storefront-cutover.md`: `web-bff` GitOps digest bump, `:8581` preview smoke verification, atomic `:8580` cutover, and instant rollback (`make drill-bluegreen`).
- `docs/runbooks/02-canary-auto-rollback.md`: `commerce-ledger` canary SLO gates, `PSP_FAILURE_RATIO` fault injection, automatic abort, and ledger balance check (`make drill-bad-canary`).
- `docs/runbooks/03-flash-sale-shedding-and-pod-kill.md`: stampede coalescing, OpenFeature breaker shedding, KEDA scale-out, and `SIGTERM` zero-drop pod-kill drain (`make drill-flash-sale`).
- `docs/runbooks/04-kyverno-supply-chain-gate.md`: Cosign signature verification and Kyverno admission rejection of non-compliant workloads (`make drill-policy-gate`).
- `docs/runbooks/05-key-rotation-and-dlq-replay.md`: Ed25519 grace-window key rotation during active `depotctl sync` and `commerce.order.dlq.v1` poison-pill replay (`make drill-key-and-dlq`).
- `docs/screenshots/checkout-ledger-receipt.png`: `1440x980` Playwright capture of idempotent checkout replay and balanced double-entry PostgreSQL ledger rows.
- `docs/screenshots/game-detail-shedding.png`: `1440x980` Playwright capture of tripped enrichment circuit breakers gracefully shedding secondary widgets while core purchase stays active.
- `docs/screenshots/library-depotctl.png`: `1440x980` Playwright capture of owned depot licenses, rotated Ed25519 keyring status, and pre-signed `depotctl sync` commands.
- `docs/screenshots/storefront-telemetry.png`: `1440x980` Playwright capture of the storefront grid, OpenFeature Insiders dark launch, Platform Telemetry Bar, and expanded Hop Inspector drawer.

## Protobuf Contracts (`proto/`) and Generated Go Stubs (`gen/`)

- `proto/depotgrid/v1/catalog.proto`: `CatalogService` RPC contracts for game browsing, regional pricing, reviews, recommendations, activity feeds, and concurrent player counts.
- `proto/depotgrid/v1/commerce.proto`: `CommerceService` RPC contracts for idempotent checkouts, double-entry ledger receipts, and demo buyer wallet management.
- `proto/depotgrid/v1/depot.proto`: `DepotService` RPC contracts for FastCDC build uploads, pre-signed chunk negotiation, Ed25519 manifest publishing, keyring rotation, and player entitlements.
- `proto/depotgrid/v1/events.proto`: asynchronous NATS JetStream event schemas (`OrderCompletedEvent`) with W3C `traceparent` propagation.
- `gen/go/depotgrid/v1/catalog.pb.go`: generated Protobuf types for `catalog.proto`.
- `gen/go/depotgrid/v1/commerce.pb.go`: generated Protobuf types for `commerce.proto`.
- `gen/go/depotgrid/v1/depot.pb.go`: generated Protobuf types for `depot.proto`.
- `gen/go/depotgrid/v1/events.pb.go`: generated Protobuf types for `events.proto`.
- `gen/go/depotgrid/v1/depotgridv1connect/catalog.connect.go`: generated Connect-RPC client and server interfaces for `CatalogService`.
- `gen/go/depotgrid/v1/depotgridv1connect/commerce.connect.go`: generated Connect-RPC client and server interfaces for `CommerceService`.
- `gen/go/depotgrid/v1/depotgridv1connect/depot.connect.go`: generated Connect-RPC client and server interfaces for `DepotService`.

## Zero-Downtime SQL Migrations (`migrations/`)

- `migrations/expand/001_catalog_baseline.sql`: additive baseline tables for studios, games, reviews, activity items, and active sale windows.
- `migrations/expand/002_commerce_ledger_outbox.sql`: additive tables for buyer accounts, orders, `idempotency_keys`, `ledger_entries`, deferred double-entry balance trigger, and `outbox_events`.
- `migrations/expand/003_depot_manifests_keys.sql`: additive tables for entitlements, `processed_events`, Ed25519 `signing_keys`, content-addressed `depot_chunks`, and `depot_builds`.
- `migrations/expand/004_regional_price_tiers.sql`: additive expand migration introducing `regional_price_tiers` alongside dual-write synchronization trigger for v1/v2 Blue/Green coexistence.
- `migrations/contract/004_drop_legacy_price_cents.sql`: post-cutover contract migration removing legacy `games.legacy_price_cents` once v1 pods are retired.

## Shared Go Platform Packages (`pkg/`)

- `pkg/chunker/fastcdc.go`: deterministic gear-hash FastCDC variable-size chunker (`256 KiB` min, `1 MiB` avg, `4 MiB` max), streaming directory indexer, Zstd compression, and SHA-256 verification.
- `pkg/chunker/manifest.go`: canonical JSON build manifest model, confined relative path validation, and Ed25519 signing/verification against active and grace-window public keys.
- `pkg/chunker/chunker_test.go`: unit tests verifying `< 15%` FastCDC delta invalidation on localized patches and Ed25519 active/grace/retired keyring verification.
- `pkg/featureflags/openfeature.go`: OpenFeature Go SDK provider backed by Redis runtime overrides for dark-launch cohort targeting, enrichment shedding, and fault injection.
- `pkg/featureflags/featureflags_test.go`: unit tests covering cohort targeting (`X-Depot-Preview-Group: insiders`) and dynamic flag overrides.
- `pkg/health/probes.go`: separated `/health/startup`, deadlock-only `/health/live`, dependency-aware `/health/ready`, and `SIGTERM` pre-drain HTTP shutdown coordinator.
- `pkg/health/health_test.go`: unit tests verifying `/health/live` stays `200` during DB outages and `SIGTERM` flips `/health/ready` to `503` while draining in-flight requests.
- `pkg/idempotency/store.go`: SHA-256 request payload hashing, autocommit and transactional PostgreSQL `idempotency_keys` reservation/replay helpers with 30s stale lock reclaim, and in-memory test store.
- `pkg/idempotency/store_test.go`: unit tests for idempotent replay receipts and conflicting payload detection.
- `pkg/outbox/outbox.go`: transactional PostgreSQL `outbox_events` enqueueing, `FOR UPDATE SKIP LOCKED` NATS JetStream publisher, bounded retry classifier, and `commerce.order.dlq.v1` isolation.
- `pkg/outbox/outbox_test.go`: unit tests verifying poison-pill and retry-exhausted message routing into the dead-letter stream.
- `pkg/s3presign/presign.go`: dual internal S3 client (`StatChunk`, bucket readiness) plus offline SigV4 public-endpoint presigner for direct client-to-storage chunk `PUT` and `GET` URLs.
- `pkg/s3presign/presign_test.go`: unit tests proving offline presigning emits valid public-host SigV4 URLs without network calls.
- `pkg/singlecache/cache.go`: Redis soft/hard TTL cache paired with in-process `singleflight.Group` stampede coalescing and graceful Redis-down bypass.
- `pkg/singlecache/cache_test.go`: concurrency test proving 500 simultaneous cache-miss reads coalesce into one upstream loader execution.
- `pkg/telemetry/headers.go`: `X-Depot-{Track,Revision,Pod,Schema-Phase,Cache,Shed-Flags}` hop metadata middleware and RPC header extraction.
- `pkg/telemetry/logging.go`: `log/slog` JSON handler automatically injecting OpenTelemetry `trace_id`, `span_id`, service version, and deployment track.
- `pkg/telemetry/otel.go`: OpenTelemetry W3C `TraceContext` tracer bootstrap and Prometheus RPC request/latency histogram instrumentation.
- `pkg/telemetry/telemetry_test.go`: unit tests for hop-header injection and `trace_id` structured JSON log correlation.

## CLI Tools and Seeders (`cmd/`)

- `cmd/depotctl/main.go`: `depotctl` CLI entry point dispatching `push`, `sync`, `keygen`, and `dlq-replay` subcommands.
- `cmd/depotctl/push.go`: studio build publisher slicing directories with FastCDC, deduplicating existing chunks, uploading missing Zstd chunks via pre-signed `PUT` URLs, and signing Ed25519 manifests.
- `cmd/depotctl/sync.go`: player depot client verifying Ed25519 manifest signatures, reusing intact local chunks, downloading delta chunks via pre-signed `GET` URLs, and assembling files atomically.
- `cmd/depotctl/keys_and_dlq.go`: Ed25519 grace-window key rotation/retirement commands and `commerce.order.dlq.v1` inspection, poison-pill injection, and repaired payload replay.
- `cmd/depotctl/depotctl_test.go`: live PostgreSQL/NATS/S3 integration test proving `< 15%` delta transfer on a 12 MiB multi-file patch plus poison-pill DLQ isolation and replay.
- `cmd/git-http-server/main.go`: lightweight Go `net/http/cgi` wrapper around `git-http-backend` serving Git Smart HTTP inside `k3d` for Flux `source-controller`.
- `cmd/seed/fixtures.go`: deterministic fictional catalog fixtures (4 indie studios, 8 games, regional EUR/USD/GBP tiers, active flash-sale windows, and demo buyer account).
- `cmd/seed/main.go`: idempotent expand-migration runner, catalog/wallet seeder, ephemeral `k1` Ed25519 key generator, and initial FastCDC depot build publisher.
- `cmd/sql-expand-lint/main.go`: static AST/regex linter forbidding destructive DDL in `migrations/expand/` and banning `SELECT *` / `RETURNING *` across `services/**/*.go`.
- `cmd/sql-expand-lint/main_test.go`: unit tests validating rejection of destructive DDL and verifying all repository migrations and Go SQL queries pass.

## Backend Microservices (`services/`)

- `services/catalog-pricing/cmd/server/main.go`: `catalog-pricing` binary wiring `pgxpool`, OpenFeature fault hooks, OTel, Prometheus metrics, and graceful `SIGTERM` drain.
- `services/catalog-pricing/internal/domain/catalog.go`: pure regional integer price math, active discount window selection, and search/genre filtering rules.
- `services/catalog-pricing/internal/domain/catalog_test.go`: table-driven unit tests for regional integer cent discounts and catalog predicates.
- `services/catalog-pricing/internal/app/service.go`: catalog query use cases and OpenFeature enrichment latency/error fault injection hooks.
- `services/catalog-pricing/internal/adapters/postgres_repo.go`: explicit-column `pgx/v5` queries supporting both v1 baseline and v2 `regional_price_tiers` reads.
- `services/catalog-pricing/internal/adapters/compat_integration_test.go`: live PostgreSQL integration test proving v1 and v2 repositories run concurrently during expand migration `004`.
- `services/catalog-pricing/internal/api/handler.go`: Connect-RPC `CatalogService` handlers and domain error translation.
- `services/commerce-ledger/cmd/server/main.go`: `commerce-ledger` binary wiring `pgxpool`, NATS JetStream transactional outbox poller, Prometheus checkout/ledger metrics, and `SIGTERM` drain.
- `services/commerce-ledger/internal/domain/ledger.go`: pure double-entry checkout plan builder conserving every cent across buyer, platform fee (`12%`), and studio payable legs.
- `services/commerce-ledger/internal/domain/ledger_test.go`: unit tests proving cent conservation across odd-cent discounts and multi-item carts.
- `services/commerce-ledger/internal/app/service.go`: idempotent checkout orchestration, dark-launch bundle discount application, PSP settlement, and metric recording.
- `services/commerce-ledger/internal/adapters/postgres_repo.go`: atomic wallet and post-PSP PostgreSQL checkout commits writing `idempotency_keys`, `orders`, `ledger_entries`, and `outbox_events`.
- `services/commerce-ledger/internal/adapters/psp_and_catalog.go`: configurable PSP latency/fault simulator (`PSP_FAILURE_RATIO`) and outbound `CatalogService` pricing client.
- `services/commerce-ledger/internal/adapters/commerce_integration_test.go`: live PostgreSQL integration test verifying 10-goroutine `Idempotency-Key` checkout races and deferred ledger balance trigger enforcement.
- `services/commerce-ledger/internal/api/handler.go`: Connect-RPC `CommerceService` handlers.
- `services/depot-service/cmd/server/main.go`: `depot-service` binary wiring `pgxpool`, dual S3 presigner, NATS JetStream order consumer, OTel, and `SIGTERM` drain.
- `services/depot-service/internal/domain/depot.go`: content-addressed object key layout, active signing-key publication invariant, and entitlement rules.
- `services/depot-service/internal/domain/depot_test.go`: unit tests for content-addressed SHA-256 object keys and retired-key publication rejection.
- `services/depot-service/internal/app/service.go`: chunk upload/download URL presigning, Ed25519 manifest publication verification, keyring rotation, and idempotent entitlement grants.
- `services/depot-service/internal/adapters/nats_consumer.go`: JetStream durable consumer (`depot-entitlement-grant`) isolating malformed/poison-pill payloads into `commerce.order.dlq.v1`.
- `services/depot-service/internal/adapters/postgres_repo.go`: PostgreSQL repository for entitlements, `processed_events` deduplication, `signing_keys`, `depot_chunks`, and `depot_builds`.
- `services/depot-service/internal/api/handler.go`: Connect-RPC `DepotService` handlers.
- `services/depot-service/servertest/harness.go`: reusable in-process `DepotService` + NATS JetStream consumer test harness for `cmd/depotctl` end-to-end verification.
- `services/web-bff/cmd/server/main.go`: `web-bff` binary wiring Redis `singleflight` cache, OpenFeature client, per-widget circuit breakers, SSE telemetry hub, and static SPA serving.
- `services/web-bff/internal/domain/breaker.go`: sliding-window enrichment circuit breaker tripping on p95 latency (`> 120ms`) or error ratio (`> 2%`) with automatic half-open probe recovery.
- `services/web-bff/internal/domain/breaker_test.go`: unit tests covering latency-triggered breaker open state and cooldown recovery.
- `services/web-bff/internal/app/service.go`: storefront/detail/checkout/library BFF aggregation, concurrent widget shedding, hop-trace collection, and `depotctl` command synthesis.
- `services/web-bff/internal/app/sse_hub.go`: non-blocking Server-Sent Events broadcaster streaming live hop, cache, flag, keyring, and breaker snapshots to UI subscribers.
- `services/web-bff/internal/adapters/rpc_clients.go`: Connect-RPC upstream clients propagating W3C `traceparent` and extracting downstream `X-Depot-*` hop headers.
- `services/web-bff/internal/api/http_routes.go`: REST `/api/v1/*` handlers, `/api/v1/telemetry/stream` SSE endpoint, operator flag endpoint, and SPA fallback handler.
- `services/web-bff/internal/api/bff_test.go`: 120-goroutine stampede coalescing, `/health/*` + `/` ServeMux coexistence, and automatic latency-shedding unit test.

## Storefront React 19 Frontend and E2E Suite (`web/`)

- `web/package.json`: frontend dependencies and scripts (`dev`, `build`, `lint`, `test`, `test:e2e`).
- `web/package-lock.json`: deterministic npm dependency lockfile.
- `web/tsconfig.json`: strict TypeScript compiler configuration (`strict: true`, `noUncheckedIndexedAccess: true`).
- `web/vite.config.ts`: Vite build, `:5203` `/api` dev proxy, and Vitest `jsdom` configuration.
- `web/tailwind.config.js`: dark-slate storefront and telemetry palette configuration.
- `web/postcss.config.js`: PostCSS Tailwind and Autoprefixer setup.
- `web/eslint.config.js`: flat ESLint configuration banning explicit `any` and unused symbols across TypeScript/React files.
- `web/playwright.config.ts`: Chromium `1440x980` dark-mode Playwright E2E configuration targeting `http://127.0.0.1:8580`.
- `web/index.html`: HTML shell loading Inter and JetBrains Mono fonts for the DepotGrid storefront.
- `web/src/index.css`: Tailwind base layers and dark-theme scrollbar styling.
- `web/src/main.tsx`: React 19 root mounting `BrowserRouter`, `TelemetryProvider`, and `App`.
- `web/src/App.tsx`: top navigation bar (region selector, live wallet balance, cart badge), persistent `PlatformTelemetryBar`, and route layout.
- `web/src/testSetup.ts`: `@testing-library/jest-dom` Vitest setup.
- `web/src/api/types.ts`: TypeScript interfaces for catalog cards, regional prices, sheddable widgets, balanced ledger receipts, depot library entries, and hop telemetry.
- `web/src/api/client.ts`: typed HTTP client capturing `X-Depot-*` response headers and forwarding `X-Depot-Preview-Group` and `Idempotency-Key` headers.
- `web/src/api/telemetry.tsx`: isolated `TelemetryProvider` context managing `/api/v1/telemetry/stream` SSE updates, cart state, region selection, and OpenFeature Insiders cohort state.
- `web/src/components/telemetry/PlatformTelemetryBar.tsx`: persistent top bar surfacing Blue/Green or Canary track, revision, pod name, schema phase, cache outcome, breaker pills, and Insiders toggle.
- `web/src/components/telemetry/HopInspectorDrawer.tsx`: expandable drawer rendering per-hop service revision, track, pod identity, schema phase, cache status, latency, and W3C `trace_id`.
- `web/src/components/catalog/ProceduralCover.tsx`: deterministic SVG game cover art generator seeded by each fictional title's `cover_seed`.
- `web/src/components/catalog/FlashSaleBanner.tsx`: active sale campaign hero banner and OpenFeature `dark_launch.bundle_pricing` preview callout.
- `web/src/components/catalog/GameCard.tsx`: storefront catalog card with procedural cover, regional discount badge, and cart quick-add button.
- `web/src/components/catalog/ShedWidgetSlot.tsx`: secondary enrichment container rendering an explicit `CIRCUIT OPEN · SHED` degraded notice whenever a widget breaker trips.
- `web/src/pages/StorefrontPage.tsx`: storefront home view with search, genre, and active-sale filters.
- `web/src/pages/GameDetailPage.tsx`: game detail view pairing core pricing/purchase controls with four independently sheddable enrichment panels.
- `web/src/pages/CheckoutPage.tsx`: idempotent checkout flow displaying the client `Idempotency-Key`, duplicate-retry simulator, and balanced double-entry PostgreSQL ledger table.
- `web/src/pages/LibraryPage.tsx`: owned game depot view displaying NATS-granted licenses, Ed25519 keyring status badges, and copyable pre-signed `depotctl sync` commands.
- `web/src/__tests__/PlatformTelemetryBar.test.tsx`: Vitest test verifying track/pod/schema badges, Insiders toggle, and Hop Inspector drawer expansion.
- `web/src/__tests__/GameDetailShedding.test.tsx`: Vitest test verifying `CIRCUIT OPEN` degraded placeholders appear on shed widgets while purchase controls remain interactive.
- `web/src/__tests__/CheckoutIdempotency.test.tsx`: Vitest test verifying duplicate retries reuse the identical `Idempotency-Key` and render balanced double-entry ledger legs.
- `web/src/__tests__/LibraryAndBundlePolish.test.tsx`: Vitest tests verifying breaker pill reset, Insiders 10% bundle discount preview, and Ed25519 keyring status badges.
- `web/e2e/storefront.spec.ts`: end-to-end Playwright test verifying storefront telemetry, widget shedding, idempotent ledger checkout, async library grant, and capturing 4 `1440x980` screenshots.

## Declarative Infrastructure (`infra/`) and Pull-Based GitOps (`gitops/`)

- `infra/k3d/k3d-config.yaml`: single-node `k3d` cluster and local `:8550` OCI registry configuration binding `:8580`, `:8581`, `:8582`, `:8583`, `:8590`, and `:8591` on `127.0.0.1`.
- `infra/k3d/git-server.yaml`: hardened non-root `UID 65532` in-cluster Git Smart HTTP server (`git-http-server`) polled by Flux `source-controller`.
- `infra/opentofu/versions.tf`: OpenTofu `>= 1.8` and `hashicorp/aws ~> 5.75` provider constraints.
- `infra/opentofu/variables.tf`: typed variables for environment, region, VPC CIDR, EKS version, PostgreSQL size, and depot bucket naming.
- `infra/opentofu/main.tf`: cloud reference architecture provisioning VPC subnets, EKS cluster, Multi-AZ KMS-encrypted RDS PostgreSQL 16 ledger, private S3 chunk depot, and workload IAM roles.
- `infra/opentofu/outputs.tf`: OpenTofu outputs for cluster endpoint, depot bucket ID, `depot-service` presigner IAM policy ARN, and Multi-AZ ledger PostgreSQL endpoint.
- `gitops/platform/flux-sync.yaml`: Flux `GitRepository` and `Kustomization` resources reconciling `gitops/platform/observability` and `gitops/clusters/k3d-local`.
- `gitops/platform/kyverno-policies.yaml`: four `Enforce` Kyverno `ClusterPolicy` rules rejecting mutable tags, root UIDs, writable root filesystems, and missing probes/memory limits.
- `gitops/platform/observability/kustomization.yaml`: Kustomize entry point for the `depotgrid-obs` namespace and telemetry stack.
- `gitops/platform/observability/observability-stack.yaml`: memory-capped OTel Collector, Tempo, Prometheus (`2h` TSDB), Grafana, and provisioned DepotGrid SLO dashboard ConfigMaps.
- `gitops/platform/observability/prometheus-slo-rules.yaml`: 30-day SLO recording rules and multi-window `14.4x` fast-burn and `6x` slow-burn alerting rules.
- `gitops/apps/base/kustomization.yaml`: base Kustomize manifest list for all `depotgrid` application workloads, policies, scalers, and Gateway API routes.
- `gitops/apps/base/namespace.yaml`: `depotgrid` namespace manifest with PodSecurity labels.
- `gitops/apps/base/backing-stores.yaml`: local in-cluster PostgreSQL 16, Redis 7, NATS JetStream, and S3-compatible object storage manifests.
- `gitops/apps/base/catalog-pricing.yaml`: non-root distroless `Deployment` and `Service` for `catalog-pricing`.
- `gitops/apps/base/commerce-ledger-rollout.yaml`: Argo `Rollout` (`canary` `5% -> 25% -> 50% -> 100%` via Gateway API plugin) and stable/canary `Service` manifests for `commerce-ledger`.
- `gitops/apps/base/depot-service-rollout.yaml`: Argo `Rollout` (`canary` `10% -> 50% -> 100%` via Gateway API plugin) and stable/canary `Service` manifests for `depot-service`.
- `gitops/apps/base/web-bff-rollout.yaml`: Argo `Rollout` (`blueGreen` with `web-bff-live`, `web-bff-preview`, `prePromotionAnalysis`, and `300s` warm scale-down delay) for `web-bff`.
- `gitops/apps/base/analysis-templates.yaml`: Argo `AnalysisTemplate` gates querying preview smoke readiness and Prometheus canary error ratio, p99 latency, ledger balance, and outbox lag.
- `gitops/apps/base/gateway-routes.yaml`: Envoy Gateway `EnvoyProxy`, `GatewayClass`, dual-listener `Gateway` (`:8080` live, `:8081` preview), L7 IP `BackendTrafficPolicy`, and weighted `HTTPRoute` manifests.
- `gitops/apps/base/network-policies.yaml`: default-deny ingress/egress `NetworkPolicy` and explicit least-privilege service-to-service and backing-store edges.
- `gitops/apps/base/keda-pdb.yaml`: `PodDisruptionBudget` manifests (`minAvailable: 1`) and KEDA `ScaledObject` triggers on Prometheus RPS and NATS JetStream consumer lag.
- `gitops/clusters/k3d-local/kustomization.yaml`: local `k3d` overlay pinning `@sha256` local registry digests and applying laptop memory caps.
- `gitops/clusters/k3d-local/resource-caps.yaml`: compact CPU/memory resource patches keeping the full `k3d` stack within `2.6 GiB` RAM.
- `gitops/clusters/prod-reference/kustomization.yaml`: production reference overlay enabling multi-AZ topology spread and keyless Sigstore verification.
- `gitops/clusters/prod-reference/kyverno-sigstore-keyless.yaml`: production Kyverno `verifyImages` policy enforcing GitHub Actions OIDC Fulcio/Rekor signatures and CycloneDX SBOM attestations.
- `gitops/clusters/prod-reference/topology-hpa.yaml`: production 3-replica `topologySpreadConstraints` across availability zones.

## Bootstrap Scripts (`scripts/`) and Automated Drills (`scenarios/`)

- `scripts/bootstrap-tools.sh`: idempotent SHA-256-verified installer for pinned `buf`, `cosign`, `flux`, `golangci-lint`, `k3d`, `k6`, `kubeconform`, `kubectl`, `kubectl-argo-rollouts`, `kyverno`, `syft`, and `tofu` binaries.
- `scripts/bump-gitops-digest.sh`: GitOps helper committing `@sha256` digests or env updates to the local staging repo and syncing into the in-cluster Flux `git-server`.
- `scripts/check-file-size.sh`: CI gate enforcing the 500-line ceiling across non-test `.go`, `.ts`, and `.tsx` source files with an empty grandfather list.
- `scripts/compose-init.sh`: waits for Docker Compose backing stores and runs `cmd/seed`.
- `scripts/k3d-up.sh`: single-command `make up` bootstrap creating `k3d`, installing Flux/Envoy Gateway/Argo Rollouts/KEDA/Kyverno, signing distroless images with Cosign, reconciling via Flux, and seeding the depot.
- `scripts/local-cosign-sign.sh`: generates ephemeral `.local-cluster/cosign.{key,pub}`, emits CycloneDX SBOMs via Syft, and signs local OCI `@sha256` digests.
- `scripts/sync-go-deps.sh`: populates and tidies `go.sum` inside the repo-local Go module cache.
- `scenarios/k6/canary-checkout.k6.js`: `k6` idempotent checkout traffic generator tracking stable versus canary responses during `commerce-ledger` rollouts.
- `scenarios/k6/flash-sale.k6.js`: `k6` dual-scenario flash-sale stampede and concurrent checkout SLO verifier.
- `scenarios/drill-bluegreen.sh`: automated Runbook 01 verifier for GitOps Blue/Green preview gating, atomic `:8580` cutover, and sub-second undo (`make drill-bluegreen`).
- `scenarios/drill-bad-canary.sh`: automated Runbook 02 verifier for Prometheus SLO canary auto-rollback at `5%` weight and PostgreSQL ledger balance (`make drill-bad-canary`).
- `scenarios/drill-flash-sale.sh`: automated Runbook 03 verifier for stampede coalescing, OpenFeature breaker shedding, off-cluster `depotctl sync`, `SIGTERM` pod-kill drain, and `2.6 GiB` RAM budget (`make drill-flash-sale`).
- `scenarios/drill-policy-gate.sh`: automated Runbook 04 verifier proving Kyverno admission webhooks block `:latest`, root `UID 0`, missing limits/probes, and unsigned digests (`make drill-policy-gate`).
- `scenarios/drill-key-and-dlq.sh`: automated Runbook 05 verifier for zero-drop Ed25519 `k1 -> k2` key rotation, poison-pill NATS DLQ isolation, and `dlq-replay` recovery (`make drill-key-and-dlq`).
