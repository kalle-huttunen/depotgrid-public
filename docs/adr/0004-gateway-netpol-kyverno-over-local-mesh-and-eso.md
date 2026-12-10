# ADR 0004: Envoy Gateway, NetworkPolicy, Cosign, and Kyverno Gates Over Local Service Mesh and ESO

- Status: Accepted
- Date: 2026-12-10
- Related docs: [../architecture.md](../architecture.md), [../cards/gitops-security-and-mesh-boundary.md](../cards/gitops-security-and-mesh-boundary.md), [../runbooks/04-kyverno-supply-chain-gate.md](../runbooks/04-kyverno-supply-chain-gate.md)

## Context

A cloud-native platform needs L7 traffic control, east-west blast-radius containment, verifiable container provenance, policy-as-code admission gates, elastic scaling, and declarative cloud infrastructure. Installing every overlapping CNCF operator simultaneously on a single-node `k3d` cluster introduces Docker-in-Docker kernel fragility and security theater without adding real protection.

## Decision

1. L7 Ingress and Canary Splitting: deploy Envoy Gateway implementing Kubernetes Gateway API (`Gateway`, weighted `HTTPRoute`, `BackendTrafficPolicy` timeouts and rate limits).
2. Elasticity and Quorum: run KEDA (`ScaledObject` triggers on NATS JetStream consumer lag for `depot-service` and request rate for `catalog-pricing`) paired with standard HPAs and `PodDisruptionBudget` manifests.
3. Supply Chain and Admission Control: build distroless non-root containers (`gcr.io/distroless/static-debian12:nonroot`, `UID 65532`, `readOnlyRootFilesystem: true`), generate Syft CycloneDX SBOMs, run Trivy scans, attach SLSA provenance and Sigstore Cosign signatures in CI (and sign with an ephemeral local Cosign key during `make up`), and enforce admission rules via Kyverno `ClusterPolicy` (`verifyImages`, no `:latest`, non-root, read-only rootfs, required probes and memory limits).
4. East-West Zero-Trust Isolation: enforce default-deny Kubernetes `NetworkPolicy` in the `depotgrid` namespace with explicit per-service peer and port allowlists, backed natively by `k3s`.
5. Declarative Cloud IaC: include a clean, `tofu validate`-checked OpenTofu module under `infra/opentofu/` covering cloud VPC, managed Kubernetes, S3+CDN depot storage, and workload IAM roles.

## Deliberate Omissions and Trade-Offs

- Istio / Linkerd service mesh omitted from `k3d-local`: traditional Envoy sidecars add 16+ proxy containers (~1 GiB RAM), while CNI/eBPF netns redirection inside Docker-in-Docker `k3d` breaks across rootless and restricted host kernels. For four internal Go services, Envoy Gateway L7 routing plus default-deny `NetworkPolicy` provides deterministic isolation; in multi-node cloud production where regulatory compliance mandates pod-to-pod mTLS, Istio Ambient (`ztunnel`) layers cleanly below Envoy Gateway without changing app code.
- External Secrets Operator (ESO) omitted from `k3d-local`: running ESO locally without an external cloud KMS or Vault cluster ends up syncing a Kubernetes `Secret` from another local Kubernetes `Secret`. Instead, `make up` generates ephemeral database, MinIO, and signing secrets out-of-band at bootstrap, while `infra/opentofu/` defines the cloud KMS/IAM boundary where ESO attaches in production.
- Crossplane and Karpenter CRDs omitted: shipping unexecuted Crossplane and Karpenter YAML alongside OpenTofu duplicates IaC responsibilities without local testability.

## Consequences and Verification

- Cluster overhead drops by ~1.2 GiB RAM and avoids privileged CNI hooks, keeping `make up` fast and reproducible across Linux workstations.
- `make drill-policy-gate` and CI `kyverno apply` tests prove that unsigned images, `:latest` tags, root containers, and limitless pods are rejected at the Kubernetes API boundary.
