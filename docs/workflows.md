# Operational and Delivery Workflows

DepotGrid eliminates imperative cluster mutations (`kubectl apply` in CI) in favor of pull-based GitOps reconciliation, automated progressive delivery gates, non-destructive database transitions, and zero-drop credential rotation.

## 1. Pull-Based GitOps and Supply-Chain Release Loop

Application code (`services/`, `cmd/`, `pkg/`, `web/`) and cluster state (`gitops/`) change in two decoupled steps:

```mermaid
flowchart LR
  Commit["1. App Commit / PR"] --> CI["2. CI Gates (500-line, sql-expand-lint, buf, go test -race)"]
  CI --> Sign["3. Distroless @sha256 + Syft SBOM + Trivy + Cosign Sign"]
  Sign --> Bump["4. bump-gitops-digest.sh -> gitops/clusters/env/"]
  Bump --> Flux["5. Flux Pull Reconciliation (Git Smart HTTP)"]
  Flux --> Kyverno["6. Kyverno Enforce (Cosign Verify, UID 65532, Read-Only Rootfs)"]
  Kyverno --> Rollout["7. Argo Rollouts (Blue/Green :8581 or Canary 5%->100%)"]
  Rollout --> Prom["8. Prometheus 14.4x SLO Burn-Rate AnalysisRun"]
  Prom -->|"Pass"| Live["100% Live Cutover + OpenFeature Cohort Release"]
  Prom -->|"Breach"| Abort["Automatic Abort -> HTTPRoute 100% Stable in <15s"]
```

```mermaid
sequenceDiagram
  participant Git as GitOps Repo (gitops/)
  participant Flux as Flux Controllers
  participant Kyv as Kyverno Admission
  participant Argo as Argo Rollouts
  participant Envoy as Envoy Gateway (:8580/:8581)
  participant Prom as Prometheus (:8590)

  Git->>Flux: Pull new @sha256 Rollout commit
  Flux->>Kyv: Server-Side Apply PodTemplate
  Kyv-->>Flux: Verify Cosign sig, UID 65532, probes, limits
  alt web-bff (Blue/Green)
    Argo->>Envoy: Boot Green pods on :8581 preview
    Argo->>Envoy: Run web-bff-preview-smoke AnalysisRun
    Argo->>Envoy: Switch :8580 atomically to Green (keep Blue warm 300s)
  else commerce-ledger / depot-service (Canary)
    Argo->>Envoy: Set HTTPRoute weights 95% Stable / 5% Canary
    loop Every 15s during Canary pause
      Argo->>Prom: Query 5xx ratio, p99, ledger imbalance, outbox lag
    end
    alt All 4 SLIs within budget
      Argo->>Envoy: Advance 25% -> 50% -> 100% Stable
    else Any SLI breaches threshold
      Argo->>Envoy: Abort & reset HTTPRoute to 100% Stable / 0% Canary
    end
  end
```

In local `make up` (`k3d`), `infra/k3d/git-server.yaml` serves the local GitOps repository over HTTP inside the cluster, and `scripts/local-cosign-sign.sh` signs built digests with an ephemeral keypair stored in gitignored `.local-cluster/` so Flux, Kyverno, Envoy Gateway, and Argo Rollouts execute the exact production workflow locally.

## 2. Storefront Blue/Green Cutover (`web-bff`)

Frontend bundles and BFF aggregation endpoints fail if a browser session hits mixed SPA asset versions across consecutive requests. `web-bff` uses Argo Rollouts `blueGreen` strategy:

1. Flux applies the updated `web-bff` `Rollout` digest. Argo Rollouts keeps `web-bff-live` (`:8580`) pointed at the Blue ReplicaSet (`X-Depot-Track: blue`) and boots the Green ReplicaSet behind `web-bff-preview` (`:8581`, `X-Depot-Track: green`).
2. Before promotion (`autoPromotionEnabled: false` until analysis succeeds), Argo launches a `prePromotionAnalysis` Kubernetes `Job` that runs headless smoke requests against `web-bff-preview` (`:8581/health/ready`, catalog payload integrity, and SPA asset hashes).
3. When the smoke `Job` exits `0`, Argo switches `web-bff-live` selector atomically to Green. Live `:8580` traffic moves to Green in one endpoint update.
4. Blue pods remain running for `scaleDownDelaySeconds: 300`. If post-cutover telemetry degrades, `kubectl argo rollouts undo web-bff -n depotgrid` flips `web-bff-live` back to Blue in under a second without waiting for container startup.
5. When `scaleDownDelaySeconds` expires, Blue pods receive `SIGTERM`, flip `/health/ready` to `503`, pause 2 seconds for Envoy endpoint removal, drain active requests, and exit cleanly.

Executable verification: `make drill-bluegreen` ([runbooks/01-bluegreen-storefront-cutover.md](runbooks/01-bluegreen-storefront-cutover.md)).

## 3. Metric-Gated Gateway API Canary (`commerce-ledger` and `depot-service`)

Stateful backend services shift traffic progressively using Envoy Gateway (`Gateway` + weighted `HTTPRoute`) and Argo Rollouts `canary` steps (`5% -> pause 30s -> 25% -> pause 30s -> 50% -> pause 30s -> 100%`):

1. At `5%` canary weight, Envoy Gateway routes 1 in 20 RPCs to the Canary ReplicaSet (`X-Depot-Track: canary`) while 95% remain on Stable (`X-Depot-Track: stable`).
2. Argo runs an `AnalysisRun` querying Prometheus every 15 seconds across four continuous gates defined in [docs/slo-and-observability.md](slo-and-observability.md):
   - Checkout / RPC 5xx error ratio `< 0.005` (`0.5%`, below the `14.4x` multi-window fast-burn ceiling)
   - Checkout p99 latency `< 0.250` seconds (`250 ms`)
   - `commerce_ledger_imbalance_total == 0`
   - `commerce_outbox_oldest_unpushed_seconds < 15`
3. Any failed measurement aborts the `Rollout` immediately, resets the `HTTPRoute` canary weight to `0%`, and scales down the faulty Canary ReplicaSet without operator action.

Executable verification: `make drill-bad-canary` ([runbooks/02-canary-auto-rollback.md](runbooks/02-canary-auto-rollback.md)).

## 4. Decoupled Feature Release and Load Shedding (OpenFeature)

Pod deployments are decoupled from user-visible feature activation through `pkg/featureflags` (OpenFeature Go SDK backed by Redis with sub-second local caching):

- Dark launches: `dark_launch.bundle_pricing` stays `false` globally while returning `true` when the evaluation context includes `preview_group == "insiders"` (populated from request header `X-Depot-Preview-Group: insiders` or the UI Ops Bar toggle).
- Flash-sale load shedding: four circuit breakers (`shed.recommendations`, `shed.reviews`, `shed.activity_feed`, `shed.player_counts`) trip automatically when upstream enrichment p95 latency exceeds `120 ms` or error ratio exceeds `2%`, or manually via OpenFeature override. `web-bff` short-circuits tripped widgets immediately, sets `X-Depot-Shed-Flags`, and preserves full capacity for catalog reads, checkouts, and `depotctl` downloads.

Executable verification: `make drill-flash-sale` ([runbooks/03-flash-sale-shedding-and-pod-kill.md](runbooks/03-flash-sale-shedding-and-pod-kill.md)).

## 5. Stateful Expand-and-Contract PostgreSQL Migrations

During both Blue/Green preview overlap and Canary traffic splitting, **v1 and v2 pods read and write the same PostgreSQL 16 database concurrently**. Schema changes therefore execute across two separate pull requests and four phases:

```mermaid
flowchart LR
  Lint["1. CI Guard (sql-expand-lint + 0 SELECT * + buf breaking)"] --> Expand["2. PR A: Apply migrations/expand/004 (Additive Tier Table + Sync Trigger)"]
  Expand --> Coexist["3. Progressive Rollout (v1 Legacy + v2 Dual-Write Coexist on PG 16)"]
  Coexist --> Drain["4. Full Cutover & v1 ReplicaSet Drained to 0"]
  Drain --> Contract["5. PR B: Apply migrations/contract/004 (Drop Legacy Column)"]
```

## 6. NATS JetStream Outbox, Idempotent Fulfillment, and DLQ Replay

```mermaid
flowchart LR
  Tx["PostgreSQL Single Tx (orders + balanced ledger_entries + idempotency_keys + outbox_events)"] --> Poller["Outbox Poller (FOR UPDATE SKIP LOCKED)"]
  Poller -->|"Nats-Msg-Id dedup"| Orders["JetStream: commerce.order.completed.v1"]
  Orders --> Consumer["depot-service Consumer (depot-entitlement-grant)"]
  Consumer -->|"Valid event"| Grant["INSERT entitlements ON CONFLICT DO NOTHING"]
  Consumer -->|"Corrupt or MaxDeliver(4)"| DLQ["JetStream: commerce.order.dlq.v1"]
  DLQ -->|"depotctl dlq-replay --fix-payload"| Orders
```

1. `commerce-ledger` writes `orders`, balanced `ledger_entries`, `idempotency_keys`, and `outbox_events` in one PostgreSQL commit.
2. The outbox poller publishes unpublished rows to NATS JetStream subject `commerce.order.completed.v1` with `Nats-Msg-Id: <outbox_event_uuid>` so broker retries deduplicate cleanly.
3. `depot-service` consumer `depot-entitlement-grant` inserts into `entitlements` using `ON CONFLICT (account_id, game_id) DO NOTHING`.
4. Transient DB errors retry with exponential backoff up to `MaxDeliver: 4`. Unparseable payloads or messages reaching `MaxDeliver` are forwarded to `commerce.order.dlq.v1` with failure headers (`X-Depot-Failure-Reason`, `X-Depot-Original-Msg-Id`), incrementing `depot_dlq_messages_total` without stalling subsequent orders.
5. Operators inspect and replay repaired payloads via `depotctl dlq-replay`.

## 7. Zero-Drop Ed25519 Signing Key Rotation

Game build manifests are signed with Ed25519 keys tracked in `signing_keys`:

1. `RotateSigningKey` generates or registers new key `k2` as `active` and transitions existing key `k1` from `active` to `grace` (`grace_until = now() + 24h`).
2. New `depotctl push` builds require `k2`, while `depotctl sync` clients and `depot-service` continue trusting manifests signed by either `k2` (`active`) or `k1` (`grace`) so in-flight player downloads complete without interruption.
3. Once active sessions drain and old manifests are re-signed or superseded, retiring `k1` (`status = 'retired'`) rejects any further verification against `k1`.

Executable verification: `make drill-key-and-dlq` ([runbooks/05-key-rotation-and-dlq-replay.md](runbooks/05-key-rotation-and-dlq-replay.md)).
