# AI Tool Disclosure (HackCulture Rule #4)

In accordance with **Observability Hackathon 2026** Rule #4, the following AI coding assistants were used during development of **CanaryTax**:

- **Antigravity (Google DeepMind)**: Assisted with scaffolding `docker-compose.yml`, LGTM/Alloy configuration templates, Go package boilerplate (`internal/`, `cmd/canarytax`, `sim/checkout-api`), unit tests, and Grafana dashboard provisioning JSON.
- **CodeRabbit**: Automated Pull Request code review and diff hygiene checks configured via `.coderabbit.yaml`.

All architectural decisions, protected-label safety invariants, pricing thresholds, and verification tests were reviewed and validated by the project authors.
