# Card: Content-Addressed Binary Depot, NATS DLQ, and `depotctl`

## Purpose and Pillar Alignment

Grants buyer game entitlements asynchronously from NATS JetStream (isolating poison-pill messages into a dead-letter stream), manages active and grace-window Ed25519 manifest signing keys, deduplicates content-defined FastCDC game chunks, and offloads all binary upload/download bandwidth directly to MinIO/CDN via short-lived pre-signed URLs (Pillar 2: Idempotent Consumers, DLQ & Off-Cluster Depot; Pillar 3: KEDA Queue-Lag Autoscaling).

## Owned Files and Interfaces

- Protobuf contract: `proto/depotgrid/v1/depot.proto` (`DepotService`: `ListEntitlements`, `PrepareUpload`, `PublishBuild`, `GetDownloadPlan`, `ListSigningKeys`, `RotateSigningKey`)
- Service implementation: `services/depot-service/cmd/server/main.go` and `services/depot-service/internal/{api,app,domain,adapters}/`
- Chunking & signing package: `pkg/chunker/{fastcdc.go,compress.go,manifest.go}`
- CLI binary: `cmd/depotctl/{main.go,push.go,sync.go,keygen.go,dlq.go}`

## Data and Invariants

- Tables (`migrations/expand/003_depot_manifests_keys.sql`): `entitlements`, `signing_keys`, `depot_chunks`, `depot_builds`.
- Zero binary bytes through Go pods: `PrepareUpload` accepts chunk metadata (`chunk_sha256`, `compressed_sha256`, byte sizes) and returns pre-signed MinIO `PUT` URLs strictly for hashes absent from `depot_chunks`. `GetDownloadPlan` verifies `(account_id, game_id)` in `entitlements` and returns the signed manifest plus pre-signed MinIO `GET` URLs.
- FastCDC chunking determinism: `pkg/chunker` slices files with content-defined boundaries (min `256 KiB`, avg `1 MiB`, max `4 MiB`) and compresses each chunk with Zstd so a localized 4 KiB binary patch inside a multi-megabyte asset shifts at most one or two chunks (`< 15%` bytes re-transferred).
- Ed25519 keyring lifecycle: `PublishBuild` requires a key in `active` status; `depotctl sync` and `GetDownloadPlan` accept manifests signed by keys in `active` or unexpired `grace` status, and reject `retired` or unknown keys.

## Failure Modes and Drain Behavior

- Duplicate NATS `commerce.order.completed.v1` delivery: `INSERT INTO entitlements ... ON CONFLICT (account_id, game_id) DO NOTHING` acknowledges cleanly without error.
- Poison-pill or malformed order event: after `DEPOT_DLQ_MAX_DELIVER` (`4` attempts, or immediately on terminal schema decode error), consumer `depot-entitlement-grant` publishes the raw message plus `X-Depot-Failure-Reason` to `commerce.order.dlq.v1`, increments `depot_dlq_messages_total`, acknowledges the poison message so valid orders continue flowing, and supports repair/redelivery via `depotctl dlq-replay`.
- Queue spike during flash sale: KEDA `ScaledObject` scales `depot-service` replicas based on NATS JetStream pending consumer lag.

## OTel Telemetry and Hop Headers

- Continues the checkout trace from NATS `traceparent` header to record `depot_entitlement_grant_lag_seconds` (freshness SLO `<= 5.0 s`).
- Emits `depot_dlq_messages_total{subject,reason}` and `depot_chunk_dedup_bytes_saved_total{channel}`.

## Verification Commands

```bash
go test -race ./pkg/chunker/... ./services/depot-service/... ./cmd/depotctl/...
make drill-key-and-dlq
```
