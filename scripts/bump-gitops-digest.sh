#!/usr/bin/env bash
# bump-gitops-digest.sh: commit immutable @sha256 image digests or workload env overlays
# into the GitOps staging repository and sync into the in-cluster Flux git-server.
# Zero imperative "kubectl apply" calls are ever made against application workloads.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
export PATH="$REPO_ROOT/bin:$HOME/.local/go/bin:$HOME/.local/bin:$PATH"

STAGING_DIR="$REPO_ROOT/.local-cluster/gitops-staging"
BARE_DIR="$REPO_ROOT/.local-cluster/depotgrid.git"

init_staging_repo() {
  if [[ ! -d "$STAGING_DIR/.git" ]]; then
    mkdir -p "$STAGING_DIR"
    git -C "$STAGING_DIR" init -b main >/dev/null
    git -C "$STAGING_DIR" config user.name "DepotGrid GitOps Bot"
    git -C "$STAGING_DIR" config user.email "gitops-bot@example.invalid"
  fi
  if [[ ! -d "$STAGING_DIR/gitops" ]]; then
    cp -a "$REPO_ROOT/gitops" "$STAGING_DIR/"
    git -C "$STAGING_DIR" add gitops
    git -C "$STAGING_DIR" commit -m "chore(gitops): initialize gitops tree" >/dev/null
  fi
}

push_to_cluster_git() {
  rm -rf "$BARE_DIR"
  git clone --bare "$STAGING_DIR" "$BARE_DIR" >/dev/null 2>&1
  git --git-dir="$BARE_DIR" update-server-info

  local pod
  pod="$(kubectl get pod -n flux-system -l app=git-server -o jsonpath='{.items[0].metadata.name}')"
  kubectl exec -n flux-system "$pod" -- sh -c "rm -rf /srv/git/depotgrid.git && mkdir -p /srv/git"
  kubectl cp "$BARE_DIR" "flux-system/${pod}:/srv/git/depotgrid.git"
  kubectl exec -n flux-system "$pod" -- ls /srv/git/depotgrid.git/HEAD >/dev/null

  flux reconcile source git depotgrid -n flux-system >/dev/null 2>&1 || true
  flux reconcile kustomization depotgrid-apps -n flux-system >/dev/null 2>&1 || true
}

CMD="${1:-}"
init_staging_repo

case "$CMD" in
  set-digest)
    SVC="${2:?service name required}"
    DIGEST="${3:?sha256 digest required}"
    NO_PUSH="${4:-}"
    python3 - "$STAGING_DIR/gitops/clusters/k3d-local/kustomization.yaml" "$SVC" "$DIGEST" <<'PY'
import pathlib, re, sys
p = pathlib.Path(sys.argv[1])
svc = sys.argv[2]
digest = sys.argv[3]
text = p.read_text()
pattern = rf"(name:\s+localhost:8550/depotgrid/{re.escape(svc)}\s*\n\s*digest:\s*)sha256:[0-9a-fA-F]+"
updated, n = re.subn(pattern, rf"\g<1>{digest}", text)
if n != 1:
    raise SystemExit(f"failed to update digest for {svc} in {p}")
p.write_text(updated)
PY
    if [[ -n "$(git -C "$STAGING_DIR" status --porcelain)" ]]; then
      git -C "$STAGING_DIR" add gitops
      git -C "$STAGING_DIR" commit -m "chore(gitops): bump ${SVC} to ${DIGEST}" >/dev/null
    fi
    if [[ "$NO_PUSH" != "--stage-only" ]]; then
      push_to_cluster_git
    fi
    ;;

  patch-env)
    KIND="${2:?Rollout or Deployment}"
    NAME="${3:?workload name}"
    ENV_JSON="${4:?JSON map of env var overrides}"
    MSG="${5:-chore(gitops): update workload env}"
    python3 - "$STAGING_DIR/gitops/apps/base" "$KIND" "$NAME" "$ENV_JSON" <<'PY'
import json, pathlib, re, sys
base = pathlib.Path(sys.argv[1])
target_name = sys.argv[3]
overrides = json.loads(sys.argv[4])
candidates = {
    "web-bff": base / "web-bff-rollout.yaml",
    "commerce-ledger": base / "commerce-ledger-rollout.yaml",
    "depot-service": base / "depot-service-rollout.yaml",
    "catalog-pricing": base / "catalog-pricing.yaml",
}
fp = candidates[target_name]
text = fp.read_text()
for k, v in overrides.items():
    pat = rf"(- name:\s+{re.escape(k)}\s*\n\s*value:\s*)[^\n]+"
    if re.search(pat, text):
        text = re.sub(pat, rf'\g<1>"{v}"', text, count=1)
fp.write_text(text)
PY
    if [[ -n "$(git -C "$STAGING_DIR" status --porcelain)" ]]; then
      git -C "$STAGING_DIR" add gitops
      git -C "$STAGING_DIR" commit -m "$MSG" >/dev/null
    fi
    push_to_cluster_git
    ;;

  sync)
    push_to_cluster_git
    ;;

  *)
    echo "Usage: bump-gitops-digest.sh <set-digest|patch-env|sync> ..." >&2
    exit 2
    ;;
esac
