# ADR 0003: Expand-and-Contract SQL Migrations, Double-Entry Transactional Outbox, and NATS DLQ

- Status: Accepted
- Date: 2026-12-10
- Related docs: [../architecture.md](../architecture.md), [../cards/schema-migrations.md](../cards/schema-migrations.md), [../cards/commerce-ledger.md](../cards/commerce-ledger.md), [../runbooks/05-key-rotation-and-dlq-replay.md](../runbooks/05-key-rotation-and-dlq-replay.md)

## Context

Progressive Kubernetes rollouts fail in stateful systems unless database schemas and asynchronous messaging handle version overlap and partial crashes:

- During a Blue/Green preview test or a 5% Canary rollout, v1 and v2 pods execute against the same PostgreSQL 16 database. A migration that drops or renames a column (or narrows its data type) breaks v1 immediately; likewise, a Go v1 query written with `SELECT *` fails positional `pgx` scanning as soon as v2's migration appends a column.
- During checkout, publishing an `OrderCompleted` message directly to NATS inside the HTTP handler risks losing the license grant if the pod dies after PostgreSQL commits and before NATS acknowledges, or granting an unpaid license if NATS publishes before PostgreSQL rolls back.
- In asynchronous fulfillment, a single malformed or poison-pill message on an ordered queue will block all subsequent buyer license grants if retried indefinitely without dead-letter isolation.

## Decision

1. Split SQL migrations into `migrations/expand/` (additive changes run prior to app rollout) and `migrations/contract/` (legacy cleanup run in a separate PR after v1 pod count reaches zero). Enforce both rules in CI via `cmd/sql-expand-lint`, which rejects destructive DDL inside `migrations/expand/` and bans `SELECT *` across `services/**/*.go`.
2. Record money strictly as `BIGINT` minor units (`_cents`) in double-entry `ledger_entries` guarded by deferred PostgreSQL constraint trigger `trg_ledger_transaction_balanced` (`SUM(debit_cents) = SUM(credit_cents)`), committed atomically in the same transaction as `orders`, `idempotency_keys`, and `outbox_events`.
3. Publish `outbox_events` asynchronously to NATS JetStream subject `commerce.order.completed.v1` using `Nats-Msg-Id: <outbox_uuid>` deduplication. Configure `depot-service` consumer `depot-entitlement-grant` with idempotent `ON CONFLICT (account_id, game_id) DO NOTHING` upserts, bounded exponential retry (`MaxDeliver: 4`), automatic dead-letter routing to `commerce.order.dlq.v1`, and operator recovery via `depotctl dlq-replay`.

## Deliberate Omissions and Trade-Offs

- Distributed two-phase commit (XA) and heavy JVM Kafka/ZooKeeper clusters omitted: PostgreSQL transactional outbox plus NATS JetStream (~35 MiB RAM) provides at-least-once durable delivery and broker-side message-ID deduplication at a fraction of Kafka's operational footprint.
- ORM auto-migration hooks omitted: implicit startup auto-migrations mix DDL locks with pod scale-out events; schema jobs run explicitly as Flux-ordered pre-rollout tasks.

## Consequences and Verification

- Schema changes require two PRs (`expand` + dual-compatible code first, `contract` cleanup second), trading minor PR ceremony for zero-downtime rollout safety.
- Verified by the `004_regional_price_tiers` concurrent v1/v2 integration test, concurrent duplicate `Idempotency-Key` race tests, crash-before-publish outbox tests, and `make drill-key-and-dlq`.
