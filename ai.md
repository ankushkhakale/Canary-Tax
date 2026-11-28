# AI.md — Instructions & Guardrails for AI Coding Agents

This repository is built for **Observability Hackathon 2026** (Track 2: *The Cost of Noise*, [HackCulture](https://hackculture.io/hackathons/observability-hackathon-2026)). All AI coding agents (OMP, Codex, Claude, Antigravity) operating in this repo MUST follow these rules strictly.

---

## 1. Hard Constraints (Never Violate)

1. **₹0 Cost & 100% Open Source Only:** Never introduce paid SaaS SDKs, Grafana Cloud tokens, Datadog agents, or external API keys. Every component must run 100% locally via Docker Compose or `kind` with zero internet dependency once images are pulled.
2. **Never Weakening Protected Labels:** Never remove `service`, `env`, `status_code`, `http_method`, `pod`, `namespace`, or `level` from `internal/policy/allowlist.go`. CanaryTax must NEVER drop error signals or cause incident blindness.
3. **Atomic Config Reloads Only:** Never mutate `/etc/alloy/config.alloy` in place without writing to a `.tmp` file + `os.Rename` + keeping a `.bak` rollback file before calling `POST :12345/-/reload`.
4. **No Fake/Hardcoded Demo Numbers:** Every metric shown on the Grafana dashboard and PR Bill Receipt must come from live Prometheus `/api/v1/status/tsdb`, Loki, Tempo, or `pricing.yaml` calculations. Never hardcode fake savings numbers.
5. **HackCulture Rule #4 Disclosure:** Maintain a short `AI_DISCLOSURE.md` (or README section) logging which AI coding tools assisted with scaffolding or boilerplate so the team remains 100% compliant with hackathon rules.

## 2. Coding & Engineering Conventions

- **Go Style:** Standard Go 1.23+ idioms (`gofmt`, `go vet ./...`, explicit error wrapping with `fmt.Errorf("...: %w", err)`, structured logging with `log/slog`). Avoid bloated frameworks—use `net/http` and `text/template` from the Go stdlib.
- **Deterministic Tests:** Every package under `internal/` (`collector`, `policy`, `pricing`, `alloy`) must have unit tests using `httptest.NewServer` mocks so `go test ./...` passes in <2 seconds without needing Docker running.
- **Provisioning as Code:** Never ask humans to click through the Grafana UI to add datasources or build panels. All datasources, Exemplar links, and dashboards must live in `deploy/grafana/provisioning/` as versioned YAML/JSON.
- **Makefile Entrypoints:** Keep developer and judge workflows single-command (`make up`, `make pr-bad`, `make pr-good`, `make guard`, `make test`, `make down`).

## 3. Mandatory Verification Loop Before Finishing Any Task

After making code or config changes, run and verify:
1. `go test -race ./...` and `go vet ./...`
2. If editing `deploy/alloy/config.alloy.tmpl`: validate syntax with `docker run --rm -v $PWD/deploy/alloy:/etc/alloy grafana/alloy:latest fmt /etc/alloy/config.alloy` (or verify HTTP 200 on `/-/reload`).
3. If editing `docker-compose.yml`: run `docker compose config --quiet` to verify valid YAML and port mappings.
4. Confirm zero secrets, tokens, or absolute user home paths were committed.

## 4. Suggested Agent Task Delegation Order

When building the MVP incrementally, delegate in this exact order:
1. **Task 1:** Scaffold `docker-compose.yml` + `deploy/` configs (Alloy, Prometheus with exemplars, Loki, Tempo, Alertmanager, Grafana provisioning) and verify `make up` health checks.
2. **Task 2:** Build `sim/checkout-api` (Go HTTP service with `/metrics`, OTel tracing, structured JSON logs, and `/chaos/mode` toggles) + `sim/k6/smoke-load.js`.
3. **Task 3:** Build `internal/collector`, `internal/policy`, `internal/pricing`, and `internal/gitblame` + unit tests + `canarytax check` CLI subcommand.
4. **Task 4:** Build `internal/alloy/reconciler.go`, `internal/grafana/annotations.go`, and `canarytax guard` daemon + rollback unit test.
5. **Task 5:** Provision the final Grafana FinOps & Incident Fidelity dashboard JSON and verify the full 3-minute demo script end-to-end.
