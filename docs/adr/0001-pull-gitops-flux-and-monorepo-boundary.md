# ADR 0001: Pull-Based Flux GitOps and Monorepo Manifest Boundary

- Status: Accepted
- Date: 2026-12-10
- Related docs: [../architecture.md](../architecture.md), [../workflows.md](../workflows.md), [../cards/gitops-security-and-mesh-boundary.md](../cards/gitops-security-and-mesh-boundary.md)

## Context

Running `kubectl apply` directly from a CI pipeline requires granting external build runners broad cluster-admin credentials, bypasses in-cluster drift reconciliation, and leaves no auditable Git history of exact cluster state when an emergency rollback happens. A modern Kubernetes platform reconciles state continuously from Git via an in-cluster controller while CI pipelines build immutable `@sha256` container artifacts and propose digest updates to the manifest tree.

At the same time, DepotGrid has two practical constraints as a runnable reference architecture:

1. Reviewers cloning the repository must be able to run `make up` in one command without cloning and coordinating multiple GitHub repositories.
2. The target single-node `k3d` environment must fit comfortably within ~2.1 GiB steady-state RAM alongside Envoy Gateway, Argo Rollouts, KEDA, Kyverno, backing data stores, and the OpenTelemetry/Prometheus/Tempo/Grafana stack.

## Decision

1. Isolate all Kubernetes platform, application, policy, and cluster overlay manifests inside top-level `gitops/` (`gitops/platform/`, `gitops/apps/base/`, `gitops/clusters/k3d-local/`, `gitops/clusters/prod-reference/`), strictly separated from application source (`services/`, `cmd/`, `pkg/`, `web/`).
2. Ban `kubectl apply` inside `.github/workflows/` release pipelines and `scenarios/drill-*.sh` workload promotions. CI builds distroless images by immutable `@sha256` digest and runs `scripts/bump-gitops-digest.sh` to open or commit a manifest update under `gitops/`.
3. Run Flux (`source-controller` and `kustomize-controller`) inside `k3d`. During `make up`, a tiny in-cluster `git-http` pod serves the local GitOps repository so committing a digest bump triggers authentic pull-based reconciliation inside `k3d`.

## Deliberate Omissions and Trade-Offs

- Full Argo CD installation omitted from `k3d-local`: Argo CD (`application-controller`, `repo-server`, `argocd-server`, `dex`, and dedicated Redis) consumes roughly 1.6–1.9 GiB RAM idle. Flux `source-controller` plus `kustomize-controller` delivers identical pull-based Kustomize reconciliation, health waiting, and dependency ordering (`dependsOn` for pre-rollout `expand` migration jobs) in ~110 MiB RAM.
- Separate physical Git repository omitted for the reference build: in a multi-team organization, `gitops/` lives in a dedicated `depotgrid-gitops.git` repository with distinct branch-protection rules so app CI runners lack write permissions to `services/`. Keeping `gitops/` as an isolated top-level directory tree preserves the exact directory boundary and commit mechanics while letting a reviewer run `make up` from a single clone.

## Consequences and Verification

- Every deployment drill (`make drill-bluegreen` and `make drill-bad-canary`) exercises the real Git-commit -> Flux-pull -> Kyverno-admission -> Argo-Rollout path.
- CI verifies that `.github/workflows/*.yml` contains zero `kubectl apply` invocations and validates `gitops/clusters/k3d-local` and `gitops/clusters/prod-reference` with `kustomize build` and `kubeconform`.
