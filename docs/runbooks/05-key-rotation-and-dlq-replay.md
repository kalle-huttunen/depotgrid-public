# Runbook 05: Zero-Drop Ed25519 Signing Key Rotation and NATS DLQ Replay

Paired automated drill: `make drill-key-and-dlq` (`scenarios/drill-key-and-dlq.sh`).
Related design docs: [../workflows.md](../workflows.md), [../adr/0003-expand-contract-migrations-and-outbox-dlq.md](../adr/0003-expand-contract-migrations-and-outbox-dlq.md), [../cards/depot-and-chunking.md](../cards/depot-and-chunking.md).

## Preconditions

- `make up` is healthy with baseline Ed25519 key `k1` in `active` status and at least one game build signed by `k1` in `depot_builds`.
- NATS JetStream streams `COMMERCE_ORDERS` (`commerce.order.completed.v1`) and `COMMERCE_DLQ` (`commerce.order.dlq.v1`) exist.

## SLO and Policy Signals

- Entitlement Freshness SLI (`depot_entitlement_grant_lag_seconds`): `99.9%` of valid orders grant licenses within `<= 5.0 s`, even when a poison-pill message precedes them on `commerce.order.completed.v1`.
- Poison-pill isolation increments `depot_dlq_messages_total{subject="commerce.order.completed.v1"}` without stalling consumer `depot-entitlement-grant`.
- Keyring states in `signing_keys`: active signing uses the sole `active` key (`k2`), verification trusts `active` (`k2`) plus unexpired `grace` (`k1`), and `retired` keys fail verification immediately.

## Automated Platform Response

1. Calling `DepotService/RotateSigningKey` promotes new Ed25519 key `k2` to `active` and transitions `k1` to `grace` (`grace_until = now() + 24h`).
2. Active `depotctl sync` sessions downloading the existing `k1`-signed build complete SHA-256 and Ed25519 verification cleanly, while newly pushed patch builds require `k2`.
3. Once `k1` transitions from `grace` to `retired`, `depot-service` and `depotctl` reject any manifest signed solely by `k1`.
4. On the NATS bus, publishing a malformed/poison-pill order payload triggers terminal decode failure (or reaches `DEPOT_DLQ_MAX_DELIVER=4`), moves the message with `X-Depot-Failure-Reason` to `commerce.order.dlq.v1`, and allows subsequent valid orders to grant licenses immediately.

## Operator and Drill Commands

```bash
# Execute the automated Ed25519 key rotation + poison-pill DLQ isolation & replay drill
make drill-key-and-dlq

# List Ed25519 manifest signing keys and expiration timestamps
./bin/depotctl keygen --list --rpc-url http://127.0.0.1:8580

# Inspect and replay repaired messages from commerce.order.dlq.v1
./bin/depotctl dlq-replay --inspect --nats-url nats://127.0.0.1:8522
./bin/depotctl dlq-replay --msg-id <original-msg-uuid> --fix-payload ./repaired.json
```

## Recovery Verification

- In-flight `k1` download during `grace` exits `0`; post-retirement `k1` verification exits non-zero; `k2` build delta-patch sync exits `0`.
- Valid order published immediately behind the poison pill grants its `entitlements` row in `< 2 s`, and replaying the repaired DLQ event grants the recovered entitlement idempotently with `COMMERCE_DLQ` pending count returning to `0`.

## Post-Drill Reset

- `scenarios/drill-key-and-dlq.sh` leaves the active build signed by current `active` key `k2` and verifies zero pending messages remain in `commerce.order.dlq.v1`.
