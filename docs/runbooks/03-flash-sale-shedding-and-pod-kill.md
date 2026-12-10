# Runbook 03: Flash-Sale Stampede, OpenFeature Shedding, KEDA Scale-Out, and Pod-Kill Drain

Paired automated drill: `make drill-flash-sale` (`scenarios/drill-flash-sale.sh` + `scenarios/k6/flash-sale.k6.js`).
Related design docs: [../workflows.md](../workflows.md), [../slo-and-observability.md](../slo-and-observability.md), [../cards/catalog-and-shedding.md](../cards/catalog-and-shedding.md), [../cards/web-bff-and-telemetry.md](../cards/web-bff-and-telemetry.md).

## Preconditions

- `make up` is healthy with fictional flash-sale seed data loaded and at least one published build in MinIO for `depotctl sync`.
- Aggregate `k3d` Docker memory sits near ~2.1 GiB steady state.

## SLO and Policy Signals

- `bff_singleflight_coalesced_requests_total` rises sharply as concurrent catalog reads coalesce onto single upstream RPCs.
- Setting OpenFeature `fault.enrichment_latency_ms=250` pushes `GetActivityFeed` and `GetPlayerCounts` p95 past `BREAKER_LATENCY_P95_MS` (`120 ms`), flipping `bff_circuit_breaker_state{widget=~"activity_feed|player_counts"}` to `1` and populating `X-Depot-Shed-Flags: activity_feed,player_counts`.
- KEDA `ScaledObject` targets scale `catalog-pricing` on request rate and `depot-service` on NATS JetStream pending consumer lag while `PodDisruptionBudget` (`minAvailable: 1`) guards availability.

## Automated Platform Response

1. `web-bff` trips the degraded circuit breakers for `activity_feed` and `player_counts`, skipping those upstream RPCs immediately so `GET /api/v1/games/{slug}` latency drops back under `30 ms`.
2. Storefront UI Telemetry Bar illuminates `[TRIPPED activity]` and `[TRIPPED players]` and renders calm degraded slot banners without affecting `[Buy Now]`.
3. When `drill-flash-sale.sh` deletes one active `commerce-ledger` pod mid-stampede, the terminating pod flips `/health/ready` to `503`, pauses `2000 ms` (`DRAIN_PRE_WAIT_MS`) for Envoy endpoint removal, commits in-flight PostgreSQL ledger transactions cleanly, and exits `0`.
4. Parallel `depotctl sync` processes continue fetching Zstd FastCDC chunks directly from MinIO pre-signed URLs without competing for Go pod bandwidth.

## Operator and Drill Commands

```bash
# Run the full flash-sale k6 stampede + enrichment fault + live pod-kill drill
make drill-flash-sale

# Inspect KEDA ScaledObjects, HPA replica counts, and PDB status
kubectl get scaledobject,hpa,pdb -n depotgrid

# Manually force or clear an OpenFeature load-shedding switch in Redis if needed
kubectl exec -n depotgrid deploy/redis -- redis-cli HSET openfeature:flags shed.activity_feed true
kubectl exec -n depotgrid deploy/redis -- redis-cli HSET openfeature:flags shed.activity_feed false
```

## Recovery Verification

- `k6` checkout success ratio equals `100%` (zero lost orders or `5xx` errors across the pod kill) and `depotctl sync` exits `0` with verified SHA-256 digests.
- Once `fault.enrichment_latency_ms` resets to `0`, `bff_circuit_breaker_state` returns to `0` (`X-Depot-Shed-Flags: none`) and aggregate Docker RAM remains `< 2.6 GiB`.

## Post-Drill Reset

- `scenarios/drill-flash-sale.sh` resets `fault.enrichment_latency_ms=0` and `shed.*=false` in Redis and waits for KEDA cooldown back to baseline replica counts.
