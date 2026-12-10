# DepotGrid

Cloud-native digital game storefront, content-addressed binary distribution depot (`depotctl`), double-entry commerce ledger, and progressive Kubernetes delivery platform. Built to demonstrate how flash-sale traffic isolation, off-cluster binary delta patching, double-entry financial invariants, supply-chain policy gates, and SLO-driven rollbacks operate together as one closed engineering loop.

Status: reference architecture, runnable locally on `k3d` Kubernetes (`make up`) and Docker Compose (`make compose-up`).

## Views

<p>
  <img src="docs/screenshots/storefront-telemetry.png" alt="DepotGrid storefront with Platform Telemetry Bar, OpenFeature Insiders dark launch, and live Hop Inspector drawer" width="100%" />
</p>
<p>
  <img src="docs/screenshots/game-detail-shedding.png" alt="Game detail page demonstrating automatic circuit-breaker load shedding on secondary widgets while core purchase remains healthy" width="49%" />
  <img src="docs/screenshots/checkout-ledger-receipt.png" alt="Idempotent checkout receipt proving zero extra debits on duplicate retry and balanced double-entry PostgreSQL ledger rows" width="49%" />
</p>
<p>
  <img src="docs/screenshots/library-depotctl.png" alt="Owned game depot library displaying asynchronous NATS JetStream license grants, rotated Ed25519 keyring status, and pre-signed depotctl sync commands" width="100%" />
</p>

## Five-Pillar Architecture

<p>
  <img src="docs/diagrams/architecture-and-workflows.svg" alt="DepotGrid five-pillar runtime architecture and closed-loop GitOps and SLO delivery workflow diagram" width="100%" />
</p>

Full design details live in [docs/architecture.md](docs/architecture.md), operational lifecycles in [docs/workflows.md](docs/workflows.md), SLO formulas in [docs/slo-and-observability.md](docs/slo-and-observability.md), trade-off records under [docs/adr/](docs/adr/), subsystem cards under [docs/cards/](docs/cards/), and incident playbooks under [docs/runbooks/](docs/runbooks/):

- Progressive Delivery and Pull-Based GitOps: application source is separated from `gitops/` manifests. Flux reconciles immutable `@sha256` container digests without `kubectl apply` in CI, Argo Rollouts drives Blue/Green preview cutovers (`web-bff`) and Envoy Gateway API weighted Canaries (`commerce-ledger`, `depot-service`), and OpenFeature decouples dark launches and load shedding from pod deployments.
- Cloud-Native Application and Data Patterns: Go services enforce clean `SIGTERM` draining, separated `/health/startup`, `/health/live`, and `/health/ready` probes, `Idempotency-Key` double-entry PostgreSQL checkout ledgers, transactional NATS JetStream outboxes, idempotent consumers with `commerce.order.dlq.v1` poison-pill isolation, and CI-linted expand-and-contract SQL migrations.
- Infrastructure, Networking and Elasticity: `depotctl` slices builds with FastCDC and transfers Zstd-compressed chunks directly against S3-compatible object storage via short-lived pre-signed URLs. Envoy Gateway manages L7 traffic splitting, KEDA scales workers on NATS lag and request rate, `PodDisruptionBudget` rules guard quorum, and `infra/opentofu/` specifies cloud infrastructure.
- Security and Software Supply Chain: distroless `UID 65532` read-only rootfs containers are built with Syft CycloneDX SBOMs, scanned with Trivy, signed with Sigstore Cosign, and enforced at the Kubernetes API boundary by Kyverno alongside default-deny `NetworkPolicy` isolation.
- Observability, SRE and Resilience Verification: unified OpenTelemetry Go instrumentation emits correlated traces, metrics, health state, and `trace_id` JSON logs through OTel Collector to Prometheus, Tempo, and Grafana. Multi-window `14.4x` and `6x` SLO burn-rate gates drive automatic canary rollbacks verified under `k6` load and live pod-disruption drills, surfaced directly in the storefront's Platform Telemetry Bar.

## Operational Drills and Day-2 Runbooks

Every operational playbook under `docs/runbooks/` pairs with a self-resetting verification script in `scenarios/`:

- `make drill-bluegreen` ([01-bluegreen-storefront-cutover.md](docs/runbooks/01-bluegreen-storefront-cutover.md)): commits a Green `web-bff` release into GitOps, awaits Flux pull reconciliation and `:8581` preview smoke checks, verifies atomic `:8580` cutover, and tests sub-second undo to warm Blue pods.
- `make drill-bad-canary` ([02-canary-auto-rollback.md](docs/runbooks/02-canary-auto-rollback.md)): commits a faulty `commerce-ledger` canary via GitOps, drives `k6` checkouts across Envoy Gateway, verifies Prometheus SLO auto-abort at `5%` weight, and asserts zero unbalanced double-entry ledger rows.
- `make drill-flash-sale` ([03-flash-sale-shedding-and-pod-kill.md](docs/runbooks/03-flash-sale-shedding-and-pod-kill.md)): runs a `k6` flash-sale stampede alongside off-cluster `depotctl sync`, injects `250ms` enrichment latency, deletes a live `commerce-ledger` pod mid-traffic, and verifies automatic widget shedding, `100%` checkout availability, and the `2.6 GiB` cluster RAM ceiling.
- `make drill-policy-gate` ([04-kyverno-supply-chain-gate.md](docs/runbooks/04-kyverno-supply-chain-gate.md)): verifies Kyverno admission webhooks reject `:latest` tags, `UID 0` root containers, pods missing resource limits or health probes, and unsigned OCI digests.
- `make drill-key-and-dlq` ([05-key-rotation-and-dlq-replay.md](docs/runbooks/05-key-rotation-and-dlq-replay.md)): rotates Ed25519 manifest signing keys (`k1` grace overlap to `k2` active) during active `depotctl` patching, retires `k1`, and verifies NATS poison-pill isolation into `commerce.order.dlq.v1` plus repaired replay.

## Tech Stack

- Go, Connect-RPC / Protobuf (`buf`), OpenFeature Go SDK, OpenTelemetry Go SDK, FastCDC, Zstd, and Ed25519 on the backend and `depotctl` CLI
- PostgreSQL 16 (`pgx/v5`, deferred double-entry balance trigger, transactional outbox), Redis 7 (`singleflight` stampede coalescing), NATS JetStream, and S3-compatible object storage
- React 19, strict TypeScript, Tailwind CSS, Vite, Vitest, and Playwright on the storefront frontend
- `k3d` Kubernetes, Flux GitOps, Envoy Gateway (Gateway API), Argo Rollouts, KEDA, Kyverno, Sigstore Cosign, Syft, OpenTofu, OTel Collector, Prometheus, Tempo, Grafana, and `k6`

## Quick Start

```bash
# 1. Clone and configure local environment
git clone https://github.com/kalle-huttunen/depotgrid-public
cd depotgrid-public
cp .env.example .env

# 2. Boot single-command local k3d Kubernetes + Flux GitOps platform (~2.5 GiB peak RAM)
make up

# 3. Execute automated Day-2 progressive delivery, chaos, and supply-chain drills
make drill-bluegreen
make drill-bad-canary
make drill-flash-sale
make drill-policy-gate
make drill-key-and-dlq

# 4. Run full offline lint and race-enabled unit test suites, or use fast Docker Compose mode
make lint
make test
make compose-up
```

## Architecture Decision Records

- [0001: Pull-based Flux GitOps and monorepo boundary](docs/adr/0001-pull-gitops-flux-and-monorepo-boundary.md)
- [0002: Blue/Green versus Gateway API Canary and OpenFeature](docs/adr/0002-bluegreen-vs-canary-and-openfeature.md)
- [0003: Expand-and-contract SQL migrations, double-entry outbox, and DLQ](docs/adr/0003-expand-contract-migrations-and-outbox-dlq.md)
- [0004: Envoy Gateway, NetworkPolicy, Cosign, and Kyverno over local mesh and ESO](docs/adr/0004-gateway-netpol-kyverno-over-local-mesh-and-eso.md)
- [0005: Off-cluster FastCDC depot and OTel SLO burn-rate loop](docs/adr/0005-off-cluster-fastcdc-depot-and-otel-burnrate-loop.md)

## Disclaimer

Personal cloud-native reference architecture using fictional game titles, studio names, and simulated payment settlement. This project has no affiliation with Valve Corporation or Steam, and the software is provided without warranty of any kind.

## How it was built

Built with AI coding agents, working to five-pillar architecture specs, ADR trade-offs, subsystem cards, SLO invariants, and code reviews I wrote and approved.

## This repository

This is a snapshot of a private working repository, published without its commit history. Internal planning files are left out.

## Licence

All rights reserved. The code is published for viewing only; see `LICENSE`.
