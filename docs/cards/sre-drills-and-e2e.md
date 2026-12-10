# Card: SRE Chaos Drills, `k6` Load Profiles, and Playwright E2E Suite

## Purpose and Pillar Alignment

Proves that DepotGrid's documentation claims hold under live traffic and injected faults through five automated `k3d` operational drills, two `k6` load profiles, and a deterministic `1440x980` Playwright end-to-end test and screenshot suite (Pillar 5: Observability, SRE & Resilience Verification).

## Owned Files and Interfaces

- `k6` traffic generators:
  - `scenarios/k6/flash-sale.k6.js` (high-RPS catalog reads + burst checkouts)
  - `scenarios/k6/canary-checkout.k6.js` (steady idempotent checkout stream measuring per-track status and latency)
- Five Day-2 drill scripts:
  - `scenarios/drill-bluegreen.sh` (`make drill-bluegreen` -> [../runbooks/01-bluegreen-storefront-cutover.md](../runbooks/01-bluegreen-storefront-cutover.md))
  - `scenarios/drill-bad-canary.sh` (`make drill-bad-canary` -> [../runbooks/02-canary-auto-rollback.md](../runbooks/02-canary-auto-rollback.md))
  - `scenarios/drill-flash-sale.sh` (`make drill-flash-sale` -> [../runbooks/03-flash-sale-shedding-and-pod-kill.md](../runbooks/03-flash-sale-shedding-and-pod-kill.md))
  - `scenarios/drill-policy-gate.sh` (`make drill-policy-gate` -> [../runbooks/04-kyverno-supply-chain-gate.md](../runbooks/04-kyverno-supply-chain-gate.md))
  - `scenarios/drill-key-and-dlq.sh` (`make drill-key-and-dlq` -> [../runbooks/05-key-rotation-and-dlq-replay.md](../runbooks/05-key-rotation-and-dlq-replay.md))
- Browser E2E and screenshot generator:
  - `web/playwright.config.ts`
  - `web/e2e/storefront.spec.ts`
  - `docs/screenshots/{storefront-telemetry.png,game-detail-shedding.png,checkout-ledger-receipt.png,library-depotctl.png}`

## Data and Invariants

- Every drill script is idempotent and self-resetting: it verifies cluster readiness first, executes the fault or release via GitOps / CLI, asserts concrete machine-verifiable invariants (HTTP headers, Argo `Rollout` phase, Prometheus counters, PostgreSQL ledger balance `SUM(debit_cents) = SUM(credit_cents)`, or `depotctl sync` exit `0`), and restores baseline cluster state before exiting.
- Publication hygiene on screenshots: all four PNGs are generated deterministically at `1440x980` viewport against the fictional eight-game indie seed, optimized below `800 KiB` per image (staying well below the `2 MiB` binary check ceiling).

## Failure Modes and Drain Behavior

- Any drill assertion failure prints the failing Prometheus query, Rollout condition, or pod log excerpt carrying `trace_id` and exits non-zero (`set -euo pipefail`) so silent skips cannot masquerade as passes.
- Peak memory guard: `scenarios/drill-flash-sale.sh` samples container memory during the `k6` stampede and fails if aggregate cluster Docker RAM exceeds `2.6 GiB`.

## OTel Telemetry and Hop Headers

- `k6` requests send custom `X-Depot-Scenario` tags and record `X-Depot-Track`, `X-Depot-Revision`, `X-Depot-Shed-Flags`, and `X-Depot-Trace-Id` distributions in drill summaries.

## Verification Commands

```bash
make drill-bluegreen
make drill-bad-canary
make drill-flash-sale
make drill-policy-gate
make drill-key-and-dlq
cd web && npx playwright test
```
