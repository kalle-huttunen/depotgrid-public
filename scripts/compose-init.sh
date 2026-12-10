#!/usr/bin/env bash
# compose-init.sh: wait for Docker Compose services and seed expand migrations + fictional catalog.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
TOOLCHAIN_BIN="$REPO_ROOT/.local-cluster/gomodcache/golang.org/toolchain@v0.0.1-go1.26.12.linux-amd64/bin"
export PATH="$REPO_ROOT/bin:$TOOLCHAIN_BIN:$HOME/.local/go/bin:$HOME/.local/bin:$PATH"
export GOMODCACHE="$REPO_ROOT/.local-cluster/gomodcache"
export GOCACHE="/tmp/depotgrid-gocache"

echo "[compose-init] waiting for PostgreSQL and Go service readiness..."
for port in 8501 8502 8503 8500; do
  for _ in $(seq 1 40); do
    if curl -fsS "http://127.0.0.1:${port}/health/live" >/dev/null 2>&1; then
      break
    fi
    sleep 1
  done
done

cd "$REPO_ROOT"
go run ./cmd/seed
mkdir -p "$REPO_ROOT/bin"
go build -trimpath -o "$REPO_ROOT/bin/depotctl" ./cmd/depotctl
echo "[compose-init] Compose stack seeded and ready at http://127.0.0.1:8500"
