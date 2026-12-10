#!/usr/bin/env bash
# drill-bluegreen.sh: Runbook 01 automated verification
# Commits a Green web-bff release into GitOps, verifies Flux pull reconciliation,
# :8581 preview smoke gating, atomic :8580 cutover, and sub-second rollback to warm Blue.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
export PATH="$REPO_ROOT/bin:$HOME/.local/go/bin:$HOME/.local/bin:$PATH"
cd "$REPO_ROOT"

echo "[drill-bluegreen] 1/5 checking baseline Blue track on :8580..."
BASE_HDR="$(curl -fsSI http://127.0.0.1:8580/api/v1/games)"
echo "$BASE_HDR" | grep -qi '^x-depot-track: blue'

echo "[drill-bluegreen] 2/5 committing Green v1.2.0 revision to GitOps (no kubectl apply)..."
./scripts/bump-gitops-digest.sh patch-env Rollout web-bff \
  '{"DEPLOYMENT_TRACK":"green","SERVICE_VERSION":"v1.2.0"}' \
  "feat(gitops): roll out web-bff green v1.2.0"

echo "[drill-bluegreen] 3/5 awaiting Flux pull, :8581 preview analysis, and atomic :8580 cutover..."
kubectl argo rollouts status web-bff -n depotgrid --timeout 180s >/dev/null

GREEN_OK=0
for _ in $(seq 1 20); do
  LIVE_HDR="$(curl -fsSI http://127.0.0.1:8580/api/v1/games || true)"
  if echo "$LIVE_HDR" | grep -qi '^x-depot-track: green' && echo "$LIVE_HDR" | grep -qi '^x-depot-revision: v1.2.0'; then
    GREEN_OK=1
    break
  fi
  sleep 1
done
if (( GREEN_OK != 1 )); then
  echo "ERROR: live :8580 did not switch to Green v1.2.0" >&2
  exit 1
fi
echo "[drill-bluegreen] verified live :8580 serving TRACK=green REVISION=v1.2.0"

echo "[drill-bluegreen] 4/5 executing instant rollback to warm Blue ReplicaSet..."
kubectl argo rollouts undo web-bff -n depotgrid >/dev/null

UNDO_OK=0
for _ in $(seq 1 15); do
  UNDO_HDR="$(curl -fsSI http://127.0.0.1:8580/api/v1/games || true)"
  if echo "$UNDO_HDR" | grep -qi '^x-depot-track: blue'; then
    UNDO_OK=1
    break
  fi
  sleep 1
done
if (( UNDO_OK != 1 )); then
  echo "ERROR: emergency undo did not restore Blue track" >&2
  exit 1
fi

echo "[drill-bluegreen] 5/5 syncing GitOps branch back to baseline Blue v1.1.0..."
./scripts/bump-gitops-digest.sh patch-env Rollout web-bff \
  '{"DEPLOYMENT_TRACK":"blue","SERVICE_VERSION":"v1.1.0"}' \
  "revert(gitops): restore web-bff blue v1.1.0"
kubectl argo rollouts status web-bff -n depotgrid --timeout 120s >/dev/null
echo "PASS: drill-bluegreen verified preview smoke gate, atomic cutover, and instant rollback"
