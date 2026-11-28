# GOAL.md — North Star Objectives, Milestones & Win Criteria

**Project:** CanaryTax — Shift-Left PR Telemetry Bill Gate & Git-Blame FinOps  
**Target Event:** [Observability Hackathon 2026](https://hackculture.io/hackathons/observability-hackathon-2026) (Track 2 — *The Cost of Noise*)

---

## 1. North Star Objective

Win **Top 3 (targeting 1st Place)** out of 175+ registered participants in Mumbai on **December 19, 2026** by shipping a working, ₹0-cost, 100% open-source CNCF product that solves observability cost explosions *before* code merges—backed by real Go systems engineering, live Grafana Alloy hot-reloading, and a credible B2B Open-Core business model.

## 2. Phase Milestones & Exit Gates

| Phase | Target Date | Concrete Exit Criteria |
| :--- | :--- | :--- |
| **M1 · Team & Skeleton** | Nov 27, 2026 | 3–5 member team registered on HackCulture (targeting bonus diversity criteria); official PPT template downloaded; `make up` boots Alloy + LGTM cleanly offline. |
| **M2 · Shift-Left Core** | Nov 30, 2026 | `checkout-api` (`main` vs. `bad-pr`) + `k6` smoke load + `canarytax check` produces a real terminal/Markdown **Telemetry Bill Receipt** blocking the `user_id` PR. |
| **M3 · Runtime Guard & UI** | Dec 2, 2026 | `canarytax guard` detects live cardinality spike, hot-reloads Alloy via `/-/reload` with rollback test passing, and updates the provisioned Grafana FinOps dashboard with audit annotations. |
| **M4 · Elimination Pitch Deck** | Dec 4, 2026 | Official HackCulture PPT template populated with real screenshots, measured before/after metrics, architecture diagram, and OSS/AI disclosure—submitted 24h before the **Dec 5, 12:00 AM** deadline. |
| **M5 · Mumbai Finals Ready** | Dec 18, 2026 | Full 3-minute live demo rehearsed 3+ times with Wi-Fi disabled; Docker images cached on 2 laptops; Alertmanager inhibition + Exemplar-to-Tempo drilldown verified. |

## 3. Quantitative Win Criteria (Measured on Real Stack)

- **PR Gate Speed:** Ephemeral `canarytax check` finishes in **≤ 60 seconds**.
- **Noise Reduction:** Active Prometheus series reduced by **≥ 70%**, noisy Loki `DEBUG` log bytes reduced by **≥ 80%**, and healthy `200 OK` Tempo spans reduced by **~95%** via tail sampling.
- **Incident Fidelity:** **100%** of injected HTTP 500 traces and `ERROR` logs preserved and reachable via Prometheus Exemplars.
- **Reliability:** **0** manual UI clicks required after `make up`; **100%** offline-safe during live judging.

## 4. Post-Hackathon Product & Open-Source Roadmap

If CanaryTax resonates with Grafana Labs and CNCF Mumbai judges:
1. Publish `canarytax` as an Apache-2.0 open-source Go CLI & GitHub Action on GitHub Marketplace.
2. Add native Kubernetes `Deployment` / Helm chart support and `git blame` line-level annotation on PR diffs.
3. Offer an Open-Core FinOps SaaS tier ($49/dev/month or 10% verified observability bill-savings gainshare) with multi-repo cost budgets, Slack alerts, and enterprise SSO/audit logs.
