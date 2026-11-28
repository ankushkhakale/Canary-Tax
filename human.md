# HUMAN.md — Team Playbook, Role Split & Demo Runbook

**Hackathon:** [Observability Hackathon 2026](https://hackculture.io/hackathons/observability-hackathon-2026) (Grafana & Friends Mumbai)  
**Team Size:** 3–5 members (aim for at least 1 female member and 1 early-career professional to earn official bonus judging consideration).

---

## 1. Parallel Team Role Split (Zero Merge Conflicts)

| Role / Owner | Owned Directories | Key Deliverables |
| :--- | :--- | :--- |
| **1. Systems & Go Lead** | `cmd/canarytax/`, `internal/collector/`, `internal/policy/`, `internal/alloy/` | TSDB cardinality detector, protected-label allowlist, atomic Alloy `/-/reload` reconciler + rollback, unit tests. |
| **2. Telemetry Pipeline & LGTM Lead** | `deploy/alloy/`, `deploy/prometheus/`, `deploy/alertmanager/`, `docker-compose.yml` | Full ₹0 LGTM stack, OTel tail sampling (100% errors / 5% healthy), Exemplar-to-Tempo linking, Alertmanager inhibition. |
| **3. Chaos, Demo App & CI Lead** | `sim/checkout-api/`, `sim/k6/`, `.github/workflows/`, `internal/pricing/`, `internal/gitblame/` | Clean vs. noisy `checkout-api` branches, deterministic 30s k6 load script, `pricing.yaml`, PR Bill Receipt formatter + GitHub Action. |
| **4. Grafana FinOps & Pitch Lead** | `deploy/grafana/provisioning/`, `docs/`, Official PPT Template | Provisioned FinOps & Incident Fidelity Grafana dashboard, live demo screenshots, Dec 5 elimination deck, 3-minute Mumbai pitch narrative. |

*(If operating as a 3-person team, merge Roles 2 and 4.)*

## 2. Local Onboarding (5-Minute Setup)

Prerequisites: Docker + Docker Compose v2, Go 1.23+, `k6` (or containerized `grafana/k6`), and `make`.

1. Clone the repo and pre-pull all images while on reliable Wi-Fi:
   ```bash
   docker compose pull
   ```
2. Boot the full stack:
   ```bash
   make up
   ```
3. Verify all endpoints are healthy:
   - Grafana UI: `http://localhost:3000` (pre-provisioned, anonymous/admin login)
   - Prometheus TSDB Status: `http://localhost:9090/tsdb-status`
   - Grafana Alloy UI: `http://localhost:12345`
   - Checkout API: `http://localhost:8080/healthz`

## 3. Critical Deadlines & Admin Checklist

- **By Dec 3, 2026 (12:00 AM):** Complete team registration and team formation on [HackCulture](https://hackculture.io/hackathons/observability-hackathon-2026). Download the **official PPT template** from the Schedule tab.
- **By Dec 4, 2026 (buffer before Dec 5, 12:00 AM):** Submit the filled official Pitch Deck with **real screenshots** of the PR Bill Receipt and Grafana dashboard. Check both the HackCulture dashboard and FAQ Google Form link (or confirm with `grafanamumbai@gmail.com`) so no submission channel is missed.
- **By Dec 18, 2026 (Night Before Mumbai Finals):** Pre-pull all Docker images on the primary AND backup laptops, test `make up` with Wi-Fi completely turned off, and record a 60-second fallback screen capture just in case of projector/hardware issues.

## 4. 3-Minute Live Demo Runbook (Dec 19, Mumbai)

| Time | Speaker / Driver Action | What Judges Must See |
| :--- | :--- | :--- |
| **0:00 – 0:30** | State the problem: one accidental `user_id` PR blows up Prometheus bills 30× overnight. | Pitch hook + architecture slide/diagram. |
| **0:30 – 1:15** | Run `make pr-bad` (diffs `main` vs. PR branch adding `user_id` + `DEBUG` logs). | Terminal / GitHub PR posts the **Telemetry Bill Receipt** (+₹1.4L/mo projected tax) and exits `MERGE BLOCKED`. |
| **1:15 – 2:00** | Simulate a force-merge into prod (`make guard-bomb`), then let `canarytax guard` fire. | Prometheus active series spike → CanaryTax detects `user_id` via `/api/v1/status/tsdb` → hot-reloads Alloy via `/-/reload` → Grafana annotation drops and series plunge by >70%. |
| **2:00 – 2:35** | Trigger real payment failures (`make incident-500`) while quarantine is active. | Click a Prometheus Exemplar dot → jumps directly to the 100%-preserved Tempo error trace and correlated Loki `ERROR` log (zero incident blindness). |
| **2:35 – 3:00** | Close on ₹0 OSS stack + Open-Core B2B revenue model ($49/dev/mo or 10% bill-savings gainshare). | Grafana FinOps Savings panel + live Q&A. |
