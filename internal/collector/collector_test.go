package collector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestFetchTSDBAndSaveLoad(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/status/tsdb":
			_, _ = w.Write([]byte(`{
				"status": "success",
				"data": {
					"headStats": {"numSeries": 2400},
					"seriesCountByMetricName": [{"name": "http_requests_total", "value": 2100}],
					"labelValueCountByLabelName": [{"name": "user_id", "value": 950}, {"name": "service", "value": 2}]
				}
			}`))
		case "/api/v1/query":
			q := r.URL.Query().Get("query")
			if strings.Contains(q, "loki_distributor") {
				_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"value":[1732800000,"102400"]}]}}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"value":[1732800000,"12.5"]}]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL)
	snap, err := c.FetchTSDB(context.Background())
	if err != nil {
		t.Fatalf("FetchTSDB failed: %v", err)
	}
	if snap.TotalSeries != 2400 {
		t.Fatalf("expected 2400 series, got %d", snap.TotalSeries)
	}
	if snap.ValuesByLabel["user_id"] != 950 {
		t.Fatalf("expected user_id=950, got %d", snap.ValuesByLabel["user_id"])
	}
	if snap.LokiBytesPerS != 102400 || snap.TempoSpansPerS != 12.5 {
		t.Fatalf("unexpected rates: loki=%v tempo=%v", snap.LokiBytesPerS, snap.TempoSpansPerS)
	}

	path := filepath.Join(t.TempDir(), "snap.json")
	if err := SaveSnapshot(path, snap); err != nil {
		t.Fatalf("SaveSnapshot: %v", err)
	}
	loaded, err := LoadSnapshot(path)
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}
	if loaded.TotalSeries != snap.TotalSeries || loaded.ValuesByLabel["user_id"] != 950 {
		t.Fatalf("loaded snapshot mismatch: %+v", loaded)
	}
}
