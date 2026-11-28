# CanaryTax

Shift-left PR telemetry cost gate and runtime Grafana Alloy cardinality guard built for **Observability Hackathon 2026** (Track 2: *The Cost of Noise*).

## Architecture

CanaryTax runs a dual-plane, single-binary Go engine (`cmd/canarytax`) backed by a local ₹0 open-source LGTM + Grafana Alloy stack:

1. **Shift-Left CI Plane (`canarytax check`)**: Captures Prometheus `/api/v1/status/tsdb` and PromQL ingestion snapshots (`Loki` bytes/s, `Tempo` spans/s) under deterministic `k6` load, computes projected monthly cost (`pricing.json`), prints a **PR Telemetry Bill Receipt**, and exits `1` (`MERGE BLOCKED`) if thresholds or non-protected label cardinality limits are exceeded.
2. **Runtime Safety Net (`canarytax guard`)**: Polls Prometheus `/api/v1/status/tsdb` every `10s`, injects `labeldrop` rules into `deploy/alloy/config.alloy` via atomic `.tmp` + `Sync()` + `os.Rename` (preserving `.bak` rollback on HTTP 400), calls `POST :12345/-/reload`, posts `["canarytax", "quarantine"]` annotations to Grafana, and exports `canarytax_*` metrics on `:9101`.
3. **Zero Incident Blindness**: `ProtectedLabels` (`__name__`, `job`, `instance`, `service`, `env`, `namespace`, `pod`, `status_code`, `http_method`, `level`) are immutable and never auto-dropped. Alloy tail-sampling keeps 100% of `ERROR` traces and `>500ms` latency traces while sampling 5% of healthy traces, linked from Prometheus Exemplars.

## Quickstart

```bash
make up          # Boot Alloy, Prometheus (exemplar-storage), Loki, Tempo, Alertmanager, Grafana, checkout-api, canarytax
make health      # Verify readiness endpoints
make pr-bad      # Diff clean vs. cardinality-bomb PR -> prints Bill Receipt & exits 1
make pr-good     # Diff clean vs. clean PR -> exits 0
make guard-bomb  # Trigger live cardinality bomb; canarytax guard auto-quarantines via Alloy /-/reload
make incident-500 # Inject 10% HTTP 500s with OTLP error spans + Prometheus Exemplars
make demo        # Full 3-minute end-to-end demo runbook
make test        # go test -race ./... && go vet ./...
make down        # Stop stack
```

## Payment alert demo

With the stack running, inject a payment database fault with
`curl -fsS -X POST 'http://localhost:8081/fault?mode=database'`.
Prometheus evaluates the database alert and the downstream payment operation
alerts. Alertmanager inhibits the operation alerts while the database alert is
active. The Alert Hygiene panel shows firing and suppressed counts.

Use `mode=authorize` to exercise one operation failure with a healthy database.
Use `mode=none` to restore all probes.

## Endpoints

| Service | URL | Purpose |
| :--- | :--- | :--- |
| Grafana | `http://localhost:3000/d/canarytax-finops` | Pre-provisioned FinOps & Incident Fidelity dashboard |
| Prometheus | `http://localhost:9090/tsdb-status` | TSDB cardinality & Exemplars |
| Grafana Alloy | `http://localhost:12345` | OTLP (`4317`/`4318`) & `/-/reload` |
| Checkout API | `http://localhost:8080/healthz` | Demo workload + `/chaos/mode` |
| CanaryTax | `http://localhost:9101/metrics` | Guard self-observability metrics |
