package grafana

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPostQuarantineAnnotation(t *testing.T) {
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/annotations" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	ann := NewAnnotator(srv.URL)
	if err := ann.PostQuarantine(context.Background(), "quarantined user_id", []string{"user_id"}); err != nil {
		t.Fatalf("PostQuarantine: %v", err)
	}
	if !strings.Contains(gotBody, `"canarytax"`) || !strings.Contains(gotBody, `"quarantine"`) {
		t.Fatalf("expected canarytax and quarantine tags, got: %s", gotBody)
	}
}

func TestMetricsHandler(t *testing.T) {
	m := NewMetrics()
	m.UpdateQuarantine(1, 2400, 1612.80)
	m.IncRollbacks()

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, req)

	body := rec.Body.String()
	for _, want := range []string{
		"canarytax_active_quarantines 1",
		"canarytax_estimated_series_saved 2400",
		"canarytax_estimated_monthly_savings_inr 1612.80",
		"canarytax_reload_rollbacks_total 1",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %q in metrics output:\n%s", want, body)
		}
	}
}
