package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFaultModes(t *testing.T) {
	handler := workerHandler()
	request := func(method, path string) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(method, path, nil))
		return recorder
	}

	assertProbes := func(databaseUp bool, wantFailed ...string) {
		t.Helper()
		response := request(http.MethodGet, "/metrics")
		if response.Code != http.StatusOK {
			t.Fatalf("metrics returned %d", response.Code)
		}
		body := response.Body.String()
		databaseValue := "0"
		if databaseUp {
			databaseValue = "1"
		}
		if !strings.Contains(body, "\npayment_worker_database_up "+databaseValue+"\n") {
			t.Fatalf("database probe did not report %s", databaseValue)
		}

		failed := make(map[string]bool, len(wantFailed))
		for _, operation := range wantFailed {
			failed[operation] = true
		}
		for _, operation := range operations {
			value := "1"
			if failed[operation] {
				value = "0"
			}
			line := `payment_worker_operation_up{operation="` + operation + `"} ` + value
			if !strings.Contains(body, "\n"+line+"\n") {
				t.Errorf("missing probe result %q", line)
			}
		}
	}

	setFault := func(mode string, wantStatus int) {
		t.Helper()
		response := request(http.MethodPost, "/fault?mode="+mode)
		if response.Code != wantStatus {
			t.Fatalf("setting fault %q returned %d, want %d", mode, response.Code, wantStatus)
		}
	}

	assertProbes(true)
	setFault("database", http.StatusNoContent)
	assertProbes(false, operations...)
	setFault("authorize", http.StatusNoContent)
	assertProbes(true, "authorize")
	setFault("unknown", http.StatusBadRequest)
	assertProbes(true, "authorize")
	setFault("none", http.StatusNoContent)
	assertProbes(true)
}
