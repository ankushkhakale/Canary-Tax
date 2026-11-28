package gitblame

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/canarytax/canarytax/internal/collector"
	"github.com/canarytax/canarytax/internal/policy"
	"github.com/canarytax/canarytax/internal/pricing"
)

type CommitInfo struct {
	SHA    string
	Author string
	Branch string
}

type BillReceipt struct {
	Commit CommitInfo
	Base   collector.TSDBSnapshot
	Head   collector.TSDBSnapshot
	Eval   policy.Evaluation
	Cost   pricing.CostBreakdown
}

func ReadCommitInfo(dir string) CommitInfo {
	info := CommitInfo{SHA: "unknown", Author: "unknown", Branch: "unknown"}

	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		if dir != "" {
			cmd.Dir = dir
		}
		out, err := cmd.Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}

	if sha := run("rev-parse", "--short", "HEAD"); sha != "" {
		info.SHA = sha
	}
	if author := run("log", "-1", "--format=%an"); author != "" {
		info.Author = author
	}
	if branch := run("rev-parse", "--abbrev-ref", "HEAD"); branch != "" {
		info.Branch = branch
	}
	return info
}

func (r BillReceipt) Verdict() string {
	if r.Eval.Blocked {
		return "MERGE BLOCKED"
	}
	return "PASS"
}

func (r BillReceipt) AlloySnippet() string {
	if len(r.Eval.SuggestedDropLabels) == 0 {
		return ""
	}
	regex := "^(" + strings.Join(r.Eval.SuggestedDropLabels, "|") + ")$"
	return fmt.Sprintf("rule {\n  action = \"labeldrop\"\n  regex  = %q\n}", regex)
}

func RenderTerminal(r BillReceipt) string {
	var b strings.Builder
	b.WriteString("============================================================\n")
	fmt.Fprintf(&b, " CANARYTAX PR TELEMETRY BILL RECEIPT  [%s]\n", r.Verdict())
	b.WriteString("============================================================\n")
	fmt.Fprintf(&b, " Commit : %s (%s) by %s\n", r.Commit.SHA, r.Commit.Branch, r.Commit.Author)
	fmt.Fprintf(&b, " Series : %d -> %d (%+d / %+.1f%%)\n", r.Base.TotalSeries, r.Head.TotalSeries, r.Eval.DeltaSeries, r.Eval.DeltaSeriesPct)
	fmt.Fprintf(&b, " Logs   : %+.2f GB/mo\n", r.Cost.DeltaLogGBMo)
	fmt.Fprintf(&b, " Traces : %+.2f GB/mo\n", r.Cost.DeltaTraceGBMo)
	fmt.Fprintf(&b, " Tax    : %+.0f INR/mo (%+.2f USD/mo)\n", r.Cost.DeltaMonthlyINR, r.Cost.DeltaMonthlyUSD)

	if len(r.Eval.OffendingLabels) > 0 {
		b.WriteString("------------------------------------------------------------\n")
		b.WriteString(" Offending Labels:\n")
		for _, o := range r.Eval.OffendingLabels {
			tag := "DROP_CANDIDATE"
			if o.Protected {
				tag = "PROTECTED_REVIEW_ONLY"
			}
			fmt.Fprintf(&b, "   - %-16s %d -> %d (%+d) [%s]\n", o.LabelName, o.BaseValues, o.HeadValues, o.DeltaValues, tag)
		}
	}
	if len(r.Eval.BlockReasons) > 0 {
		b.WriteString("------------------------------------------------------------\n")
		b.WriteString(" Block Reasons:\n")
		for _, reason := range r.Eval.BlockReasons {
			fmt.Fprintf(&b, "   * %s\n", reason)
		}
	}
	if snippet := r.AlloySnippet(); snippet != "" {
		b.WriteString("------------------------------------------------------------\n")
		b.WriteString(" Suggested Alloy Quarantine Rule:\n")
		b.WriteString(snippet + "\n")
	}
	b.WriteString("============================================================\n")
	return b.String()
}

func RenderMarkdown(r BillReceipt) string {
	var b strings.Builder
	fmt.Fprintf(&b, "### CanaryTax PR Telemetry Bill Receipt — `%s`\n\n", r.Verdict())
	fmt.Fprintf(&b, "- **Commit:** `%s` (`%s`) by **%s**\n\n", r.Commit.SHA, r.Commit.Branch, r.Commit.Author)
	b.WriteString("| Signal | Baseline | Candidate PR | Delta |\n")
	b.WriteString("| :--- | ---: | ---: | ---: |\n")
	fmt.Fprintf(&b, "| Active Series | %d | %d | %+d (%+.1f%%) |\n", r.Base.TotalSeries, r.Head.TotalSeries, r.Eval.DeltaSeries, r.Eval.DeltaSeriesPct)
	fmt.Fprintf(&b, "| Log Ingestion | %.2f B/s | %.2f B/s | %+.2f GB/mo |\n", r.Base.LokiBytesPerS, r.Head.LokiBytesPerS, r.Cost.DeltaLogGBMo)
	fmt.Fprintf(&b, "| Trace Ingestion | %.2f spans/s | %.2f spans/s | %+.2f GB/mo |\n", r.Base.TempoSpansPerS, r.Head.TempoSpansPerS, r.Cost.DeltaTraceGBMo)
	fmt.Fprintf(&b, "| Projected Monthly Cost | ₹%.0f ($%.2f) | ₹%.0f ($%.2f) | **%+0.f INR/mo (%+.2f USD/mo)** |\n",
		r.Cost.BaseMonthlyINR, r.Cost.BaseMonthlyUSD, r.Cost.HeadMonthlyINR, r.Cost.HeadMonthlyUSD, r.Cost.DeltaMonthlyINR, r.Cost.DeltaMonthlyUSD)

	if len(r.Eval.OffendingLabels) > 0 {
		b.WriteString("\n**Offending Labels:**\n")
		for _, o := range r.Eval.OffendingLabels {
			b.WriteString(fmt.Sprintf("- `%s`: %d -> %d unique values (protected=%v)\n", o.LabelName, o.BaseValues, o.HeadValues, o.Protected))
		}
	}
	if snippet := r.AlloySnippet(); snippet != "" {
		b.WriteString("\n**Suggested Alloy `labeldrop`:**\n```hcl\n" + snippet + "\n```\n")
	}
	return b.String()
}
