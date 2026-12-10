#!/usr/bin/env bash
# check-file-size.sh: enforce the 500-line ceiling (target ~250 lines)
# on non-test, non-generated Go and TypeScript source files.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

HARD_LIMIT=500

# Greenfield repository: keep this list permanently empty.
GRANDFATHERED=()

is_grandfathered() {
  local rel="$1"
  local entry
  for entry in "${GRANDFATHERED[@]}"; do
    if [[ "$rel" == "$entry" ]]; then
      return 0
    fi
  done
  return 1
}

SCAN_DIRS=()
for candidate in services cmd pkg web/src; do
  if [[ -d "$REPO_ROOT/$candidate" ]]; then
    SCAN_DIRS+=("$REPO_ROOT/$candidate")
  fi
done

if (( ${#SCAN_DIRS[@]} == 0 )); then
  echo "OK: no source directories created yet (hard limit ${HARD_LIMIT} lines)"
  exit 0
fi

VIOLATIONS=""
while IFS= read -r file; do
  rel="${file#"$REPO_ROOT/"}"
  case "$rel" in
    *_test.go|*.test.ts|*.test.tsx|*.spec.ts|*.spec.tsx) continue ;;
    gen/*|*/gen/*|web/src/generated/*|migrations/*) continue ;;
  esac

  lines=$(wc -l < "$file")
  if (( lines > HARD_LIMIT )); then
    if is_grandfathered "$rel"; then
      continue
    fi
    VIOLATIONS+="${rel} (${lines} lines)"$'\n'
  fi
done < <(find "${SCAN_DIRS[@]}" -type f \( -name '*.go' -o -name '*.ts' -o -name '*.tsx' \) | sort)

if [[ -n "$VIOLATIONS" ]]; then
  echo "ERROR: files exceed ${HARD_LIMIT}-line ceiling (target ~250 lines):" >&2
  printf "%s" "$VIOLATIONS" >&2
  exit 1
fi

echo "OK: all non-test source files are within ${HARD_LIMIT} lines"
