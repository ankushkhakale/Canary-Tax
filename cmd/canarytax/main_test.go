package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/canarytax/canarytax/internal/alloy"
	"github.com/canarytax/canarytax/internal/collector"
	"github.com/canarytax/canarytax/internal/grafana"
	"github.com/canarytax/canarytax/internal/pricing"
)

func TestCheckSnapshotAndDiffVerdicts(t *testing.T) {
	var isBad atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/status/tsdb":
			if isBad.Load() {
				_, _ = w.Write([]byte(`{"status":"success","data":{"headStats":{"numSeries":5200},"seriesCountByMetricName":[{"name":"http_requests_total","value":5000}],"labelValueCountByLabelName":[{"name":"user_id","value":1200},{"name":"service","value":1}]}}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":"success","data":{"headStats":{"numSeries":120},"seriesCountByMetricName":[{"name":"http_requests_total","value":20}],"labelValueCountByLabelName":[{"name":"service","value":1}]}}`))
		case "/api/v1/query":
			q := r.URL.Query().Get("query")
			if strings.Contains(q, "loki_distributor") {
				if isBad.Load() {
					_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"value":[1732800000,"250000"]}]}}`))
					return
				}
				_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"value":[1732800000,"1000"]}]}}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"value":[1732800000,"5"]}]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	pricingFile := filepath.Join(dir, "pricing.json")
	if err := os.WriteFile(pricingFile, []byte(`{
		"currency":{"usd_to_inr":84.0},
		"unit_rates_usd_per_month":{"per_1000_active_series":8.0,"per_gb_logs_ingested":0.5,"per_gb_traces_ingested":0.5,"avg_span_bytes":1200},
		"gate_thresholds":{"max_label_cardinality":150,"max_delta_series_pct":25.0,"max_delta_series_abs":500,"max_monthly_tax_inr":15000.0}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}

	basePath := filepath.Join(dir, "base.json")
	headGoodPath := filepath.Join(dir, "head_good.json")
	headBadPath := filepath.Join(dir, "head_bad.json")

	var out, errBuf bytes.Buffer
	if code := runCheck([]string{"--prom-url", srv.URL, "--snapshot-out", basePath}, &out, &errBuf); code != 0 {
		t.Fatalf("snapshot base failed (%d): %s", code, errBuf.String())
	}
	if code := runCheck([]string{"--prom-url", srv.URL, "--snapshot-out", headGoodPath}, &out, &errBuf); code != 0 {
		t.Fatalf("snapshot headGood failed (%d): %s", code, errBuf.String())
	}

	isBad.Store(true)
	if code := runCheck([]string{"--prom-url", srv.URL, "--snapshot-out", headBadPath}, &out, &errBuf); code != 0 {
		t.Fatalf("snapshot headBad failed (%d): %s", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runCheck([]string{"--pricing", pricingFile, "--base-file", basePath, "--head-file", headGoodPath}, &out, &errBuf); code != 0 {
		t.Fatalf("expected PASS (0), got %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "[PASS]") {
		t.Fatalf("expected PASS in output:\n%s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runCheck([]string{"--pricing", pricingFile, "--base-file", basePath, "--head-file", headBadPath}, &out, &errBuf); code != 1 {
		t.Fatalf("expected BLOCK (1), got %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "MERGE BLOCKED") || !strings.Contains(out.String(), "user_id") {
		t.Fatalf("expected MERGE BLOCKED and user_id in output:\n%s", out.String())
	}
}

func TestGuardTickQuarantineAndRollback(t *testing.T) {
	promSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/status/tsdb":
			_, _ = w.Write([]byte(`{"status":"success","data":{"headStats":{"numSeries":2000},"labelValueCountByLabelName":[{"name":"user_id","value":800},{"name":"service","value":1}]}}`))
		case "/api/v1/query":
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer promSrv.Close()

	var alloyStatus atomic.Int32
	alloyStatus.Store(http.StatusOK)
	alloySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(int(alloyStatus.Load()))
	}))
	defer alloySrv.Close()

	var annCalled atomic.Bool
	grafSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/annotations" {
			annCalled.Store(true)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer grafSrv.Close()

	dir := t.TempDir()
	tmplPath := filepath.Join(dir, "config.alloy.tmpl")
	cfgPath := filepath.Join(dir, "config.alloy")
	_ = os.WriteFile(tmplPath, []byte(`{{- if .DropRegex }}rule { regex = "{{ .DropRegex }}" }{{- end }}`), 0o644)
	_ = os.WriteFile(cfgPath, []byte("initial"), 0o644)

	var cfg pricing.Config
	cfg.Currency.USDToINR = 84.0
	cfg.UnitRates.Per1000ActiveSeries = 8.0
	cfg.GateThresholds.MaxLabelCardinality = 150

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	m := grafana.NewMetrics()
	q := make(map[string]int64)

	guardTick(context.Background(), collector.NewClient(promSrv.URL), alloy.NewReconciler(tmplPath, cfgPath, alloySrv.URL, logger), grafana.NewAnnotator(grafSrv.URL), m, cfg, q, logger)

	if !annCalled.Load() {
		t.Fatalf("expected grafana annotation on successful quarantine")
	}
	if q["user_id"] != 800 {
		t.Fatalf("expected user_id quarantined, got %v", q)
	}

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, req)
	if !strings.Contains(w.Body.String(), "canarytax_active_quarantines 1") {
		t.Fatalf("expected active_quarantines=1 in:\n%s", w.Body.String())
	}
}
