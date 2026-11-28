package gitblame

import (
	"strings"
	"testing"

	"github.com/canarytax/canarytax/internal/collector"
	"github.com/canarytax/canarytax/internal/policy"
	"github.com/canarytax/canarytax/internal/pricing"
)

func TestRenderTerminalAndMarkdown(t *testing.T) {
	r := BillReceipt{
		Commit: CommitInfo{SHA: "abc1234", Author: "dev", Branch: "feat/bad-pr"},
		Base:   collector.TSDBSnapshot{TotalSeries: 100},
		Head:   collector.TSDBSnapshot{TotalSeries: 2500},
		Eval: policy.Evaluation{
			DeltaSeries:         2400,
			DeltaSeriesPct:      2400.0,
			SuggestedDropLabels: []string{"user_id"},
			OffendingLabels:     []policy.LabelOffender{{LabelName: "user_id", BaseValues: 0, HeadValues: 1200, DeltaValues: 1200}},
			Blocked:             true,
			BlockReasons:        []string{"unbounded label user_id"},
		},
		Cost: pricing.CostBreakdown{DeltaMonthlyINR: 1612.8, DeltaMonthlyUSD: 19.2},
	}

	term := RenderTerminal(r)
	if !strings.Contains(term, "MERGE BLOCKED") || !strings.Contains(term, "user_id") || !strings.Contains(term, "labeldrop") {
		t.Fatalf("unexpected terminal output:\n%s", term)
	}

	md := RenderMarkdown(r)
	if !strings.Contains(md, "MERGE BLOCKED") || !strings.Contains(md, "```hcl") {
		t.Fatalf("unexpected markdown output:\n%s", md)
	}
}
