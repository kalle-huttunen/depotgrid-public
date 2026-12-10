#!/usr/bin/env bash
# local-cosign-sign.sh: generate an ephemeral local Cosign keypair in .local-cluster/
# (never committed to Git), emit a CycloneDX SBOM with Syft, and sign an OCI @sha256 digest.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
export PATH="$REPO_ROOT/bin:$HOME/.local/go/bin:$HOME/.local/bin:$PATH"

CLUSTER_DIR="$REPO_ROOT/.local-cluster"
mkdir -p "$CLUSTER_DIR/sboms"

if [[ ! -f "$CLUSTER_DIR/cosign.key" || ! -f "$CLUSTER_DIR/cosign.pub" ]]; then
  echo "[supply-chain] generating ephemeral local Cosign keypair in .local-cluster/..."
  (
    cd "$CLUSTER_DIR"
    COSIGN_PASSWORD="" cosign generate-key-pair --output-key-prefix cosign >/dev/null 2>&1
  )
fi

if [[ "${1:-}" == "--ensure-key-only" ]]; then
  exit 0
fi

IMAGE_DIGEST_REF="${1:?usage: local-cosign-sign.sh <image@sha256:digest> [service-name]}"
SVC_NAME="${2:-workload}"

echo "[supply-chain] generating CycloneDX SBOM for ${SVC_NAME}..."
syft "$IMAGE_DIGEST_REF" -o "cyclonedx-json=$CLUSTER_DIR/sboms/${SVC_NAME}.cdx.json" >/dev/null 2>&1 || true

echo "[supply-chain] signing ${IMAGE_DIGEST_REF} with ephemeral Cosign key..."
COSIGN_PASSWORD="" cosign sign --yes --allow-insecure-registry --tlog-upload=false \
  --key "$CLUSTER_DIR/cosign.key" "$IMAGE_DIGEST_REF" >/dev/null 2>&1

COSIGN_PASSWORD="" cosign verify --allow-insecure-registry --insecure-ignore-tlog=true \
  --key "$CLUSTER_DIR/cosign.pub" "$IMAGE_DIGEST_REF" >/dev/null
echo "[supply-chain] verified signature on ${IMAGE_DIGEST_REF}"
