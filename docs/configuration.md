# Configuration and Command Reference

All DepotGrid services are configured strictly via environment variables (Twelve-Factor). `.env.example` provides local defaults for `make compose-up`, while `gitops/apps/base/` and `gitops/clusters/k3d-local/` declare Kubernetes `ConfigMap` and runtime `Secret` bindings for `make up`.

## Host Port Map (`127.0.0.1`)

| Port | Runtime Mode | Component | Purpose |
|---|---|---|---|
| `5203` | Vite Dev | `web` (`npm run dev`) | Local React dev server proxying `/api` to `127.0.0.1:8500` |
| `5204` | Playwright E2E | `web` (`playwright test`) | Isolated e2e frontend server |
| `5436` | Compose | PostgreSQL 16 | Host port mapped to container `:5432` |
| `6381` | Compose | Redis 7 | Host port mapped to container `:6379` |
| `8500` | Compose | `web-bff` | Storefront API, SSE telemetry stream, and static SPA |
| `8501` | Compose | `catalog-pricing` | Catalog and pricing Connect-RPC service |
| `8502` | Compose | `commerce-ledger` | Checkout ledger Connect-RPC service + outbox poller |
| `8503` | Compose | `depot-service` | Entitlements, signing keys, and MinIO URL presigner |
| `8510` | Compose | MinIO S3 API | Direct pre-signed `PUT`/`GET` chunk endpoint for `depotctl` |
| `8511` | Compose | MinIO Console | Object store browser UI |
| `8522` | Compose | NATS JetStream | Host port mapped to container `:4222` |
| `8580` | `k3d` (`make up`) | Envoy Gateway (Live) | Production-equivalent live storefront listener (`web-bff-live`) |
| `8581` | `k3d` (`make up`) | Envoy Gateway (Preview) | Blue/Green preview listener (`web-bff-preview`) |
| `8590` | `k3d` (`make up`) | Prometheus | Metrics UI and Argo Rollouts `AnalysisTemplate` query endpoint |
| `8591` | `k3d` (`make up`) | Grafana | Pre-wired SLO burn-rate, rollout weight, and Tempo trace dashboards |

## Environment Variables by Area

### Common Service Runtime (`services/*`)

| Variable | Default (Compose) | Description |
|---|---|---|
| `SERVICE_NAME` | per binary | Logical OTel `service.name` (`web-bff`, `catalog-pricing`, `commerce-ledger`, `depot-service`) |
| `SERVICE_VERSION` | `v1.1.0` | Emitted in `X-Depot-Revision`, OTel resource attributes, and JSON logs |
| `DEPLOYMENT_TRACK` | `blue` / `stable` | Emitted in `X-Depot-Track` (`blue`, `green`, `stable`, `canary`) |
| `POD_NAME` | hostname | Populated via Kubernetes downward API (`metadata.name`) for `X-Depot-Pod` |
| `SCHEMA_PHASE` | `expand-004` | Reported in `X-Depot-Schema-Phase` (`expand-004` or `contract-004`) |
| `HTTP_ADDR` | `:8080` (`:8500–8503` local) | Listen address for Connect-RPC, REST, and `/health/{startup,live,ready}` |
| `DRAIN_PRE_WAIT_MS` | `2000` | Milliseconds `/health/ready` stays `503` on `SIGTERM` before HTTP server drain starts |
| `SHUTDOWN_TIMEOUT_MS` | `10000` | Maximum graceful drain budget on `SIGTERM` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `http://127.0.0.1:4317` | OTel Collector gRPC endpoint (disabled cleanly when unset in unit tests) |
| `LOG_LEVEL` | `INFO` | `log/slog` level (`DEBUG`, `INFO`, `WARN`, `ERROR`) |

### Data Stores and Messaging

| Variable | Default (Compose) | Description |
|---|---|---|
| `DATABASE_URL` | `postgres://depotgrid:depotgrid_local@127.0.0.1:5436/depotgrid?sslmode=disable` | PostgreSQL 16 DSN (`pgxpool`) |
| `REDIS_ADDR` | `127.0.0.1:6381` | Redis 7 address for `singleflight` cache, OpenFeature flags, and breaker window stats |
| `NATS_URL` | `nats://127.0.0.1:8522` | NATS JetStream broker URL |
| `MINIO_ENDPOINT` | `127.0.0.1:8510` | Internal S3 endpoint for bucket verification |
| `MINIO_PUBLIC_ENDPOINT` | `http://127.0.0.1:8510` | Public base URL embedded in pre-signed `PUT`/`GET` chunk URLs handed to `depotctl` |
| `MINIO_BUCKET` | `depot-chunks` | Content-addressed FastCDC chunk storage bucket |
| `MINIO_ACCESS_KEY` | generated at bootstrap | Runtime S3 access key (never hardcoded in tracked manifests) |
| `MINIO_SECRET_KEY` | generated at bootstrap | Runtime S3 secret key (never hardcoded in tracked manifests) |

### Service-Specific Controls and Fault Hooks

| Variable | Service | Default | Description |
|---|---|---|---|
| `CATALOG_RPC_URL` | `web-bff`, `commerce-ledger` | `http://127.0.0.1:8501` | Upstream `CatalogService` base URL |
| `COMMERCE_RPC_URL` | `web-bff` | `http://127.0.0.1:8502` | Upstream `CommerceService` base URL |
| `DEPOT_RPC_URL` | `web-bff`, `depotctl` | `http://127.0.0.1:8503` | Upstream `DepotService` base URL |
| `CACHE_SOFT_TTL_MS` | `web-bff` | `5000` | Fresh Redis read-through cache window before background refresh |
| `CACHE_HARD_TTL_MS` | `web-bff` | `60000` | Maximum stale-while-revalidate window during upstream turbulence |
| `BREAKER_LATENCY_P95_MS` | `web-bff` | `120` | Enrichment p95 threshold that trips automatic widget load shedding |
| `BREAKER_ERROR_RATIO` | `web-bff` | `0.02` | Enrichment error ratio (`2%`) that trips automatic widget load shedding |
| `PSP_FAILURE_RATIO` | `commerce-ledger` | `0.0` | Deterministic simulated PSP failure ratio (`0.04` during `make drill-bad-canary`) |
| `PSP_LATENCY_MS` | `commerce-ledger` | `15` | Simulated PSP capture latency in milliseconds |
| `OUTBOX_POLL_INTERVAL_MS` | `commerce-ledger` | `250` | Poll cadence for unpublished `outbox_events` |
| `DEPOT_PRESIGN_TTL_SECONDS` | `depot-service` | `300` | Lifetime of pre-signed MinIO `PUT` and `GET` chunk URLs |
| `DEPOT_DLQ_MAX_DELIVER` | `depot-service` | `4` | Maximum NATS delivery attempts before routing to `commerce.order.dlq.v1` |
| `DEPOT_OPERATOR_CODE` | `web-bff`, `depot-service`, `depotctl` | `local-dev-operator` | Constant-time verified `X-Depot-Operator-Code` gating `/api/v1/operator/flags`, `PrepareUpload`, `PublishBuild`, and `RotateSigningKey` (ephemeral secret in `k3d`) |

## OpenFeature Flag Catalog (`pkg/featureflags`)

| Flag Key | Type | Default | Behavior |
|---|---|---|---|
| `dark_launch.bundle_pricing` | `bool` | `false` (`true` for `insiders`) | Enables multi-game bundle discount preview when `X-Depot-Preview-Group: insiders` is set |
| `shed.recommendations` | `bool` | `false` | Skips `CatalogService/GetRecommendations` and marks `X-Depot-Shed-Flags` |
| `shed.reviews` | `bool` | `false` | Skips `CatalogService/GetReviewsSummary` and marks `X-Depot-Shed-Flags` |
| `shed.activity_feed` | `bool` | `false` | Skips `CatalogService/GetActivityFeed` and marks `X-Depot-Shed-Flags` |
| `shed.player_counts` | `bool` | `false` | Skips `CatalogService/GetPlayerCounts` and marks `X-Depot-Shed-Flags` |
| `fault.enrichment_latency_ms` | `int` | `0` | Injects synthetic delay into `GetActivityFeed` and `GetPlayerCounts` during `make drill-flash-sale` |

## Canonical `Makefile` Commands

- `make up`: installs missing local tools into `~/.local/bin`, boots the `k3d` cluster, signs distroless `@sha256` images with an ephemeral Cosign key, reconciles `gitops/clusters/k3d-local` via Flux, runs expand migrations, and seeds the fictional catalog.
- `make down`: deletes the `depotgrid-local` `k3d` cluster and cleans `.local-cluster/`.
- `make compose-up` / `make compose-down`: starts or stops the lightweight Docker Compose dev stack (`< 1 GiB` RAM).
- `make proto`: runs `buf lint`, `buf breaking`, and Connect-RPC code generation.
- `make lint`: executes `scripts/check-file-size.sh` (`<= 500` lines), `cmd/sql-expand-lint`, `golangci-lint`, frontend `eslint` and `tsc`, `tofu validate`, `kustomize build` + `kubeconform`, and `kyverno apply` policy checks.
- `make test`: runs `go test -race` across unit packages and `npm test` (Vitest) in `web/`.
- `make test-integration`: runs PostgreSQL, Redis, NATS, and MinIO integration tests, the `004` v1/v2 concurrent schema compatibility test, and the 12 MiB `depotctl` delta-patch and DLQ replay suite.
- `make drill-bluegreen`, `make drill-bad-canary`, `make drill-flash-sale`, `make drill-policy-gate`, `make drill-key-and-dlq`: executes the five automated Day-2 operational drills against `k3d`.
