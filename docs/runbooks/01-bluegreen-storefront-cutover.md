# Runbook 01: Storefront Blue/Green Preview Cutover and Instant Undo

Paired automated drill: `make drill-bluegreen` (`scenarios/drill-bluegreen.sh`).
Related design docs: [../workflows.md](../workflows.md), [../adr/0002-bluegreen-vs-canary-and-openfeature.md](../adr/0002-bluegreen-vs-canary-and-openfeature.md), [../cards/web-bff-and-telemetry.md](../cards/web-bff-and-telemetry.md).

## Preconditions

- `make up` has converged on `k3d` (`kubectl get kustomizations -A` shows `Ready=True`).
- `http://127.0.0.1:8580/health/ready` returns `200` with `X-Depot-Track: blue`.
- Ephemeral local Cosign signing key exists in `.local-cluster/` so Kyverno admits newly signed `web-bff` digests.

## SLO and Policy Signals

- Argo Rollout phase: `kubectl argo rollouts status web-bff -n depotgrid` transitions `Healthy -> Paused (PrePromotionAnalysis) -> Healthy`.
- Storefront Read SLI (`GET /api/v1/games*`): HTTP `< 500` ratio remains `>= 99.95%` and p95 latency `<= 120 ms` across the atomic `:8580` selector switch.
- Browser Telemetry Bar and response headers switch cleanly from `X-Depot-Track: blue` to `X-Depot-Track: green` with zero mixed SPA asset 404s.

## Automated Platform Response

1. Committing a new Cosign-signed `web-bff` `@sha256` digest into `gitops/clusters/k3d-local/` triggers Flux `source-controller` and `kustomize-controller`.
2. Kyverno verifies the Cosign image signature, non-root `UID 65532`, read-only rootfs, probes, and memory limits before admitting the Green ReplicaSet.
3. Argo Rollouts points `web-bff-preview` (`:8581`) at Green while `web-bff-live` (`:8580`) stays on Blue, then launches the `prePromotionAnalysis` smoke `Job` against `web-bff-preview`.
4. When the smoke `Job` exits `0`, Argo switches `web-bff-live` to Green atomically and holds Blue warm for `scaleDownDelaySeconds: 300`.

## Operator and Drill Commands

```bash
# Execute the automated end-to-end Blue/Green cutover and rollback drill
make drill-bluegreen

# Inspect live Blue/Green ReplicaSets and preview analysis status manually
kubectl argo rollouts get rollout web-bff -n depotgrid

# Verify preview listener (:8581) versus live listener (:8580) headers
curl -sI http://127.0.0.1:8581/api/v1/games | grep -i '^x-depot-'
curl -sI http://127.0.0.1:8580/api/v1/games | grep -i '^x-depot-'

# Trigger sub-second emergency rollback to warm Blue ReplicaSet
kubectl argo rollouts undo web-bff -n depotgrid
```

## Recovery Verification

- `curl -sI http://127.0.0.1:8580/api/v1/games` reports `X-Depot-Track: blue` within one second of `undo`.
- Prometheus `sum(rate(depotgrid_rpc_requests_total{service="web-bff",code=~"5.."}[5m]))` equals `0`.

## Post-Drill Reset

- `scenarios/drill-bluegreen.sh` commits the baseline `web-bff` digest back to the local GitOps branch and waits for Flux and Argo Rollouts to report `Healthy`.
