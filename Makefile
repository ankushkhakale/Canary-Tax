.PHONY: up down ps logs config health build test pr-bad pr-good guard guard-bomb incident-500 demo

up:
	docker compose up -d --build

down:
	docker compose down

ps:
	docker compose ps

logs:
	docker compose logs -f

config:
	docker compose config --quiet

health:
	@curl -sf --retry 15 --retry-delay 2 --retry-all-errors http://localhost:9090/-/ready && echo "prometheus: ready"
	@curl -sf --retry 15 --retry-delay 2 --retry-all-errors http://localhost:12345/-/ready && echo "alloy: ready"
	@curl -sf --retry 15 --retry-delay 2 --retry-all-errors http://localhost:3100/ready && echo "loki: ready"
	@curl -sf --retry 15 --retry-delay 2 --retry-all-errors http://localhost:3200/ready && echo "tempo: ready"
	@curl -sf --retry 15 --retry-delay 2 --retry-all-errors http://localhost:3000/api/health && echo "grafana: ready"
	@curl -sf --retry 15 --retry-delay 2 --retry-all-errors http://localhost:8080/healthz && echo "checkout-api: ready"

build:
	go build -o bin/canarytax ./cmd/canarytax

test:
	go test -race ./...
	go vet ./...

pr-bad: build
	@docker compose stop canarytax || true
	@curl -sf -X POST "http://localhost:8080/chaos/mode?cardinality=off&logflood=off&errors=off" > /dev/null
	@docker run --rm -i --network host -v "$$PWD/sim/k6:/scripts" grafana/k6 run /scripts/smoke-load.js
	@sleep 7
	@./bin/canarytax check --prom-url http://localhost:9090 --snapshot-out /tmp/canarytax-base.json
	@curl -sf -X POST "http://localhost:8080/chaos/mode?cardinality=on&logflood=on&errors=off" > /dev/null
	@docker run --rm -i --network host -v "$$PWD/sim/k6:/scripts" grafana/k6 run /scripts/smoke-load.js
	@sleep 7
	@./bin/canarytax check --prom-url http://localhost:9090 --snapshot-out /tmp/canarytax-head.json
	@curl -sf -X POST "http://localhost:8080/chaos/mode?cardinality=off&logflood=off&errors=off" > /dev/null
	@docker compose start canarytax || true
	@./bin/canarytax check --pricing pricing.json --base-file /tmp/canarytax-base.json --head-file /tmp/canarytax-head.json

pr-good: build
	@curl -sf -X POST "http://localhost:8080/chaos/mode?cardinality=off&logflood=off&errors=off" > /dev/null
	@docker run --rm -i --network host -v "$$PWD/sim/k6:/scripts" grafana/k6 run /scripts/smoke-load.js
	@./bin/canarytax check --prom-url http://localhost:9090 --snapshot-out /tmp/canarytax-base.json
	@docker run --rm -i --network host -v "$$PWD/sim/k6:/scripts" grafana/k6 run /scripts/smoke-load.js
	@./bin/canarytax check --prom-url http://localhost:9090 --snapshot-out /tmp/canarytax-head.json
	@./bin/canarytax check --pricing pricing.json --base-file /tmp/canarytax-base.json --head-file /tmp/canarytax-head.json

guard: build
	@./bin/canarytax guard --prom-url http://localhost:9090 --alloy-url http://localhost:12345 --grafana-url http://localhost:3000 --tmpl deploy/alloy/config.alloy.tmpl --config deploy/alloy/config.alloy --pricing pricing.json

guard-bomb:
	@curl -sf -X POST "http://localhost:8080/chaos/mode?cardinality=on&logflood=on&errors=off" > /dev/null
	@docker run --rm -i --network host -v "$$PWD/sim/k6:/scripts" grafana/k6 run /scripts/smoke-load.js

incident-500:
	@curl -sf -X POST "http://localhost:8080/chaos/mode?errors=on" > /dev/null
	@docker run --rm -i --network host -v "$$PWD/sim/k6:/scripts" grafana/k6 run /scripts/smoke-load.js
	@curl -sf -X POST "http://localhost:8080/chaos/mode?errors=off" > /dev/null

demo: up health
	@echo "==> [1/4] Running Shift-Left PR Gate (pr-bad)..."
	@$(MAKE) pr-bad || true
	@echo "==> [2/4] Triggering live cardinality bomb (guard-bomb)..."
	@$(MAKE) guard-bomb
	@sleep 12
	@echo "==> [3/4] Triggering live 500 incident with Exemplars (incident-500)..."
	@$(MAKE) incident-500
	@echo "==> [4/4] CanaryTax live metrics & Grafana URL:"
	@curl -sf http://localhost:9101/metrics | grep '^canarytax_' || true
	@echo "Grafana FinOps Dashboard: http://localhost:3000/d/canarytax-finops"
