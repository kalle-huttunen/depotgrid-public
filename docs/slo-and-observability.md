# Service Level Objectives and Unified Observability

DepotGrid instruments every Go service once with the OpenTelemetry Go SDK (`pkg/telemetry`) so distributed traces, Prometheus metrics, structured `trace_id` JSON logs, and browser `X-Depot-*` hop headers correlate across every request and asynchronous NATS event.

## Unified OpenTelemetry Pipeline

```text
[Go Services: web-bff, catalog-pricing, commerce-ledger, depot-service]
   |-- OTLP gRPC traces (W3C traceparent over HTTP + Connect-RPC + NATS headers)
   |-- OTLP / Prometheus metrics
   +-- stdout structured JSON (log/slog with trace_id, span_id, service.version, deployment.track)
          |
          v
   [OpenTelemetry Collector (gitops/platform/observability-stack.yaml)]
      |                                   |
      |-- metrics (remote_write/scrape) -> [Prometheus :8590] --> [Argo Rollouts AnalysisTemplate]
      +-- spans (OTLP) ------------------> [Tempo :3200]
                                                 |
                                                 v
                                          [Grafana :8591] (correlated Prometheus <-> Tempo exemplars)
```

Loki and log-shipping daemons are omitted from local `k3d` ([docs/adr/0005-off-cluster-fastcdc-depot-and-otel-burnrate-loop.md](adr/0005-off-cluster-fastcdc-depot-and-otel-burnrate-loop.md)) to save ~180 MiB RAM; `trace_id` appears in every JSON log line on stdout, in Tempo spans, and in the storefront UI's `X-Depot-Trace-Id` response header.

## Service Level Objectives (30-Day Rolling Window)

| Service Path | SLI Definition | SLO Target | 30-Day Error Budget |
|---|---|---|---|
| Storefront Catalog Reads (`GET /api/v1/games*`) | Share of requests returning HTTP `< 500` in `<= 120 ms` | `99.95%` | `0.05%` (`21.6 min` downtime equivalent) |
| Checkout Availability (`CommerceService/Checkout`) | Share of non-client-error (`4xx`) checkouts completing without `5xx` / internal failure | `99.90%` | `0.10%` (`43.2 min` downtime equivalent) |
| Checkout Tail Latency (`CommerceService/Checkout`) | Share of successful checkouts completing in `<= 250 ms` | `99.50%` | `0.50%` slow-request budget |
| Entitlement Freshness (`OrderCompleted` -> `entitlements`) | Share of committed orders granting player depot licenses within `<= 5.0 s` | `99.90%` | `0.10%` delayed-grant budget |

## Multi-Window, Multi-Burn-Rate Alerting (`prometheus-slo-rules.yaml`)

Instead of noisy CPU or single-spike threshold alerts, Prometheus evaluates Google SRE multi-window burn-rate alerts against the `0.10%` (`0.001`) Checkout Availability error budget:

- Fast Burn (`14.4x` budget consumption, `2%` of 30-day budget burned in 1 hour; triggers page alert and instant Canary abort):
  - Short window (`5m`) and long window (`1h`) must both exceed `14.4 * 0.001 = 0.0144` (`1.44%` error ratio):
  ```promql
  (
    sum(rate(commerce_checkout_requests_total{status="error"}[5m]))
    / clamp_min(sum(rate(commerce_checkout_requests_total[5m])), 1e-9) > 0.0144
  )
  and
  (
    sum(rate(commerce_checkout_requests_total{status="error"}[1h]))
    / clamp_min(sum(rate(commerce_checkout_requests_total[1h])), 1e-9) > 0.0144
  )
  ```
- Slow Burn (`6.0x` budget consumption, `5%` of 30-day budget burned in 6 hours; triggers ticket alert):
  - Short window (`30m`) and long window (`6h`) both exceed `6.0 * 0.001 = 0.006` (`0.60%` error ratio).

During active Canary rollouts (`gitops/apps/base/analysis-templates.yaml`), Argo Rollouts enforces an even tighter per-track canary gate over `1m` sliding windows (`canary` track error ratio `< 0.005`, canary p99 latency `< 0.250s`, `commerce_ledger_imbalance_total == 0`, and `commerce_outbox_oldest_unpushed_seconds < 15`) so a faulty `5%` canary aborts within 30–45 seconds before threatening the global 30-day budget.

## Canonical Prometheus Metrics

| Metric Name | Type | Labels | Purpose |
|---|---|---|---|
| `depotgrid_rpc_requests_total` | Counter | `service`, `procedure`, `code`, `track` | Per-track RPC volume and error ratio |
| `depotgrid_rpc_duration_seconds` | Histogram | `service`, `procedure`, `track` | Service latency percentiles (`p50`, `p95`, `p99`) |
| `commerce_checkout_requests_total` | Counter | `status`, `payment_method`, `track` | Checkout availability SLI numerator/denominator |
| `commerce_checkout_duration_seconds` | Histogram | `track` | Checkout `< 250 ms` latency SLI and canary gate |
| `commerce_ledger_imbalance_total` | Counter | `service` | Financial invariant violation counter (must stay `0`) |
| `commerce_outbox_oldest_unpushed_seconds` | Gauge | `service` | Transactional outbox lag and NATS backpressure |
| `depot_entitlement_grant_lag_seconds` | Histogram | `track` | End-to-end order-commit to license-grant freshness SLI |
| `depot_dlq_messages_total` | Counter | `subject`, `reason` | Poison-pill / exhausted NATS message isolation count |
| `depot_chunk_dedup_bytes_saved_total` | Counter | `channel` | Bandwidth saved via FastCDC content-addressed deduplication |
| `bff_singleflight_coalesced_requests_total` | Counter | `resource` | Flash-sale stampede queries absorbed by `singleflight` |
| `bff_circuit_breaker_state` | Gauge | `widget` | `0` when healthy, `1` when OpenFeature/breaker sheds load |

## Separated Health Probe Semantics (`pkg/health`)

Every Go service exposes three distinct probe endpoints on its HTTP server:

- `GET /health/startup` (`startupProbe`): returns `200` once configuration validation, OTel exporter setup, and initial OpenFeature provider sync finish.
- `GET /health/live` (`livenessProbe`): returns `200` if the Go HTTP loop and internal watchdog goroutine respond. **Never queries PostgreSQL, Redis, NATS, or MinIO**, preventing cascading pod-restart storms during brief backing-store blips.
- `GET /health/ready` (`readinessProbe`): returns `503` immediately when `SIGTERM` arrives (holding the process open for `DRAIN_PRE_WAIT_MS`, default `2000 ms`, so Envoy removes the pod endpoint before `http.Server.Shutdown` drains active connections) or when local connection pools cannot serve requests.

## In-App Platform Telemetry Bar and Hop Headers

`web-bff` attaches seven diagnostic headers to API responses and mirrors cluster rollout state over `GET /api/v1/telemetry/stream` (SSE):

- `X-Depot-Track`: serving track (`blue`, `green`, `stable`, `canary`)
- `X-Depot-Revision`: immutable build version (for example `v1.1.0`)
- `X-Depot-Pod`: serving pod hostname (`POD_NAME` via Kubernetes downward API)
- `X-Depot-Schema-Phase`: active database migration phase (`expand-004` or `contract-004`)
- `X-Depot-Shed-Flags`: active degraded-mode breakers (`none`, or comma-separated list such as `activity_feed,player_counts`)
- `X-Depot-Cache`: `web-bff` cache outcome (`HIT`, `MISS`, `COALESCED`, `BYPASS`)
- `X-Depot-Trace-Id`: 32-hex-character W3C trace ID linking the UI request directly to Tempo and JSON stdout logs
