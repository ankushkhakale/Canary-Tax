package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHealthzAndOrders(t *testing.T) {
	a := newApp("", "", slog.New(slog.NewJSONHandler(io.Discard, nil)))
	srv := httptest.NewServer(a.routes())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	resp, err = http.Get(srv.URL + "/api/orders")
	if err != nil {
		t.Fatalf("GET /api/orders: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
}

func TestChaosCardinalityAndExemplar(t *testing.T) {
	a := newApp("", "", slog.New(slog.NewJSONHandler(io.Discard, nil)))
	srv := httptest.NewServer(a.routes())
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/chaos/mode?cardinality=on", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /chaos/mode: %v", err)
	}
	var state chaosResponse
	if err := json.NewDecoder(resp.Body).Decode(&state); err != nil {
		t.Fatalf("decode chaos response: %v", err)
	}
	_ = resp.Body.Close()
	if !state.Cardinality {
		t.Fatalf("expected cardinality=true")
	}

	for i := 0; i < 3; i++ {
		r, err := http.Post(srv.URL+"/api/checkout", "application/json", nil)
		if err != nil {
			t.Fatalf("POST /api/checkout: %v", err)
		}
		_ = r.Body.Close()
	}

	mResp, err := http.Get(srv.URL + "/metrics")
	if err != nil {
		t.Fatalf("GET /metrics: %v", err)
	}
	if ct := mResp.Header.Get("Content-Type"); ct != "application/openmetrics-text; version=1.0.0; charset=utf-8" {
		t.Fatalf("unexpected Content-Type: %q", ct)
	}
	bodyBytes, _ := io.ReadAll(mResp.Body)
	_ = mResp.Body.Close()
	body := string(bodyBytes)

	if !strings.Contains(body, `user_id="usr-`) {
		t.Fatalf("expected user_id label in metrics, got:\n%s", body)
	}
	if !strings.Contains(body, `# {trace_id="`) {
		t.Fatalf("expected OpenMetrics exemplar trace_id in metrics, got:\n%s", body)
	}
	if !strings.HasSuffix(body, "# EOF\n") {
		t.Fatalf("expected OpenMetrics # EOF suffix")
	}
}

func TestChaosErrorsAndOTLPExport(t *testing.T) {
	otlpCh := make(chan string, 10)
	otlpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		otlpCh <- string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer otlpSrv.Close()

	logCh := make(chan string, 10)
	logSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		logCh <- string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer logSrv.Close()

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	a := newApp(otlpSrv.URL, logSrv.URL, logger)
	srv := httptest.NewServer(a.routes())
	defer srv.Close()

	_, err := http.Post(srv.URL+"/chaos/mode?errors=on", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /chaos/mode: %v", err)
	}

	fiveHundreds := 0
	for i := 0; i < 20; i++ {
		r, err := http.Post(srv.URL+"/api/checkout", "application/json", nil)
		if err != nil {
			t.Fatalf("POST /api/checkout: %v", err)
		}
		if r.StatusCode == http.StatusInternalServerError {
			fiveHundreds++
		}
		_ = r.Body.Close()
	}
	if fiveHundreds != 2 {
		t.Fatalf("expected 2 HTTP 500s out of 20 (10%%), got %d", fiveHundreds)
	}
	if !strings.Contains(logBuf.String(), `"level":"ERROR"`) || !strings.Contains(logBuf.String(), `"trace_id"`) {
		t.Fatalf("expected ERROR JSON log with trace_id, got:\n%s", logBuf.String())
	}

	select {
	case payload := <-otlpCh:
		if !strings.Contains(payload, `"code":2`) {
			t.Fatalf("expected OTLP error span status code 2 in payload: %s", payload)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for OTLP trace batch")
	}

	select {
	case logPayload := <-logCh:
		if !strings.Contains(logPayload, `"severityText":"ERROR"`) {
			t.Fatalf("expected OTLP ERROR log in payload: %s", logPayload)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for OTLP log batch")
	}
}
