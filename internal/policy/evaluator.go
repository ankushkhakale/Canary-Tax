package policy

import (
	"fmt"
	"sort"

	"github.com/canarytax/canarytax/internal/collector"
)

type Thresholds struct {
	MaxLabelCardinality int64
	MaxDeltaSeriesPct   float64
	MaxDeltaSeriesAbs   int64
	MaxMonthlyTaxINR    float64
}

type LabelOffender struct {
	LabelName   string
	BaseValues  int64
	HeadValues  int64
	DeltaValues int64
	Protected   bool
}

type Evaluation struct {
	DeltaSeries         int64
	DeltaSeriesPct      float64
	OffendingLabels     []LabelOffender
	SuggestedDropLabels []string
	Blocked             bool
	BlockReasons        []string
}

func Evaluate(base, head collector.TSDBSnapshot, projectedTaxINR float64, t Thresholds) Evaluation {
	ev := Evaluation{
		DeltaSeries: head.TotalSeries - base.TotalSeries,
	}
	if base.TotalSeries > 0 {
		ev.DeltaSeriesPct = (float64(ev.DeltaSeries) / float64(base.TotalSeries)) * 100.0
	}

	for label, headVal := range head.ValuesByLabel {
		baseVal := base.ValuesByLabel[label]
		if headVal > t.MaxLabelCardinality && headVal > baseVal {
			protected := IsProtected(label)
			ev.OffendingLabels = append(ev.OffendingLabels, LabelOffender{
				LabelName:   label,
				BaseValues:  baseVal,
				HeadValues:  headVal,
				DeltaValues: headVal - baseVal,
				Protected:   protected,
			})
			if !protected {
				ev.SuggestedDropLabels = append(ev.SuggestedDropLabels, label)
			}
		}
	}

	sort.Slice(ev.OffendingLabels, func(i, j int) bool {
		if ev.OffendingLabels[i].DeltaValues != ev.OffendingLabels[j].DeltaValues {
			return ev.OffendingLabels[i].DeltaValues > ev.OffendingLabels[j].DeltaValues
		}
		return ev.OffendingLabels[i].LabelName < ev.OffendingLabels[j].LabelName
	})
	sort.Strings(ev.SuggestedDropLabels)

	if len(ev.SuggestedDropLabels) > 0 {
		ev.Blocked = true
		ev.BlockReasons = append(ev.BlockReasons,
			fmt.Sprintf("unbounded non-protected label(s) exceeded %d values: %v", t.MaxLabelCardinality, ev.SuggestedDropLabels))
	}
	if base.TotalSeries > 0 && ev.DeltaSeriesPct > t.MaxDeltaSeriesPct {
		ev.Blocked = true
		ev.BlockReasons = append(ev.BlockReasons,
			fmt.Sprintf("active series jumped +%.1f%% (limit +%.1f%%)", ev.DeltaSeriesPct, t.MaxDeltaSeriesPct))
	}
	if t.MaxDeltaSeriesAbs > 0 && ev.DeltaSeries > t.MaxDeltaSeriesAbs {
		ev.Blocked = true
		ev.BlockReasons = append(ev.BlockReasons,
			fmt.Sprintf("active series increased by +%d (limit +%d)", ev.DeltaSeries, t.MaxDeltaSeriesAbs))
	}
	if t.MaxMonthlyTaxINR > 0 && projectedTaxINR > t.MaxMonthlyTaxINR {
		ev.Blocked = true
		ev.BlockReasons = append(ev.BlockReasons,
			fmt.Sprintf("projected monthly telemetry tax ₹%.0f exceeds budget ₹%.0f", projectedTaxINR, t.MaxMonthlyTaxINR))
	}

	return ev
}
