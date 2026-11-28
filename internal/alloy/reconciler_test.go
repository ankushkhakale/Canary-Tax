package alloy

import (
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
)

const sampleTemplate = `prometheus.relabel "canarytax_guard" {
{{- if .DropRegex }}
  rule {
    action = "labeldrop"
    regex  = "{{ .DropRegex }}"
  }
{{- end }}
  forward_to = []
}
`

func TestReconcileSuccess200(t *testing.T) {
	var reloadCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/-/reload" && r.Method == http.MethodPost {
			reloadCount.Add(1)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	dir := t.TempDir()
	tmplPath := filepath.Join(dir, "config.alloy.tmpl")
	cfgPath := filepath.Join(dir, "config.alloy")

	if err := os.WriteFile(tmplPath, []byte(sampleTemplate), 0o644); err != nil {
		t.Fatal(err)
	}
	initial := "prometheus.relabel \"canarytax_guard\" {\n  forward_to = []\n}\n"
	if err := os.WriteFile(cfgPath, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := NewReconciler(tmplPath, cfgPath, srv.URL, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	changed, err := rec.Reconcile(context.Background(), []string{"user_id"})
	if err != nil {
		t.Fatalf("expected 200 reconcile to succeed, got: %v", err)
	}
	if !changed {
		t.Fatalf("expected changed=true")
	}
	if reloadCount.Load() != 1 {
		t.Fatalf("expected 1 reload call, got %d", reloadCount.Load())
	}

	updated, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(updated), `regex  = "^(user_id)$"`) {
		t.Fatalf("expected labeldrop rule in config, got:\n%s", string(updated))
	}
	bak, err := os.ReadFile(cfgPath + ".bak")
	if err != nil || string(bak) != initial {
		t.Fatalf("expected backup file with initial content, got err=%v", err)
	}
}

func TestReconcileRollbackOn400(t *testing.T) {
	var reloadCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := reloadCount.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("invalid alloy block syntax"))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	dir := t.TempDir()
	tmplPath := filepath.Join(dir, "config.alloy.tmpl")
	cfgPath := filepath.Join(dir, "config.alloy")

	if err := os.WriteFile(tmplPath, []byte(sampleTemplate), 0o644); err != nil {
		t.Fatal(err)
	}
	initial := "initial_valid_config\n"
	if err := os.WriteFile(cfgPath, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := NewReconciler(tmplPath, cfgPath, srv.URL, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	_, err := rec.Reconcile(context.Background(), []string{"user_id"})
	if err == nil {
		t.Fatalf("expected error on HTTP 400 reload")
	}
	if !strings.Contains(err.Error(), "invalid alloy block syntax") {
		t.Fatalf("expected exact Alloy error in returned error, got: %v", err)
	}
	if reloadCount.Load() != 2 {
		t.Fatalf("expected 2 reload calls (initial + rollback), got %d", reloadCount.Load())
	}

	restored, _ := os.ReadFile(cfgPath)
	if string(restored) != initial {
		t.Fatalf("expected config rolled back to %q, got %q", initial, string(restored))
	}
}
