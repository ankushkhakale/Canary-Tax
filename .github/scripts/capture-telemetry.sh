#!/usr/bin/env bash
set -euo pipefail

workload_dir="$1"
snapshot_path="$2"
load_dir="$PWD/sim/k6"
cd "$workload_dir"
export COMPOSE_PROJECT_NAME=canarytax-telemetry

cleanup() {
  local result=$?
  if (( result != 0 )); then
    docker compose ps
  fi
  docker compose down --volumes --remove-orphans
  return "$result"
}
trap cleanup EXIT

docker compose up -d --build prometheus loki tempo alloy checkout-api
for url in \
  http://localhost:9090/-/ready \
  http://localhost:3100/ready \
  http://localhost:3200/ready \
  http://localhost:12345/-/healthy \
  http://localhost:8080/healthz; do
  curl --fail --silent --show-error --max-time 5 --retry 30 --retry-delay 2 \
    --retry-all-errors "$url" >/dev/null
done

docker run --rm --network "${COMPOSE_PROJECT_NAME}_canarytax" \
  -v "$load_dir:/scripts:ro" grafana/k6 run \
  --env CANARYTAX_CI=1 --env BASE_URL=http://checkout-api:8080 /scripts/smoke-load.js

# Cover the exporter batch, trace decision window, scrape interval, and clock rounding.
settled_after=$(( $(date +%s) + 12 ))
ready_query="min(timestamp(http_requests_total{service=\"checkout-api\"})) > $settled_after
and min(timestamp(loki_distributor_bytes_received_total)) > $settled_after
and min(timestamp(tempo_distributor_spans_received_total)) > $settled_after
and sum(rate(loki_distributor_bytes_received_total[1m])) > 0
and sum(rate(tempo_distributor_spans_received_total[1m])) > 0"

for attempt in {1..15}; do
  response="$(curl --fail --silent --show-error --max-time 5 -G \
    --data-urlencode "query=$ready_query" \
    http://localhost:9090/api/v1/query)"
  if jq -e '.status == "success" and (.data.result | length > 0)' <<< "$response" >/dev/null; then
    "$RUNNER_TEMP/canarytax" check --snapshot-out "$snapshot_path"
    exit 0
  fi
  sleep 2
done

echo "::error::Fresh checkout metrics, logs, and traces did not arrive after the workload."
exit 2
