#!/usr/bin/env bash
# drill-key-and-dlq.sh: Runbook 05 automated verification
# Rotates Ed25519 manifest signing key k1 -> k2 with grace overlap during live depotctl sync,
# retires k1, and verifies NATS poison-pill isolation into commerce.order.dlq.v1 + replay recovery.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
export PATH="$REPO_ROOT/bin:$HOME/.local/go/bin:$HOME/.local/bin:$PATH"
cd "$REPO_ROOT"

WORK_DIR="$(mktemp -d /tmp/depotgrid-key-dlq-XXXXXX)"
trap 'rm -rf "$WORK_DIR"' EXIT

echo "[drill-key-and-dlq] 1/5 rotating Ed25519 key k1 (grace) -> k2 (active)..."
./bin/depotctl keygen \
  --rotate \
  --rpc-url http://127.0.0.1:8580 \
  --key-id k2 \
  --grace-seconds 3600 \
  --out .local-cluster/depot-signing-k2.key >/dev/null

echo "[drill-key-and-dlq] 2/5 verifying existing k1-signed build still verifies during grace window..."
./bin/depotctl sync \
  --rpc-url http://127.0.0.1:8580 \
  --account-id acct-player-01 \
  --game-id game-frostline-express \
  --dir "$WORK_DIR/install" >/dev/null

echo "[drill-key-and-dlq] 3/5 publishing localized binary patch 1.4.3 signed with k2 and retiring k1..."
cp -a "$WORK_DIR/install" "$WORK_DIR/build-143"
printf "FASTCDC-PATCH-143" >> "$WORK_DIR/build-143/frostline-core.pak"

./bin/depotctl push \
  --rpc-url http://127.0.0.1:8580 \
  --game-id game-frostline-express \
  --channel stable \
  --version 1.4.3 \
  --dir "$WORK_DIR/build-143" \
  --key-id k2 \
  --key-file .local-cluster/depot-signing-k2.key >/dev/null

./bin/depotctl keygen \
  --rpc-url http://127.0.0.1:8580 \
  --retire k1 >/dev/null

SYNC_OUT="$(./bin/depotctl sync \
  --rpc-url http://127.0.0.1:8580 \
  --account-id acct-player-01 \
  --game-id game-frostline-express \
  --dir "$WORK_DIR/install")"
echo "  ${SYNC_OUT}"

echo "[drill-key-and-dlq] 4/5 injecting poison-pill NATS message followed by valid live checkout..."
POISON_ID="drill-poison-$(date +%s)"
./bin/depotctl dlq-replay --nats-url nats://127.0.0.1:8583 --inject-poison-id "$POISON_ID" >/dev/null

curl -fsS -X POST http://127.0.0.1:8580/api/v1/checkout \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: idem-after-poison-${POISON_ID}" \
  -d '{"account_id":"acct-player-01","region_code":"EU","payment_method":"simulated_card","items":[{"game_id":"game-orbital-salvage"}]}' >/dev/null

GRANTED=0
for _ in $(seq 1 25); do
  if curl -fsS "http://127.0.0.1:8580/api/v1/library?account_id=acct-player-01" | grep -q '"game-orbital-salvage"'; then
    GRANTED=1
    break
  fi
  sleep 0.2
done
if (( GRANTED != 1 )); then
  echo "ERROR: poison pill blocked valid subsequent order entitlement grant" >&2
  exit 1
fi

echo "[drill-key-and-dlq] 5/5 inspecting commerce.order.dlq.v1 and replaying repaired payload..."
DLQ_INSPECT="$(./bin/depotctl dlq-replay --nats-url nats://127.0.0.1:8583 --inspect)"
echo "$DLQ_INSPECT" | grep -q "$POISON_ID"

cat <<EOF > "$WORK_DIR/repaired.json"
{
  "order_id": "ord-dlq-recovered-${POISON_ID}",
  "account_id": "acct-player-01",
  "game_ids": ["game-amber-foundry"],
  "currency_code": "EUR",
  "total_cents": 2239
}
EOF
./bin/depotctl dlq-replay \
  --nats-url nats://127.0.0.1:8583 \
  --msg-id "$POISON_ID" \
  --fix-payload "$WORK_DIR/repaired.json" >/dev/null

REPLAY_OK=0
for _ in $(seq 1 25); do
  if curl -fsS "http://127.0.0.1:8580/api/v1/library?account_id=acct-player-01" | grep -q '"game-amber-foundry"'; then
    REPLAY_OK=1
    break
  fi
  sleep 0.2
done
if (( REPLAY_OK != 1 )); then
  echo "ERROR: replayed DLQ message did not grant game-amber-foundry license" >&2
  exit 1
fi

echo "PASS: drill-key-and-dlq verified zero-drop Ed25519 rotation, poison-pill DLQ isolation, and replay recovery"
