# CanaryTax — High-Level Architecture

**Project:** CanaryTax (Track 2 — *The Cost of Noise*, [Observability Hackathon 2026](https://hackculture.io/hackathons/observability-hackathon-2026))  
**Stack:** 100% Open-Source CNCF & Grafana LGTM Stack (₹0 Cloud Cost)

---

## 1. Architectural Philosophy

CanaryTax uses a **Dual-Plane, Single-Binary Architecture**:
1. **Shift-Left CI Plane (`canarytax check`):** Intercepts telemetry cost regressions *before* code merges by executing the candidate PR in a fast, deterministic local sandbox and diffing real telemetry against `main`.
2. **Runtime Data & Control Plane (`canarytax guard`):** Acts as a live safety net in production/staging—polling backend TSDB cardinality and hot-reloading [Grafana Alloy](https://grafana.com/docs/alloy/latest/) when an un-gated commit causes a cardinality bomb or log flood.

Both planes share the exact same Go packages (`collector`, `pricing`, `policy`), guaranteeing that the cost math shown in a Pull Request comment matches the savings shown live on the Grafana FinOps dashboard.

## 2. End-to-End Component Topology

```text
                       SHIFT-LEFT CI PLANE (Pre-Merge)
  [Git PR Branch] ──▶ [k6 30s Smoke Load] ──▶ [checkout-api (PR)]
                                                      │ OTLP + /metrics
                                                      ▼
                                              [Grafana Alloy]
                                               ├──▶ [Prometheus] ◀── /api/v1/status/tsdb
                                               ├──▶ [Loki]       ◀── distributor bytes
                                               └──▶ [Tempo]      ◀── span ingestion rate
                                                      │
                                                      ▼
                                         [CanaryTax Go Engine]
                                          ├──▶ PR Telemetry Bill Receipt (PASS / BLOCK)
                                          └──▶ Runtime Guard (POST :12345/-/reload)
                                                      │
                                                      ▼
                                       [Grafana FinOps & Incident UI]
```

## 3. Core Subsystems & Responsibilities

| Subsystem | Technology | Responsibility |
| :--- | :--- | :--- |
| **Target Workload** | Go (`sim/checkout-api`) | Simulates a realistic microservice with toggleable noise modes: `clean` (`main`), `cardinality-bomb` (adds random `user_id` label), `log-flood` (emits verbose `DEBUG` payloads), and `payment-500` (real incident errors). |
| **Load Generator** | [Grafana k6](https://grafana.com/docs/k6/latest/) | Drives repeatable 30s HTTP traffic (50 VUs, steady 2% error injection) so `main` vs. PR comparisons are apples-to-apples and deterministic. |
| **Telemetry Router & Filter Gate** | [Grafana Alloy](https://grafana.com/docs/alloy/latest/) | Single OpenTelemetry Collector distribution handling Prometheus scraping, Loki log pipelines, OTLP trace ingestion, [OTel Tail Sampling](https://grafana.com/docs/opentelemetry/collector/sampling/tail/), and live config reload via [`POST /-/reload`](https://grafana.com/docs/alloy/latest/reference/http/). |
| **Metrics Store** | [Prometheus](https://prometheus.io/docs/prometheus/latest/querying/api/) | Stores scraped metrics with `--enable-feature=exemplar-storage` enabled; exposes `/api/v1/status/tsdb` for low-overhead cardinality inspection. |
| **Logs Store** | Grafana Loki | Stores structured JSON logs with `trace_id` correlation; exposes ingestion byte counters to CanaryTax. |
| **Traces Store** | [Grafana Tempo](https://grafana.com/docs/tempo/latest/) | Stores tail-sampled distributed traces (100% errors + >500ms latency, 5% healthy `200 OK`) and links directly from [Prometheus Exemplars](https://grafana.com/docs/grafana/latest/fundamentals/exemplars/). |
| **Alert Router** | Prometheus Alertmanager | Groups duplicate alerts by service and applies inhibition rules so upstream root-cause alerts silence downstream symptom storms. |
| **CanaryTax Engine** | Go (`cmd/canarytax`) | Single CLI/daemon executing `check` (PR diff + bill receipt + exit code) and `guard` (10s reconciliation loop + atomic Alloy reload + Grafana annotations + `/metrics`). |
| **Visualization** | Grafana OSS | Auto-provisioned datasources, Exemplar-to-Tempo links, and the "CanaryTax FinOps & Incident Fidelity" dashboard. |

## 4. Network & Port Map (Local Docker Compose / kind)

| Service | Container Hostname | Port(s) | Purpose |
| :--- | :--- | :--- | :--- |
| `checkout-api` | `checkout-api` | `8080` | Demo HTTP API + `/metrics` + `/chaos/mode` |
| `grafana-alloy` | `alloy` | `4317`, `4318`, `12345` | OTLP gRPC/HTTP receivers + Alloy UI & `/-/reload` API |
| `prometheus` | `prometheus` | `9090` | TSDB storage, PromQL, `/api/v1/status/tsdb` |
| `loki` | `loki` | `3100` | Log ingestion & LogQL queries |
| `tempo` | `tempo` | `3200`, `4317` | Trace storage & TraceQL |
| `alertmanager` | `alertmanager` | `9093` | Alert grouping & inhibition |
| `grafana` | `grafana` | `3000` | Provisioned FinOps & Incident dashboards + Annotations API |
| `canarytax` | `canarytax` | `9101` | Controller `/metrics` + optional status HTTP endpoint |

## 5. Key Architectural Tradeoffs

1. **Runtime Sandbox Diffing vs. Static Code Analysis:** Measuring live telemetry from a 30s k6 run takes ~45 seconds instead of 2 seconds, *but* it catches transitive library metrics, dynamic label cardinality, and log payload size across any language without brittle regex/AST parsers.
2. **Shared Volume + `/-/reload` vs. Alloy Remote Config:** Writing `config.alloy` atomically to a shared volume and calling `POST :12345/-/reload` requires zero external config servers, works 100% offline, and gives synchronous HTTP 200/400 validation feedback for instant rollback.
3. **Docker Compose Primary + `kind` Optional Manifests:** Docker Compose guarantees a 10-second cold boot and <5 GB RAM footprint during the 6-hour Mumbai hackathon, while Kubernetes manifests in `deploy/k8s/` demonstrate cloud-native readiness.
