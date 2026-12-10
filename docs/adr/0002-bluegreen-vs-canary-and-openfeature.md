# ADR 0002: Workload-Matched Progressive Delivery (Blue/Green vs. Canary) and OpenFeature Decoupling

- Status: Accepted
- Date: 2026-12-10
- Related docs: [../workflows.md](../workflows.md), [../slo-and-observability.md](../slo-and-observability.md), [../runbooks/01-bluegreen-storefront-cutover.md](../runbooks/01-bluegreen-storefront-cutover.md), [../runbooks/02-canary-auto-rollback.md](../runbooks/02-canary-auto-rollback.md)

## Context

Applying a single rollout strategy across every tier of a digital storefront creates avoidable failure modes:

- If the frontend SPA and BFF tier (`web-bff`) rolls out via percentage canary without sticky asset pinning, a browser fetching `index.html` from v2 can hit v1 pods for hashed JS chunks or new BFF JSON fields on subsequent requests, breaking hydration mid-session.
- If write-critical backend tiers (`commerce-ledger` and `depot-service`) cut 100% of live traffic over in one Blue/Green flip, a latent payment-capture regression or subtle query timeout hits 100% of buyers simultaneously instead of being caught on a 5% traffic slice.
- Tying feature visibility directly to pod deployments forces full container rollouts to toggle a dark-launched pricing feature or shed non-critical storefront widgets during a seasonal flash sale.

## Decision

1. Deploy `web-bff` via Argo Rollouts `blueGreen` strategy: provision the Green ReplicaSet behind `web-bff-preview` (`:8581`), gate promotion on an automated `prePromotionAnalysis` smoke-check Kubernetes `Job`, switch `web-bff-live` (`:8580`) atomically once verified, and retain Blue pods warm for `scaleDownDelaySeconds: 300` so `argo rollouts undo` restores Blue in under a second.
2. Deploy `commerce-ledger` and `depot-service` via Argo Rollouts `canary` strategy integrated with Envoy Gateway (Kubernetes Gateway API `HTTPRoute` backend weights `5% -> 25% -> 50% -> 100%`). Gate every step on a Prometheus `AnalysisTemplate` verifying 5xx error ratio `< 0.5%`, checkout p99 latency `< 250 ms`, `commerce_ledger_imbalance_total == 0`, and `commerce_outbox_oldest_unpushed_seconds < 15`.
3. Embed the vendor-neutral OpenFeature Go SDK (`pkg/featureflags`) backed by Redis to separate code deployment from feature release: header-based cohort targeting (`X-Depot-Preview-Group: insiders` for `dark_launch.bundle_pricing`) and automatic/operator load-shedding switches (`shed.recommendations`, `shed.reviews`, `shed.activity_feed`, `shed.player_counts`).

## Deliberate Omissions and Trade-Offs

- Legacy Kubernetes `Ingress` annotations omitted: vendor-specific Nginx/ALB Ingress canary annotations lock traffic-splitting specs to one controller. Kubernetes Gateway API `HTTPRoute` weights work portably across Envoy Gateway and Cilium or cloud gateways.
- External SaaS feature-flag control planes (LaunchDarkly, Split) omitted: OpenFeature's provider abstraction gives full vendor neutrality while keeping `make up` 100% self-contained against in-cluster Redis.

## Consequences and Verification

- `web-bff` temporarily doubles pod memory (~50 MiB extra for two Go replicas) during the 300-second Blue standby window, eliminating mixed-bundle skew and providing instant rollback.
- `make drill-bluegreen` verifies preview isolation, atomic promotion, and sub-second rollback; `make drill-bad-canary` verifies automatic abort at the `5%` step when `PSP_FAILURE_RATIO=0.04` is injected.
