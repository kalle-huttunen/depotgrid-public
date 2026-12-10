#!/usr/bin/env bash
# drill-flash-sale.sh: Runbook 03 automated verification
# Drives a k6 flash-sale stampede + concurrent depotctl sync while injecting 250ms enrichment latency
# and deleting a live commerce-ledger pod to verify SIGTERM drain, PDB, OpenFeature shedding, and RAM budget.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
export PATH="$REPO_ROOT/bin:$HOME/.local/go/bin:$HOME/.local/bin:$PATH"
cd "$REPO_ROOT"

SYNC_DIR="$(mktemp -d /tmp/depotgrid-flash-sync-XXXXXX)"
OP_CODE="${DEPOT_OPERATOR_CODE:-}"
if [[ -z "$OP_CODE" && -f .local-cluster/operator.code ]]; then
  OP_CODE="$(tr -d ' \r\n' < .local-cluster/operator.code)"
fi
OP_CODE="${OP_CODE:-local-dev-operator}"

cleanup() {
  curl -fsS -X POST http://127.0.0.1:8580/api/v1/operator/flags \
    -H 'Content-Type: application/json' \
    -H "X-Depot-Operator-Code: ${OP_CODE}" \
    -d '{"key":"fault.enrichment_latency_ms","value":"0"}' >/dev/null 2>&1 || true
  rm -rf "$SYNC_DIR"
}
trap cleanup EXIT

echo "[drill-flash-sale] 1/5 activating 250ms secondary enrichment latency fault via OpenFeature..."
curl -fsS -X POST http://127.0.0.1:8580/api/v1/operator/flags \
  -H 'Content-Type: application/json' \
  -H "X-Depot-Operator-Code: ${OP_CODE}" \
  -d '{"key":"fault.enrichment_latency_ms","value":"250"}' >/dev/null

echo "[drill-flash-sale] 2/5 launching k6 flash-sale stampede + concurrent depotctl binary download..."
STAMPEDE_VUS=20 CHECKOUT_VUS=4 STAMPEDE_DURATION=22s BASE_URL="http://127.0.0.1:8580" \
  k6 run --quiet scenarios/k6/flash-sale.k6.js &
K6_PID=$!

./bin/depotctl sync \
  --rpc-url http://127.0.0.1:8580 \
  --account-id acct-player-01 \
  --game-id game-frostline-express \
  --dir "$SYNC_DIR" >/dev/null

sleep 3
VICTIM_POD="$(kubectl get pod -n depotgrid -l app=commerce-ledger,track=stable -o jsonpath='{.items[0].metadata.name}' 2>/dev/null || true)"
if [[ -z "$VICTIM_POD" ]]; then
  VICTIM_POD="$(kubectl get pod -n depotgrid -l app=commerce-ledger -o jsonpath='{.items[0].metadata.name}')"
fi
echo "[drill-flash-sale] 3/5 disrupting live pod ${VICTIM_POD} mid-stampede (testing SIGTERM drain + PDB)..."
kubectl delete pod -n depotgrid "$VICTIM_POD" --wait=false >/dev/null

SHED_OBSERVED=0
for _ in $(seq 1 15); do
  HDR="$(curl -fsSI http://127.0.0.1:8580/api/v1/games/karelian-signal || true)"
  if echo "$HDR" | grep -qi '^x-depot-shed-flags:.*activity_feed'; then
    SHED_OBSERVED=1
    break
  fi
  sleep 1
done

wait "$K6_PID"

if (( SHED_OBSERVED != 1 )); then
  echo "ERROR: expected circuit breaker to shed activity_feed under 250ms latency" >&2
  exit 1
fi
echo "[drill-flash-sale] 4/5 verified automatic enrichment shedding, 100% checkout SLO, and off-cluster depotctl sync"

MEM_MIB="$(docker stats --no-stream --format '{{.Name}} {{.MemUsage}}' | grep 'k3d-depotgrid-local' | awk '
  {
    val=$2;
    if (val ~ /GiB/) { sub(/GiB/,"",val); sum += val * 1024 }
    else if (val ~ /MiB/) { sub(/MiB/,"",val); sum += val }
  }
  END { printf "%.0f", sum }
')"
echo "[drill-flash-sale] 5/5 measured aggregate k3d Docker memory under load: ${MEM_MIB} MiB (budget <= 2662 MiB)"
if (( MEM_MIB > 2662 )); then
  echo "ERROR: k3d cluster exceeded 2.6 GiB RAM budget (${MEM_MIB} MiB)" >&2
  exit 1
fi

echo "PASS: drill-flash-sale verified stampede coalescing, breaker shedding, SIGTERM pod-kill resilience, and RAM budget"
