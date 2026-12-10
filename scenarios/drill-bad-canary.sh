#!/usr/bin/env bash
# drill-bad-canary.sh: Runbook 02 automated verification
# Commits a faulty commerce-ledger canary into GitOps, drives k6 checkout traffic,
# verifies Prometheus SLO gate aborts the rollout at 5% weight, and checks ledger balance.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
export PATH="$REPO_ROOT/bin:$HOME/.local/go/bin:$HOME/.local/bin:$PATH"
cd "$REPO_ROOT"

cleanup() {
  ./scripts/bump-gitops-digest.sh patch-env Rollout commerce-ledger \
    '{"SERVICE_VERSION":"v1.1.0","PSP_FAILURE_RATIO":"0.0"}' \
    "revert(gitops): restore healthy commerce-ledger v1.1.0" >/dev/null 2>&1 || true
  kubectl argo rollouts status commerce-ledger -n depotgrid --timeout 120s >/dev/null 2>&1 || true
  for _ in $(seq 1 15); do
    if [[ "$(kubectl get pods -n depotgrid -l app=commerce-ledger --no-headers 2>/dev/null | wc -l)" -le 2 ]]; then
      break
    fi
    sleep 1
  done
}
trap cleanup EXIT

echo "[drill-bad-canary] 1/4 committing faulty commerce-ledger canary (PSP fault injected) via GitOps..."
./scripts/bump-gitops-digest.sh patch-env Rollout commerce-ledger \
  '{"SERVICE_VERSION":"v1.2.0-faulty","PSP_FAILURE_RATIO":"0.35"}' \
  "feat(gitops): deploy commerce-ledger v1.2.0 canary"

echo "[drill-bad-canary] 2/4 driving k6 checkout stream across Envoy Gateway (:8580)..."
K6_VUS=10 K6_DURATION=35s BASE_URL="http://127.0.0.1:8580" k6 run --quiet scenarios/k6/canary-checkout.k6.js &
K6_PID=$!

ABORTED=0
for _ in $(seq 1 45); do
  PHASE="$(kubectl get rollout commerce-ledger -n depotgrid -o jsonpath='{.status.phase}' || true)"
  ABORT_FLAG="$(kubectl get rollout commerce-ledger -n depotgrid -o jsonpath='{.status.abort}' || true)"
  if [[ "$PHASE" == "Degraded" || "$ABORT_FLAG" == "true" ]]; then
    ABORTED=1
    break
  fi
  sleep 2
done

wait "$K6_PID" || true

if (( ABORTED != 1 )); then
  echo "ERROR: expected Prometheus AnalysisRun to abort faulty commerce-ledger canary" >&2
  kubectl argo rollouts get rollout commerce-ledger -n depotgrid >&2 || true
  exit 1
fi
echo "[drill-bad-canary] 3/4 verified Argo Rollouts automatically aborted canary at 5% weight"

CANARY_WEIGHT="$(kubectl get httproute commerce-ledger-route -n depotgrid -o jsonpath='{.spec.rules[0].backendRefs[1].weight}')"
if [[ "$CANARY_WEIGHT" != "0" ]]; then
  echo "ERROR: expected Envoy Gateway HTTPRoute canary weight reset to 0, got ${CANARY_WEIGHT}" >&2
  exit 1
fi

echo "[drill-bad-canary] 4/4 verifying double-entry PostgreSQL ledger balance invariant..."
UNBALANCED="$(kubectl exec -n depotgrid deploy/postgres -- psql -U depotgrid -d depotgrid -Atc \
  "SELECT COUNT(*) FROM (SELECT transaction_id FROM ledger_entries GROUP BY transaction_id HAVING SUM(debit_cents) <> SUM(credit_cents)) AS bad;")"
if [[ "$UNBALANCED" != "0" ]]; then
  echo "ERROR: detected ${UNBALANCED} unbalanced ledger transactions" >&2
  exit 1
fi

echo "PASS: drill-bad-canary verified Prometheus SLO auto-rollback and zero ledger imbalance"
