# CanaryTax

**Stop observability bill explosions before they merge — and quarantine runaway telemetry in production without blinding on-call engineers.**

Built for **Observability Hackathon 2026** (Track 2: *The Cost of Noise*), CanaryTax is a dual-plane Go engine (`cmd/canarytax`) and 100% open-source local LGTM + Grafana Alloy stack that turns telemetry cost from a 30-day surprise invoice into a deterministic pre-merge gate and an automated runtime safety net.

---

## The Problem

Observability spend rarely spikes from steady user growth. It spikes when a single commit merges an unbounded label (`user_id`, `order_id`) onto a Prometheus metric, leaves `DEBUG` logging enabled on a hot path, or triggers a cascade of downstream symptom alerts during an outage.

Teams are usually forced into an ugly tradeoff: pay runaway TSDB/log bills, or blindly drop signals and lose visibility during a `5xx` incident. **CanaryTax eliminates that tradeoff.**

---

## Real-World Use Cases

### 1. Shift-Left PR Telemetry Gate (`make pr-bad`)
**Scenario:** A developer opens a PR that attaches `user_id` to `http_requests_total` and turns on verbose `DEBUG` logging in `checkout-api`.

1. CI runs a deterministic 30-second `k6` smoke load against `main` and the candidate PR branch.
2. `canarytax check` queries Prometheus `/api/v1/status/tsdb?limit=50` plus Loki and Tempo ingestion rates, then extrapolates monthly cost from [`pricing.json`](pricing.json).
3. CanaryTax prints a **PR Telemetry Bill Receipt** naming the exact commit SHA, offending label (`user_id`), and projected monthly tax (`₹/mo` & `$/mo`), includes a copy-pasteable Alloy `labeldrop` rule, and exits `1` (`MERGE BLOCKED`). Clean PRs (`make pr-good`) exit `0`.

### 2. Runtime Auto-Quarantine Without Incident Blindness (`make guard-bomb` + `make incident-500`)
**Scenario:** An emergency hotfix bypasses CI and causes a live cardinality explosion during peak checkout traffic — right as payment `500` errors begin.

1. `canarytax guard` polls Prometheus TSDB every `10s`. Seeing `user_id` exceed `max_label_cardinality` (`150`), it renders `deploy/alloy/config.alloy.tmpl` with a `labeldrop` rule and a `DEBUG` log-drop stage, writes atomically (`.tmp` + `Sync()` + `os.Rename` with `.bak` backup), and triggers `POST http://alloy:12345/-/reload`.
2. Grafana receives a `["canarytax", "quarantine"]` annotation, and CanaryTax exports live savings on `:9101/metrics` (`canarytax_active_quarantines`, `canarytax_estimated_series_saved`, `canarytax_estimated_monthly_savings_inr`).
3. Meanwhile, protected labels (`status_code`, `http_method`, `service`, `level`) are never dropped, and Alloy's tail-sampler retains **100% of `ERROR` and `>500ms` traces** (while sampling 5% of healthy traces) — so clicking a Prometheus Exemplar dot on the 5xx panel jumps straight to the failing Tempo trace and correlated Loki `ERROR` logs.

### 3. Upstream Root-Cause Alert Inhibition (`payment-worker`)
**Scenario:** A payment database outage causes downstream authorization and capture probes to fail simultaneously, threatening to page the team with duplicate alerts.

- Triggering `POST http://localhost:8081/fault?mode=database` fires `PaymentDatabaseUnavailable` (`signal="root_cause"`, `severity="critical"`).
- Alertmanager's inhibition rules automatically silence downstream `PaymentOperationUnavailable` (`signal="symptom"`, `severity="warning"`) alerts for the same `service`, `env`, and `dependency`, surfacing only the root cause.

---

## System Architecture

```mermaid
flowchart LR
    subgraph Workloads["Simulated Services & Load"]
        K6["k6 Smoke Load<br/>(30s deterministic)"] --> API["checkout-api :8080<br/>OpenMetrics + Exemplars + OTLP"]
        PW["payment-worker :8081<br/>Root-cause vs Symptom probes"]
    end

    subgraph Alloy["Grafana Alloy :4317 / :4318 / :12345"]
        SCRAPE["prometheus.scrape<br/>(5s) -> relabel"]
        TAIL["otelcol.processor.tail_sampling<br/>100% ERROR and latency above 500ms | 5% healthy"]
        LOGPROC["otelcol.exporter.loki<br/>-> loki.process"]
    end

    subgraph LGTM["Open-Source LGTM + Alerting"]
        PROM["Prometheus :9090<br/>--enable-feature=exemplar-storage"]
        LOKI["Loki :3100<br/>Structured JSON Logs"]
        TEMPO["Tempo :3200<br/>Distributed Traces"]
        AM["Alertmanager :9093<br/>Inhibition & Grouping"]
        GRAF["Grafana :3000<br/>FinOps Dashboard + Exemplar Links"]
    end

    subgraph Engine["CanaryTax Go Engine (cmd/canarytax)"]
        CHECK["canarytax check<br/>CI PR Diff -> Bill Receipt (exit 0/1)"]
        GUARD["canarytax guard :9101<br/>10s TSDB Poll + Atomic /-/reload"]
    end

    API -- "/metrics" --> SCRAPE
    API -- "OTLP HTTP :4318" --> TAIL
    API -- "OTLP HTTP :4318" --> LOGPROC

    SCRAPE -- "remote_write + exemplars" --> PROM
    LOGPROC -- "push (bounded backoff)" --> LOKI
    TAIL -- "OTLP gRPC :4317" --> TEMPO
    PW -- "/metrics" --> PROM
    PROM -- "alerts.yml" --> AM

    PROM -- "/api/v1/status/tsdb & PromQL" --> CHECK
    PROM -- "/api/v1/status/tsdb" --> GUARD
    GUARD -- "write .tmp + Sync + Rename<br/>POST /-/reload (.bak rollback)" --> Alloy
    GUARD -- "POST /api/annotations" --> GRAF
    PROM --> GRAF
    LOKI --> GRAF
    TEMPO --> GRAF
```

---

## Design Principles

1. **Zero Incident Blindness (`internal/policy/allowlist.go`):** `ProtectedLabels` (`__name__`, `job`, `instance`, `service`, `env`, `namespace`, `pod`, `status_code`, `http_method`, `level`, `le`, `quantile`, `handler`, `method`, `code`) are immutable in Go. `canarytax guard` flags anomalies on protected labels for human review but never auto-drops them.
2. **Atomic Hot-Reload with Synchronous Rollback (`internal/alloy/reconciler.go`):** Config updates never mutate `/etc/alloy/config.alloy` in place. Every change backs up `.bak`, writes `.tmp`, calls `Sync()`, atomically `os.Rename`s, and calls `POST :12345/-/reload` (20s timeout). Any non-2xx response restores `.bak`, re-triggers `/-/reload`, and increments `canarytax_reload_rollbacks_total`.
3. **Single-Source Cost Math (`internal/collector`, `internal/pricing`):** CI (`check`) and runtime (`guard`) share the exact same Prometheus TSDB snapshotter, PromQL rate queries, and `pricing.json` extrapolations — zero hardcoded demo numbers.
4. **Provisioning as Code & ₹0 Footprint:** Zero paid SaaS dependencies or external API keys. Datasources, Exemplar-to-Tempo links, Loki-to-Tempo derived fields, Tempo-to-Loki `tracesToLogsV2`, and the `CanaryTax FinOps & Incident Fidelity` dashboard are auto-provisioned from `deploy/grafana/provisioning/`.

---

## Quickstart

```bash
make up            # Boot Alloy, Prometheus, Loki, Tempo, Alertmanager, Grafana, checkout-api, payment-worker, canarytax
make health          # Retry until all readiness endpoints report healthy
make pr-bad          # Run clean vs. noisy PR diff -> prints Telemetry Bill Receipt & exits 1
make pr-good         # Run clean vs. clean PR diff -> exits 0
make guard-bomb      # Trigger live cardinality bomb; canarytax guard auto-quarantines via Alloy
make incident-500    # Inject 10% HTTP 500s with OTLP error spans + Prometheus Exemplars
make demo            # Full 3-minute end-to-end demo runbook
make test            # go test -race ./... && go vet ./...
make down            # Stop stack and remove containers
```

### Payment Alert Inhibition Demo
```bash
curl -fsS -X POST 'http://localhost:8081/fault?mode=database'   # Fires root-cause alert; inhibits operation alerts
curl -fsS -X POST 'http://localhost:8081/fault?mode=authorize'  # Exercises one operation failure with healthy DB
curl -fsS -X POST 'http://localhost:8081/fault?mode=none'       # Restores all probes
```

---

## Endpoints

| Service | URL | Purpose |
| :--- | :--- | :--- |
| Grafana | `http://localhost:3000/d/canarytax-finops` | Pre-provisioned FinOps & Incident Fidelity dashboard |
| Prometheus | `http://localhost:9090/tsdb-status` | Active TSDB series, label cardinality & Exemplars |
| Grafana Alloy | `http://localhost:12345` | OTLP receivers (`4317`/`4318`) & `/-/reload` API |
| Checkout API | `http://localhost:8080/healthz` | Instrumented Go service + `/chaos/mode` toggles |
| Payment Worker | `http://localhost:8081/healthz` | Root-cause vs. symptom alert generator (`/fault`) |
| CanaryTax Guard | `http://localhost:9101/metrics` | Self-observability savings & rollback metrics |

---

## Documentation & Rule #4 Disclosure

Read the [Product Requirements (PRD)](docs/prd.md), [System Design](docs/system-design.md), and [AI Tool Disclosure](AI_DISCLOSURE.md) ([HackCulture Rule #4](https://hackculture.io/hackathons/observability-hackathon-2026) compliance).
