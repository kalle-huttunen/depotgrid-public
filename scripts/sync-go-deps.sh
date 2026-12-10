#!/usr/bin/env bash
# sync-go-deps.sh: ensure CLI tools and Go module dependencies are cached in workspace.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
export PATH="$REPO_ROOT/bin:$HOME/.local/go/bin:$HOME/.local/bin:$PATH"
export GOMODCACHE="$REPO_ROOT/.local-cluster/gomodcache"
export GOCACHE="/tmp/depotgrid-gocache"

"$SCRIPT_DIR/bootstrap-tools.sh"
cd "$REPO_ROOT"
go mod tidy
