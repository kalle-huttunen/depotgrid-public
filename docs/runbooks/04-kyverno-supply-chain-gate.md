# Runbook 04: Kyverno Policy-as-Code and Cosign Supply-Chain Admission Gate

Paired automated drill: `make drill-policy-gate` (`scenarios/drill-policy-gate.sh`).
Related design docs: [../adr/0004-gateway-netpol-kyverno-over-local-mesh-and-eso.md](../adr/0004-gateway-netpol-kyverno-over-local-mesh-and-eso.md), [../cards/gitops-security-and-mesh-boundary.md](../cards/gitops-security-and-mesh-boundary.md).

## Preconditions

- `make up` is running with Kyverno `ClusterPolicy` manifests active in `Enforce` mode (`kubectl get cpol` lists all five policies `Ready=True`).
- `.local-cluster/cosign.pub` is loaded into `kyverno-local-cosign.yaml` inside `k3d-local`.

## SLO and Policy Signals

- Five `ClusterPolicy` rules guard `depotgrid` namespace workloads at the Kubernetes API boundary:
  1. `verify-depotgrid-cosign-signatures`
  2. `disallow-latest-and-mutable-tags`
  3. `require-nonroot-distroless-posture`
  4. `require-readonly-rootfs`
  5. `require-probes-and-resource-limits`
- Blocked admission attempts increment `kyverno_policy_results_total{policy_validation_mode="enforce",rule_result="fail"}` and emit Kubernetes `PolicyViolation` events.

## Automated Platform Response

1. Whenever Flux (or a dry-run admission test) submits a `Pod`, `Deployment`, `Job`, or Argo `Rollout` to the Kubernetes API server, Kyverno's validating webhook intercepts the request before etcd persistence.
2. Kyverno verifies the OCI Cosign signature attachment in the registry against the configured public key (or Sigstore OIDC identity in `prod-reference`) and evaluates security context, digest pinning, probes, and CPU/memory limits.
3. Any violation rejects the admission request immediately with HTTP `400 Bad Request` naming the exact failing policy rule, leaving running production replicas untouched.

## Operator and Drill Commands

```bash
# Execute the automated four-case non-compliant admission rejection drill
make drill-policy-gate

# Run offline CI policy validation against all gitops manifests
kyverno apply gitops/platform/kyverno-policies.yaml --resource gitops/clusters/prod-reference/

# List active ClusterPolicies and recent admission violation events
kubectl get clusterpolicy
kubectl get events -n depotgrid --field-selector reason=PolicyViolation
```

## Recovery Verification

- All four non-compliant test workloads (unsigned `@sha256` digest, `:latest` tag, `runAsUser: 0`, and missing memory limits / probes) are rejected by the API server, while a properly signed distroless `UID 65532` manifest passes `--dry-run=server`.

## Post-Drill Reset

- Rejected admission attempts never persist to etcd, so zero cleanup pods remain after `make drill-policy-gate` completes.
