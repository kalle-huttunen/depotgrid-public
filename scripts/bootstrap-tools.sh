#!/usr/bin/env bash
# bootstrap-tools.sh: install pinned user-space CLI binaries into ./bin
# with SHA-256 or Go sumdb verification. Requires zero root privileges.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
TOOLS_DIR="${TOOLS_DIR:-$REPO_ROOT/bin}"
CACHE_DIR="${REPO_ROOT}/.local-cluster/tool-downloads"
export PATH="$TOOLS_DIR:$HOME/.local/go/bin:$HOME/.local/bin:$PATH"
export GOMODCACHE="${GOMODCACHE:-$REPO_ROOT/.local-cluster/gomodcache}"
export GOCACHE="${GOCACHE:-/tmp/depotgrid-gocache}"

mkdir -p "$TOOLS_DIR" "$CACHE_DIR" "$GOMODCACHE"

fetch_and_check_sha256() {
  local url="$1"
  local dest="$2"
  local expected_sha="$3"
  curl -fsSL "$url" -o "$dest"
  echo "${expected_sha}  ${dest}" | sha256sum -c - >/dev/null
}

install_kubectl() {
  [[ -x "$TOOLS_DIR/kubectl" ]] && return 0
  local ver="v1.31.3"
  local sha
  sha="$(curl -fsSL "https://dl.k8s.io/release/${ver}/bin/linux/amd64/kubectl.sha256")"
  fetch_and_check_sha256 "https://dl.k8s.io/release/${ver}/bin/linux/amd64/kubectl" "$TOOLS_DIR/kubectl" "$sha"
  chmod +x "$TOOLS_DIR/kubectl"
}

install_from_github_checksums() {
  local bin_name="$1"
  local archive_url="$2"
  local checksums_url="$3"
  local archive_file="$4"
  local extract_member="$5"
  [[ -x "$TOOLS_DIR/$bin_name" ]] && return 0

  local tmpdir
  tmpdir="$(mktemp -d)"
  curl -fsSL "$archive_url" -o "$tmpdir/$archive_file"
  curl -fsSL "$checksums_url" -o "$tmpdir/checksums.txt"
  python3 - "$tmpdir/checksums.txt" "$archive_file" "$tmpdir/$archive_file" <<'PY'
import hashlib, pathlib, re, sys
checksums_text = pathlib.Path(sys.argv[1]).read_text()
target_name = sys.argv[2]
actual_sha = hashlib.sha256(pathlib.Path(sys.argv[3]).read_bytes()).hexdigest().lower()
expected = None
for line in checksums_text.splitlines():
    if target_name not in line:
        continue
    m = re.search(r"\b([0-9a-fA-F]{64})\b", line)
    if m and (line.strip().endswith(target_name) or f"/{target_name})" in line or f"({target_name})" in line or f"/{target_name}" in line):
        expected = m.group(1).lower()
        break
if not expected:
    raise SystemExit(f"checksum entry not found for {target_name}")
if actual_sha != expected:
    raise SystemExit(f"sha256 mismatch for {target_name}: expected {expected}, got {actual_sha}")
PY
  case "$archive_file" in
    *.tar.gz|*.tgz)
      tar -xzf "$tmpdir/$archive_file" -C "$tmpdir"
      cp "$tmpdir/$extract_member" "$TOOLS_DIR/$bin_name"
      ;;
    *.zip)
      python3 -c "import zipfile, sys; zipfile.ZipFile(sys.argv[1]).extractall(sys.argv[2])" "$tmpdir/$archive_file" "$tmpdir"
      cp "$tmpdir/$extract_member" "$TOOLS_DIR/$bin_name"
      ;;
    *)
      cp "$tmpdir/$archive_file" "$TOOLS_DIR/$bin_name"
      ;;
  esac
  chmod +x "$TOOLS_DIR/$bin_name"
  rm -rf "$tmpdir"
}

echo "[bootstrap] verifying Go toolchain..."
go version

echo "[bootstrap] installing Go protobuf/connect plugins and linters via sum.golang.org..."
if [[ ! -x "$TOOLS_DIR/protoc-gen-go" ]]; then
  GOBIN="$TOOLS_DIR" go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.4
fi
if [[ ! -x "$TOOLS_DIR/protoc-gen-connect-go" ]]; then
  GOBIN="$TOOLS_DIR" go install connectrpc.com/connect/cmd/protoc-gen-connect-go@v1.18.1
fi

echo "[bootstrap] installing buf, golangci-lint, kubeconform, cosign, syft, tofu, k6..."
install_from_github_checksums "buf" \
  "https://github.com/bufbuild/buf/releases/download/v1.47.2/buf-Linux-x86_64" \
  "https://github.com/bufbuild/buf/releases/download/v1.47.2/sha256.txt" \
  "buf-Linux-x86_64" "buf-Linux-x86_64"

if [[ -x "$TOOLS_DIR/golangci-lint" ]] && ! "$TOOLS_DIR/golangci-lint" --version 2>/dev/null | grep -q "2.16.0"; then
  rm -f "$TOOLS_DIR/golangci-lint"
fi
install_from_github_checksums "golangci-lint" \
  "https://github.com/golangci/golangci-lint/releases/download/v2.16.0/golangci-lint-2.16.0-linux-amd64.tar.gz" \
  "https://github.com/golangci/golangci-lint/releases/download/v2.16.0/golangci-lint-2.16.0-checksums.txt" \
  "golangci-lint-2.16.0-linux-amd64.tar.gz" "golangci-lint-2.16.0-linux-amd64/golangci-lint"

install_from_github_checksums "kubeconform" \
  "https://github.com/yannh/kubeconform/releases/download/v0.6.7/kubeconform-linux-amd64.tar.gz" \
  "https://github.com/yannh/kubeconform/releases/download/v0.6.7/CHECKSUMS" \
  "kubeconform-linux-amd64.tar.gz" "kubeconform"

install_from_github_checksums "cosign" \
  "https://github.com/sigstore/cosign/releases/download/v2.4.1/cosign-linux-amd64" \
  "https://github.com/sigstore/cosign/releases/download/v2.4.1/cosign_checksums.txt" \
  "cosign-linux-amd64" "cosign-linux-amd64"

install_from_github_checksums "syft" \
  "https://github.com/anchore/syft/releases/download/v1.18.1/syft_1.18.1_linux_amd64.tar.gz" \
  "https://github.com/anchore/syft/releases/download/v1.18.1/syft_1.18.1_checksums.txt" \
  "syft_1.18.1_linux_amd64.tar.gz" "syft"

install_from_github_checksums "tofu" \
  "https://github.com/opentofu/opentofu/releases/download/v1.8.7/tofu_1.8.7_linux_amd64.zip" \
  "https://github.com/opentofu/opentofu/releases/download/v1.8.7/tofu_1.8.7_SHA256SUMS" \
  "tofu_1.8.7_linux_amd64.zip" "tofu"

install_from_github_checksums "k6" \
  "https://github.com/grafana/k6/releases/download/v0.55.2/k6-v0.55.2-linux-amd64.tar.gz" \
  "https://github.com/grafana/k6/releases/download/v0.55.2/k6-v0.55.2-checksums.txt" \
  "k6-v0.55.2-linux-amd64.tar.gz" "k6-v0.55.2-linux-amd64/k6"

echo "[bootstrap] installing kubectl, k3d, flux, kubectl-argo-rollouts, kyverno..."
install_kubectl

install_from_github_checksums "k3d" \
  "https://github.com/k3d-io/k3d/releases/download/v5.7.5/k3d-linux-amd64" \
  "https://github.com/k3d-io/k3d/releases/download/v5.7.5/checksums.txt" \
  "k3d-linux-amd64" "k3d-linux-amd64"

install_from_github_checksums "flux" \
  "https://github.com/fluxcd/flux2/releases/download/v2.4.0/flux_2.4.0_linux_amd64.tar.gz" \
  "https://github.com/fluxcd/flux2/releases/download/v2.4.0/flux_2.4.0_checksums.txt" \
  "flux_2.4.0_linux_amd64.tar.gz" "flux"

install_from_github_checksums "kubectl-argo-rollouts" \
  "https://github.com/argoproj/argo-rollouts/releases/download/v1.7.2/kubectl-argo-rollouts-linux-amd64" \
  "https://github.com/argoproj/argo-rollouts/releases/download/v1.7.2/argo-rollouts-checksums.txt" \
  "kubectl-argo-rollouts-linux-amd64" "kubectl-argo-rollouts-linux-amd64"

install_from_github_checksums "kyverno" \
  "https://github.com/kyverno/kyverno/releases/download/v1.13.0/kyverno-cli_v1.13.0_linux_x86_64.tar.gz" \
  "https://github.com/kyverno/kyverno/releases/download/v1.13.0/checksums.txt" \
  "kyverno-cli_v1.13.0_linux_x86_64.tar.gz" "kyverno"

echo "[bootstrap] all CLI binaries verified and ready in $TOOLS_DIR"
