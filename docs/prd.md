# CanaryTax — Product Requirements Document (PRD)

**Project:** CanaryTax — Shift-Left PR Telemetry Bill Gate & Git-Blame FinOps  
**Hackathon:** [Observability Hackathon 2026](https://hackculture.io/hackathons/observability-hackathon-2026) (Grafana & Friends Mumbai on HackCulture)  
**Target Track:** Track 2 — *The Cost of Noise: Smarter Signals, Lower Bills*  
**Date:** November 26, 2026  

---

## 1. Problem Statement & Real-World Context

Per the [Observability Hackathon 2026 HackCulture portal](https://hackculture.io/hackathons/observability-hackathon-2026), Track 2 challenges teams to:
> Optimise an over-instrumented observability environment using Grafana, Prometheus, Loki, and Tempo. Reduce telemetry costs, high-cardinality data, and alert noise while preserving visibility into critical production incidents.

In production cloud-native systems, observability bill explosions rarely happen because of steady organic traffic growth. They happen because a single developer merges a Pull Request that attaches an unbounded label (such as `user_id`, `order_uuid`, or raw `request_path`) to a Prometheus metric, leaves `DEBUG` logging enabled on a hot endpoint, or emits un-sampled spans on health checks.

Existing observability cost tools react **after** the bad commit reaches production—when Prometheus is already OOM-looping or finance receives a surprise invoice 30 days later. **CanaryTax** shifts observability FinOps left into CI/CD Pull Requests while maintaining an automated [Grafana Alloy](https://grafana.com/docs/alloy/latest/) runtime safety net.

## 2. Target Users & Personas

| Persona | Primary Pain Point | How CanaryTax Helps |
| :--- | :--- | :--- |
| **Backend / Application Developer** | Has zero visibility into how code changes affect Prometheus series or Loki GBs during PR review. | Receives an automated 45-second "Telemetry Bill Receipt" directly on the PR naming the exact offending label and projected monthly cost. |
| **SRE / Platform Engineer** | Spends hours hunting cardinality explosions via PromQL and writing emergency relabeling patches during outages. | Blocks runaway telemetry before merge and auto-quarantines live spikes via Grafana Alloy hot-reload without dropping `5xx` incident signals. |
| **FinOps / Engineering Manager** | Cannot attribute sudden observability spend increases to specific teams, services, or commits. | Views a live Grafana "Telemetry Tax by Commit & Team" FinOps leaderboard with verified savings and audit annotations. |

## 3. Product Goals & Explicit Non-Goals

### Goals
1. **Shift-Left Cost Gate (`canarytax check`):** Diff Prometheus active series, Loki log bytes, and Tempo spans between `main` and a PR branch under deterministic [Grafana k6](https://grafana.com/docs/k6/latest/) load in under 60 seconds.
2. **Actionable Bill Receipt:** Compute projected monthly telemetry cost (in ₹ and $) from transparent unit rates in `pricing.yaml`, attribute the spike to the exact Git commit SHA and offending label, and exit non-zero to block merge when budget thresholds are exceeded.
3. **Runtime Safety Net (`canarytax guard`):** Continuously monitor live [Prometheus `/api/v1/status/tsdb`](https://prometheus.io/docs/prometheus/latest/querying/api/) and Loki ingestion rates; if a force-merged commit causes a cardinality or log storm, auto-inject a drop/relabel rule and hot-reload [Grafana Alloy (`POST :12345/-/reload`)](https://grafana.com/docs/alloy/latest/reference/http/) with atomic rollback on validation error.
4. **Zero Incident Blindness:** Guarantee 100% retention of `ERROR` logs, `5xx` metrics, and error/high-latency traces via [OpenTelemetry Tail Sampling](https://grafana.com/docs/opentelemetry/collector/sampling/tail/) and an immutable protected-label allowlist.
5. **100% Open Source & ₹0 Cost:** Run completely offline on local Docker Compose or `kind`/`k3s` with zero paid cloud APIs or external SaaS dependencies.

### Non-Goals (Out of Scope for Hackathon MVP)
- Direct billing API integrations with commercial vendors (AWS Cost Explorer, Datadog Billing API).
- Multi-language static AST code scanning (CanaryTax measures *actual runtime telemetry* in an ephemeral sandbox so it is language-agnostic).
- Multi-cluster Kubernetes federation or custom TSDB storage engines.
- Automated AI code patching of application source files.

## 4. Functional Requirements

| ID | Feature | Detailed Requirement | Acceptance Criteria |
| :--- | :--- | :--- | :--- |
| **FR-01** | **Ephemeral PR Sandbox** | Run baseline (`main`) and candidate (`PR`) builds of `checkout-api` against local Alloy + Prometheus + Loki + Tempo, driving a fixed 30s k6 smoke script (including 2% intentional HTTP 500s). | `canarytax check --base main --head feat/bad-pr` executes cleanly in <60s locally and in GitHub Actions. |
| **FR-02** | **3-Signal Delta Detector** | Query Prometheus `/api/v1/status/tsdb` (`seriesCountByMetricName`, `labelValueCountByLabelName`), Loki `loki_distributor_bytes_received_total`, and Tempo span rate before and after each run. | Detects newly introduced high-cardinality label (e.g., `user_id`) and computes exact Δ series and Δ log bytes. |
| **FR-03** | **Transparent Pricing Engine** | Load configurable rates from `pricing.yaml` (₹ per 1,000 active series/month, ₹ per GB logs/month, ₹ per GB traces/month) and extrapolate smoke-test rates to projected monthly spend. | Outputs deterministic baseline cost, PR delta cost (₹/mo & $/mo), and percentage change. |
| **FR-04** | **PR Receipt & Merge Gate** | Render a Markdown PR comment (and terminal table) with commit SHA, author, signal deltas, top offending label, PASS/BLOCK verdict, and a copy-pasteable Alloy `labeldrop` snippet. | Returns exit code `1` if Δ series > threshold (default +25% or +500 series) or Δ cost > monthly budget; returns `0` for clean PRs. |
| **FR-05** | **Runtime Auto-Quarantine** | Poll live TSDB every 10s in `guard` mode. When any non-protected label exceeds threshold (e.g., >150 unique values), render `config.alloy` atomically, call `POST http://alloy:12345/-/reload`, rollback on HTTP 400, and post a Grafana annotation. | Active series plunge by ≥70% within 15s of quarantine; rollback succeeds cleanly on malformed config test. |
| **FR-06** | **Smart Tail Sampling & Alert Suppression** | Configure Alloy `otelcol.processor.tail_sampling` to keep 100% of error traces and >500ms slow traces while sampling 5% of healthy `200 OK` traces; configure Alertmanager inhibition so downstream symptom alerts are silenced during upstream root-cause alerts. | Tempo span volume drops ~90% during healthy load while 100% of injected HTTP 500 traces remain searchable via [Prometheus Exemplars](https://grafana.com/docs/grafana/latest/fundamentals/exemplars/). |
| **FR-07** | **FinOps & Fidelity Dashboard** | Auto-provision a single-pane Grafana dashboard showing Active Series (Raw vs. Sieved), Loki Bytes/sec, Tempo Spans/sec, Projected Monthly Savings (₹), Active Quarantines, and Live 5xx Error Traces. | Zero manual clicking required after `make up`; dashboard loads pre-wired with datasources and Exemplar links. |

## 5. Non-Functional Requirements

- **Offline Resilience:** All Docker images are pre-pulled locally so the December 19 Mumbai live demo works with zero Wi-Fi dependency.
- **Safety Invariant:** Protected labels (`service`, `env`, `status_code`, `http_method`, `pod`, `namespace`, `job`, `instance`) are hard-coded as immutable in Go and can never be dropped by `canarytax guard`.
- **Resource Footprint:** Entire stack (demo app + Alloy + Prometheus + Loki + Tempo + Alertmanager + Grafana + CanaryTax + k6) must run smoothly under 5 GB RAM on a standard laptop.
- **Observability Compliance:** Follow [HackCulture Rule #4](https://hackculture.io/hackathons/observability-hackathon-2026) by maintaining clear open-source and AI tool attribution in the repository README and pitch deck.

## 6. Success Metrics for Judging

1. **Shift-Left Detection:** Bad PR blocked in <60s with exact commit SHA and offending label (`user_id`) named.
2. **Runtime Reduction:** ≥70% drop in active Prometheus series and ≥80% drop in noisy `DEBUG` Loki logs after quarantine.
3. **Incident Fidelity:** 100% of injected HTTP 500 traces and `ERROR` logs remain accessible in Tempo and Loki via one-click Exemplar jump.
4. **Commercial Clarity:** Clear Open-Core FinOps SaaS story ($49/dev/mo or 10% verified bill-savings gainshare).
