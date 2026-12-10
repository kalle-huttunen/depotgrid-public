# Card: Commerce Double-Entry Ledger and Transactional Outbox

## Purpose and Pillar Alignment

Executes financial checkout, `Idempotency-Key` deduplication, deterministic PSP payment capture, balanced double-entry accounting, and atomic NATS JetStream event enqueueing (Pillar 1: Metric-Gated Canary; Pillar 2: Transactional Outbox; Pillar 5: Multi-Window SLO Burn-Rate Gates).

## Owned Files and Interfaces

- Protobuf contracts: `proto/depotgrid/v1/commerce.proto` (`CommerceService`: `Checkout`, `GetOrder`, `GetWalletBalance`, `CreditDemoWallet`) and `proto/depotgrid/v1/events.proto` (`OrderCompletedEvent`)
- Service implementation: `services/commerce-ledger/cmd/server/main.go` and `services/commerce-ledger/internal/{api,app,domain,adapters}/`
- Shared libraries: `pkg/idempotency/` and `pkg/outbox/`
- Canary manifest: `gitops/apps/base/commerce-ledger-rollout.yaml` and `gitops/apps/base/analysis-templates.yaml`

## Data and Invariants

- Tables (`migrations/expand/002_commerce_ledger_outbox.sql`): `accounts`, `orders`, `order_items`, `ledger_entries`, `idempotency_keys`, `outbox_events`.
- Every monetary value uses `BIGINT` `_cents` plus `CHAR(3)` `currency_code`.
- Double-entry balance invariant: every checkout writes one `transaction_id` across `ledger_entries` debiting `buyer_wallet` or `psp_clearing` and crediting `platform_fee` (`12%`) plus `studio_payable` (`88%`). Deferred constraint trigger `trg_ledger_transaction_balanced` aborts the PostgreSQL transaction if `SUM(debit_cents) != SUM(credit_cents)` or `SUM(debit_cents) <= 0`.
- Atomic outbox and short-lived DB lock invariant: wallet checkouts commit `idempotency_keys`, `orders`, `order_items`, `ledger_entries`, and `outbox_events` (`subject = 'commerce.order.completed.v1'`) in one short `FOR UPDATE` PostgreSQL transaction. External PSP checkouts reserve `(account_id, Idempotency-Key)` via autocommit `ReservePool` (30s stale lock reclaim), execute `capturePSP` outside any PostgreSQL transaction so `pgxpool` connections never stall on network I/O, and commit the balanced ledger + outbox in a short transaction (cleaning up via `AbortPool` if PSP capture fails).

## Failure Modes and Drain Behavior

- Concurrent client retries with identical `(account_id, Idempotency-Key)`: completed keys replay the stored receipt verbatim, differing payload hashes (covering region, payment method, items, and `ApplyBundlePreview`) fail with `409 Conflict` (`FailedPrecondition`), and concurrent in-flight keys return `409 Conflict` (`Aborted`) without double PSP capture.
- PSP degradation (`PSP_FAILURE_RATIO=0.04` in `make drill-bad-canary`): transaction rolls back cleanly with zero partial orders or outbox entries, increments `commerce_checkout_requests_total{status="error",track="canary"}`, and trips Argo Rollouts auto-rollback at the `5%` canary step.
- Mid-commit pod termination (`SIGTERM` in `make drill-flash-sale`): `/health/ready` returns `503`, Envoy stops sending new checkouts, in-flight PostgreSQL transactions finish committing, and surviving replicas publish any remaining `outbox_events` rows.

## OTel Telemetry and Hop Headers

- Key metrics: `commerce_checkout_requests_total`, `commerce_checkout_duration_seconds`, `commerce_ledger_imbalance_total` (must equal `0`), `commerce_outbox_oldest_unpushed_seconds` (canary gate `< 15`).
- Propagates W3C `traceparent` into `outbox_events.traceparent` so `depot-service` license-grant spans link directly into the originating checkout trace in Tempo.

## Verification Commands

```bash
go test -race ./services/commerce-ledger/... ./pkg/idempotency/... ./pkg/outbox/...
make drill-bad-canary
```
