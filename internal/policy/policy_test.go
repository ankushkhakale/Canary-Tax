package policy

import (
	"testing"

	"github.com/canarytax/canarytax/internal/collector"
)

func TestProtectedLabelsImmutable(t *testing.T) {
	required := []string{
		"__name__", "job", "instance", "service", "env", "namespace", "pod",
		"status_code", "http_method", "level", "le", "quantile", "handler", "method", "code",
	}
	for _, lbl := range required {
		if !IsProtected(lbl) {
			t.Fatalf("protected label %q must be in ProtectedLabels", lbl)
		}
	}
	if IsProtected("user_id") {
		t.Fatalf("user_id must not be protected")
	}
}

func TestEvaluateBlocksUnboundedLabelAndProtectsAllowlist(t *testing.T) {
	base := collector.TSDBSnapshot{
		TotalSeries:   100,
		ValuesByLabel: map[string]int64{"service": 1, "status_code": 2},
	}
	head := collector.TSDBSnapshot{
		TotalSeries:   1500,
		ValuesByLabel: map[string]int64{"service": 1, "status_code": 200, "user_id": 1200},
	}
	th := Thresholds{
		MaxLabelCardinality: 150,
		MaxDeltaSeriesPct:   25.0,
		MaxDeltaSeriesAbs:   500,
		MaxMonthlyTaxINR:    15000,
	}

	ev := Evaluate(base, head, 1200, th)
	if !ev.Blocked {
		t.Fatalf("expected evaluation to block")
	}
	if len(ev.SuggestedDropLabels) != 1 || ev.SuggestedDropLabels[0] != "user_id" {
		t.Fatalf("expected only user_id in SuggestedDropLabels, got %v", ev.SuggestedDropLabels)
	}
}
