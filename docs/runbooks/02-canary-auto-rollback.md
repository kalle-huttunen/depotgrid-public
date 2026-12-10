# Runbook 02: Commerce Canary SLO Burn-Rate Gate and Automatic Rollback

Paired automated drill: `make drill-bad-canary` (`scenarios/drill-bad-canary.sh`).
Related design docs: [../slo-and-observability.md](../slo-and-observability.md), [../adr/0002-bluegreen-vs-canary-and-openfeature.md](../adr/0002-bluegreen-vs-canary-and-openfeature.md), [../cards/commerce-ledger.md](../cards/commerce-ledger.md).

## Preconditions

- `make up` is healthy and `rollout/commerce-ledger` is `Healthy` at `100%` Stable weight.
- PostgreSQL `commerce_ledger_imbalance_total` counter is `0`.

## SLO and Policy Signals

- Canary `AnalysisTemplate` (`gitops/apps/base/analysis-templates.yaml`) evaluates four Prometheus queries every 15 seconds while Envoy Gateway holds `HTTPRoute` canary weight at `5%`:
  1. Canary checkout error ratio: `sum(rate(commerce_checkout_requests_total{track="canary",status="error"}[1m])) / clamp_min(sum(rate(commerce_checkout_requests_total{track="canary"}[1m])), 1e-9) < 0.005`
  2. Canary checkout p99 latency: `histogram_quantile(0.99, sum by (le) (rate(commerce_checkout_duration_seconds_bucket{track="canary"}[1m]))) < 0.250`
  3. Ledger balance invariant: `sum(commerce_ledger_imbalance_total) == 0`
  4. Outbox lag: `max(commerce_outbox_oldest_unpushed_seconds) < 15`
- Injecting `PSP_FAILURE_RATIO=0.35` (`35%` PSP failure rate isolated to Canary pods, keeping aggregate user impact below `1.8%` while Canary weight is held at `5%`) deterministically drives canary slice error ratio above `0.005` (`0.5%`) within the first 15-second scrape window, tripping the `AnalysisRun` before the 30-day error budget suffers fast-burn exhaustion.

## Automated Platform Response

1. Flux reconciles the `commerce-ledger` canary change from `gitops/`; Argo Rollouts sets Envoy Gateway `HTTPRoute` backend weights to `95%` Stable and `5%` Canary.
2. `scenarios/k6/canary-checkout.k6.js` sends continuous idempotent checkouts across `:8580/api/v1/checkout`.
3. Prometheus records the elevated error ratio on `track="canary"`; Argo `AnalysisRun` transitions to `Failed`.
4. Argo Rollouts marks `rollout/commerce-ledger` as `Degraded` (aborted), restores Envoy Gateway `HTTPRoute` weight to `100%` Stable (`0%` Canary), and terminates Canary pods automatically.

## Operator and Drill Commands

```bash
# Execute the automated bad-canary deployment, k6 traffic, and auto-abort verification
make drill-bad-canary

# Watch Rollout weight steps and AnalysisRun measurements live
kubectl argo rollouts get rollout commerce-ledger -n depotgrid
kubectl get analysisrun -n depotgrid --sort-by=.metadata.creationTimestamp

# Verify zero unbalanced double-entry transactions exist in PostgreSQL
kubectl exec -n depotgrid deploy/postgres -- psql -U depotgrid -d depotgrid -Atc \
  "SELECT COUNT(*) FROM (SELECT transaction_id FROM ledger_entries GROUP BY transaction_id HAVING SUM(debit_cents) <> SUM(credit_cents)) AS bad;"
```

## Recovery Verification

- `HTTPRoute` canary backend weight equals `0` and `100%` of checkouts report `X-Depot-Track: stable` in `hops[]`.
- Unbalanced ledger transaction query returns `0`.

## Post-Drill Reset

- Commit the clean `PSP_FAILURE_RATIO=0.0` manifest back into `gitops/` so Flux clears the `Degraded` rollout status back to `Healthy`.
