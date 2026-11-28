package pricing

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/canarytax/canarytax/internal/collector"
)

func TestLoadAndCalculate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pricing.json")
	if err := os.WriteFile(path, []byte(`{
		"currency": {"usd_to_inr": 84.0},
		"unit_rates_usd_per_month": {
			"per_1000_active_series": 8.0,
			"per_gb_logs_ingested": 0.5,
			"per_gb_traces_ingested": 0.5,
			"avg_span_bytes": 1200
		},
		"gate_thresholds": {
			"max_label_cardinality": 150,
			"max_delta_series_pct": 25.0,
			"max_delta_series_abs": 500,
			"max_monthly_tax_inr": 15000.0
		}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}

	base := collector.TSDBSnapshot{TotalSeries: 1000}
	head := collector.TSDBSnapshot{TotalSeries: 11000}
	cost := Calculate(base, head, cfg)

	if math.Abs(cost.DeltaMonthlyUSD-80.0) > 0.01 {
		t.Fatalf("expected $80 delta, got %.4f", cost.DeltaMonthlyUSD)
	}
	if math.Abs(cost.DeltaMonthlyINR-6720.0) > 0.5 {
		t.Fatalf("expected ₹6720 delta, got %.2f", cost.DeltaMonthlyINR)
	}
}
