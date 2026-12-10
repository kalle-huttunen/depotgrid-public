# ADR 0005: Off-Cluster FastCDC Binary Depot and Unified OpenTelemetry SLO Burn-Rate Loop

- Status: Accepted
- Date: 2026-12-10
- Related docs: [../slo-and-observability.md](../slo-and-observability.md), [../cards/depot-and-chunking.md](../cards/depot-and-chunking.md), [../cards/sre-drills-and-e2e.md](../cards/sre-drills-and-e2e.md), [../runbooks/03-flash-sale-shedding-and-pod-kill.md](../runbooks/03-flash-sale-shedding-and-pod-kill.md)

## Context

Two operational realities define a Steam-class platform:

1. Multi-gigabyte game downloads and frequent developer patch uploads dwarf API metadata traffic by four orders of magnitude. Streaming binary game files through Kubernetes ingress proxies and Go API pods saturates cluster NICs and starves checkout RPCs, while fixed-offset file chunking forces full re-downloads whenever a patch inserts bytes near the beginning of a packed archive.
2. Observability tools that sit disconnected from release automation require humans to watch dashboards during deployments, whereas noisy CPU alerts miss tail-latency and error-budget regressions until users complain.

## Decision

1. Off-cluster Content-Defined Chunking (`pkg/chunker` + `cmd/depotctl` + `services/depot-service`): slice builds client-side using FastCDC (256 KiB min, 1 MiB avg, 4 MiB max), compress chunks with Zstd, address them by SHA-256, and sign immutable build manifests with Ed25519. `depot-service` deduplicates chunk hashes and returns short-lived pre-signed MinIO/S3 `PUT` and `GET` URLs so all bulk binary bytes flow directly between `depotctl` and object storage/CDN.
2. Unified OpenTelemetry Instrumentation (`pkg/telemetry`): instrument each Go service once to emit OTLP distributed traces, Prometheus metrics, and `log/slog` JSON logs enriched with `trace_id` and `span_id`, routed via OpenTelemetry Collector to Prometheus, Tempo (single-binary trace store), and Grafana, and echoed to the storefront UI via `X-Depot-*` hop headers.
3. Closed-Loop Multi-Window SLO Gates: evaluate Google SRE multi-window burn-rate alerts (`14.4x` 5m/1h fast burn and `6x` 30m/6h slow burn) against 30-day availability and latency error budgets, and bind per-track Prometheus queries directly to Argo Rollouts `AnalysisTemplate` gates so bad releases self-abort under automated `k6` load and pod-disruption drills.

## Deliberate Omissions and Trade-Offs

- Loki and Promtail/Alloy log-shipping daemons omitted from `k3d-local`: every service already writes structured JSON logs carrying `trace_id` to container stdout (inspectable via `kubectl logs` and correlated directly with Tempo traces via `X-Depot-Trace-Id`), saving ~180 MiB RAM locally.
- Privileged Chaos Mesh daemonsets omitted: mounting host `containerd` sockets into privileged chaos pods inside `k3d` adds security and portability hazards. Deterministic `kubectl delete pod` disruptions combined with OpenFeature latency/PSP fault flags and `k6` traffic validate the exact same `SIGTERM` drain, `PodDisruptionBudget`, KEDA scaling, circuit-breaker shedding, and canary rollback paths safely.

## Consequences and Verification

- Localized 4 KiB patches inside a 12 MiB multi-file build transfer `< 15%` of total bytes directly to/from MinIO with zero binary payload bytes traversing Go pods.
- `make drill-bad-canary` and `make drill-flash-sale` prove end-to-end automated detection, widget load shedding, and canary rollback in real time on a reviewer's machine.
