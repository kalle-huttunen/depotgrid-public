# Card: Pull-Based Flux GitOps, Gateway API, Supply Chain, and Zero-Trust Boundary

## Purpose and Pillar Alignment

Unifies declarative cluster bootstrap, pull-based Flux reconciliation, Envoy Gateway L7 traffic control, KEDA autoscaling, distroless Cosign supply-chain verification, Kyverno policy-as-code admission gates, default-deny `NetworkPolicy`, and OpenTofu cloud reference IaC within a ~2.1 GiB local `k3d` RAM budget (Pillars 1, 3, 4, and 5).

## Owned Files and Interfaces

- Container build and digest tooling: `Dockerfile`, `scripts/{k3d-up.sh,local-cosign-sign.sh,bump-gitops-digest.sh}`
- Local and cloud IaC: `infra/k3d/{k3d-config.yaml,git-server.yaml}` and `infra/opentofu/{versions.tf,variables.tf,main.tf,outputs.tf}`
- Platform controllers (`gitops/platform/`): `flux-sync.yaml`, `envoy-gateway.yaml`, `argo-rollouts.yaml`, `keda.yaml`, `kyverno-policies.yaml`, `observability-stack.yaml`, `prometheus-slo-rules.yaml`
- Application workloads (`gitops/apps/base/`): `namespace.yaml`, `backing-stores.yaml`, `catalog-pricing.yaml`, `commerce-ledger-rollout.yaml`, `depot-service-rollout.yaml`, `web-bff-rollout.yaml`, `analysis-templates.yaml`, `gateway-routes.yaml`, `network-policies.yaml`, `keda-pdb.yaml`
- Cluster overlays (`gitops/clusters/`): `k3d-local/{kustomization.yaml,resource-caps.yaml,kyverno-local-cosign.yaml}` and `prod-reference/{kustomization.yaml,kyverno-sigstore-keyless.yaml,topology-hpa.yaml}`
- CI workflows: `.github/workflows/{ci.yml,gitops-release.yml}`

## Data and Invariants

- Zero imperative `kubectl apply` in CI or release drills: workload updates land solely by committing `@sha256` digest or config bumps into `gitops/` via `scripts/bump-gitops-digest.sh` for Flux to pull.
- Five Kyverno `ClusterPolicy` rules run in `Enforce` admission mode:
  1. `verify-depotgrid-cosign-signatures`: verifies container `@sha256` digests against the ephemeral local Cosign public key (`k3d-local`) or Sigstore OIDC keyless identity (`prod-reference`).
  2. `disallow-latest-and-mutable-tags`: requires `@sha256:` image digests on all `depotgrid` namespace workloads.
  3. `require-nonroot-distroless-posture`: enforces `runAsNonRoot: true`, `runAsUser: 65532`, `allowPrivilegeEscalation: false`, and `capabilities.drop: ["ALL"]`.
  4. `require-readonly-rootfs`: enforces `readOnlyRootFilesystem: true`.
  5. `require-probes-and-resource-limits`: enforces CPU/memory `requests` and `limits` plus `livenessProbe` and `readinessProbe`.
- Default-deny east-west networking: `network-policies.yaml` drops all ingress and egress in `depotgrid` by default and opens strictly required peer edges (`envoy-gateway -> web-bff/depot-service`, `web-bff -> catalog/commerce/depot/redis`, `commerce-ledger -> postgres/nats/catalog`, `depot-service -> postgres/nats/minio`, services -> `otel-collector`).

## Failure Modes and Drain Behavior

- Non-compliant workload committed to `gitops/`: Flux attempts reconciliation, Kyverno rejects admission at the Kubernetes API server, live pods remain healthy on the prior revision, and `kyverno_policy_results_total{rule_result="fail"}` increments (`make drill-policy-gate`).
- Pod disruption under load: `PodDisruptionBudget` (`minAvailable: 1`) prevents voluntary eviction from dropping service quorum while KEDA scales `depot-service` on NATS JetStream lag and `catalog-pricing` on request rate.

## OTel Telemetry and Hop Headers

- Envoy Gateway injects/propagates W3C `traceparent` headers at cluster ingress and exports proxy request metrics to Prometheus.

## Verification Commands

```bash
make lint
make up
make drill-policy-gate
```
