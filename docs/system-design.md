# CanaryTax — Low-Level System Design

**Project:** CanaryTax Go Engine & Grafana Alloy Pipeline  
**Language:** Go 1.23+ (standard library HTTP/templates, minimal external dependencies)

---

## 1. Repository & Package Structure

```text
canarytax/
├── Makefile
├── docker-compose.yml
├── pricing.yaml
├── go.mod
├── cmd/
│   └── canarytax/
│       └── main.go                  # CLI flags: `check` (PR gate) | `guard` (runtime loop)
├── internal/
│   ├── collector/
│   │   ├── tsdb.go                  # Prometheus /api/v1/status/tsdb client
│   │   └── loki_tempo.go            # Loki & Tempo ingestion rate queries via PromQL
│   ├── policy/
│   │   ├── allowlist.go             # Immutable protected labels + threshold rules
│   │   └── evaluator.go             # Diff evaluation & violation detection
│   ├── pricing/
│   │   └── calculator.go            # pricing.yaml loader + ₹/$ monthly cost extrapolation
│   ├── gitblame/
│   │   └── receipt.go               # Git metadata reader + Markdown/CLI PR Bill Receipt
│   ├── alloy/
│   │   └── reconciler.go            # Atomic config.alloy.tmpl render + POST /-/reload + rollback
│   └── grafana/
│       ├── annotations.go           # POST /api/annotations for quarantine audit markers
│       └── metrics.go               # Exports canarytax_* Prometheus metrics on :9101
├── sim/
│   ├── checkout-api/
│   │   └── main.go                  # Instrumented Go service + /chaos/mode endpoint
│   └── k6/
│       └── smoke-load.js            # 30s deterministic load + 2% error traffic
└── deploy/
    ├── alloy/config.alloy.tmpl
    ├── prometheus/prometheus.yml
    ├── alertmanager/alertmanager.yml
    └── grafana/provisioning/
```

## 2. Core Data Models & Interfaces (Go)

### Telemetry Snapshot (`internal/collector`)
```go
type TSDBSnapshot struct {
    CapturedAt     time.Time      `json:"captured_at"`
    TotalSeries    int64          `json:"total_series"`
    SeriesByMetric map[string]int64 `json:"series_by_metric"`
    ValuesByLabel  map[string]int64 `json:"values_by_label"`
    LokiBytesPerS  float64        `json:"loki_bytes_per_sec"`
    TempoSpansPerS float64        `json:"tempo_spans_per_sec"`
}

type TelemetryDelta struct {
    BaseCommit       string
    HeadCommit       string
    Author           string
    DeltaSeries      int64
    DeltaSeriesPct   float64
    DeltaLogGBMonth  float64
    DeltaTraceGBMo   float64
    OffendingLabels  []LabelOffender
    ProjectedTaxINR  float64
    ProjectedTaxUSD  float64
    Blocked          bool
    BlockReasons     []string
}

type LabelOffender struct {
    LabelName    string
    BaseValues   int64
    HeadValues   int64
    TopMetric    string
    Protected    bool
}
```

## 3. Data Acquisition Contracts

### A. Prometheus Cardinality Stats (Zero Heavy PromQL)
CanaryTax calls [`GET http://prometheus:9090/api/v1/status/tsdb?limit=25`](https://prometheus.io/docs/prometheus/latest/querying/api/) and parses:
- `data.headStats.numSeries` → `TotalSeries`
- `data.seriesCountByMetricName` → `SeriesByMetric`
- `data.labelValueCountByLabelName` → `ValuesByLabel`

Why this endpoint: It reads directly from Prometheus's in-memory head postings index in milliseconds without triggering expensive full-TSDB PromQL scans.

### B. Loki & Tempo Ingestion Rates
CanaryTax queries Prometheus (which scrapes Loki and Tempo self-metrics via Alloy):
- **Loki bytes/sec:** `sum(rate(loki_distributor_bytes_received_total[1m]))`
- **Tempo spans/sec:** `sum(rate(tempo_distributor_spans_received_total[1m]))`

Extrapolation to monthly GB (using `2,592,000` seconds/month):
- `MonthlyLogGB = (LokiBytesPerSec * 2592000) / (1024 * 1024 * 1024)`
- `MonthlyTraceGB = (TempoSpansPerSec * AvgSpanBytes * 2592000) / (1024 * 1024 * 1024)` (default `AvgSpanBytes = 1200`)

## 4. Pricing Configuration (`pricing.yaml`)

```yaml
currency:
  usd_to_inr: 84.0

unit_rates_usd_per_month:
  per_1000_active_series: 8.00    # Modeled on managed Prometheus active-series pricing
  per_gb_logs_ingested: 0.50      # Modeled on managed Loki ingestion pricing
  per_gb_traces_ingested: 0.50    # Modeled on managed Tempo ingestion pricing

gate_thresholds:
  max_label_cardinality: 150      # Quarantine or block any non-protected label > 150 values
  max_delta_series_pct: 25.0      # Block PR if active series jump > 25%
  max_monthly_tax_inr: 15000.0    # Block PR if projected monthly increase > ₹15,000
```

## 5. Protected-Signal Safety Invariant (`internal/policy/allowlist.go`)

```go
var ProtectedLabels = map[string]bool{
    "__name__":    true,
    "job":         true,
    "instance":    true,
    "service":     true,
    "env":         true,
    "namespace":   true,
    "pod":         true,
    "status_code": true,
    "http_method": true,
    "level":       true,
}
```
Any label in `ProtectedLabels` is **flagged for human review** in PR receipts but can **never** be added to an automated `labeldrop` rule in `guard` mode.

## 6. Atomic Grafana Alloy Hot-Reload & Rollback State Machine

When `canarytax guard` detects a runaway label (e.g., `user_id` > 150 unique values):
1. **Backup:** Copy current `/etc/alloy/config.alloy` to `/etc/alloy/config.alloy.bak`.
2. **Render:** Execute Go `text/template` against `deploy/alloy/config.alloy.tmpl` injecting:
   ```hcl
   rule {
     action = "labeldrop"
     regex  = "^(user_id)$"
   }
   ```
3. **Atomic Write:** Write to `/etc/alloy/config.alloy.tmp`, call `fsync`, then `os.Rename` over `/etc/alloy/config.alloy`.
4. **Reload:** Send [`POST http://alloy:12345/-/reload`](https://grafana.com/docs/alloy/latest/reference/http/).
5. **Verify or Rollback:**
   - If HTTP `200 OK`: Record quarantine state, increment `canarytax_active_quarantines`, and post a Grafana annotation (`POST http://grafana:3000/api/annotations`) with tag `["canarytax", "quarantine"]`.
   - If HTTP `400 Bad Request` or network error: Restore `config.alloy.bak`, re-trigger `/-/reload`, increment `canarytax_reload_rollbacks_total`, and log the exact Alloy validation message.

## 7. OpenTelemetry Tail Sampling Policy (Inside `config.alloy.tmpl`)

```hcl
otelcol.processor.tail_sampling "cost_guard" {
  decision_wait = "5s"
  policy {
    name = "keep-all-errors"
    type = "status_code"
    status_code { status_codes = ["ERROR"] }
  }
  policy {
    name = "keep-slow-traces"
    type = "latency"
    latency { threshold_ms = 500 }
  }
  policy {
    name = "sample-healthy-5pct"
    type = "probabilistic"
    probabilistic { sampling_percentage = 5 }
  }
  output {
    traces = [otelcol.exporter.otlp.tempo.input]
  }
}
```

## 8. Self-Observability Metrics Exposed by CanaryTax (`:9101/metrics`)

| Metric Name | Type | Description |
| :--- | :--- | :--- |
| `canarytax_active_quarantines` | Gauge | Number of labels/log rules currently quarantined in Alloy |
| `canarytax_estimated_series_saved` | Gauge | Estimated active series prevented by active quarantine rules |
| `canarytax_estimated_monthly_savings_inr` | Gauge | Real-time projected monthly ₹ savings displayed on Grafana |
| `canarytax_pr_checks_total{verdict}` | Counter | Total PR checks executed (`pass` or `block`) |
| `canarytax_reload_rollbacks_total` | Counter | Count of Alloy config rollbacks (demonstrates safe reconciliation) |
