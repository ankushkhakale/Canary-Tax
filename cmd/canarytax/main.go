package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/canarytax/canarytax/internal/alloy"
	"github.com/canarytax/canarytax/internal/collector"
	"github.com/canarytax/canarytax/internal/gitblame"
	"github.com/canarytax/canarytax/internal/grafana"
	"github.com/canarytax/canarytax/internal/policy"
	"github.com/canarytax/canarytax/internal/pricing"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: canarytax <check|guard> [flags]")
		os.Exit(2)
	}

	switch os.Args[1] {
	case "check":
		os.Exit(runCheck(os.Args[2:], os.Stdout, os.Stderr))
	case "guard":
		os.Exit(runGuard(os.Args[2:], os.Stdout, os.Stderr))
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n", os.Args[1])
		os.Exit(2)
	}
}

func runCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)

	promURL := fs.String("prom-url", "http://localhost:9090", "Prometheus base URL")
	pricingPath := fs.String("pricing", "pricing.json", "Path to pricing.json")
	snapshotOut := fs.String("snapshot-out", "", "Capture live TSDB snapshot to file and exit")
	baseFile := fs.String("base-file", "", "Path to baseline TSDB snapshot JSON")
	headFile := fs.String("head-file", "", "Path to candidate PR TSDB snapshot JSON")
	format := fs.String("format", "both", "Output format: terminal, markdown, or both")
	baseCommit := fs.String("commit", "", "Override commit SHA")
	author := fs.String("author", "", "Override commit author")
	branch := fs.String("branch", "", "Override branch name")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	client := collector.NewClient(*promURL)

	if *snapshotOut != "" {
		snap, err := client.FetchTSDB(ctx)
		if err != nil {
			fmt.Fprintf(stderr, "error: fetch tsdb snapshot: %v\n", err)
			return 2
		}
		if err := collector.SaveSnapshot(*snapshotOut, snap); err != nil {
			fmt.Fprintf(stderr, "error: save snapshot: %v\n", err)
			return 2
		}
		fmt.Fprintf(stdout, "saved snapshot to %s (series=%d)\n", *snapshotOut, snap.TotalSeries)
		return 0
	}

	if *baseFile == "" || *headFile == "" {
		fmt.Fprintln(stderr, "error: --base-file and --head-file are required (or use --snapshot-out)")
		return 2
	}

	baseSnap, err := collector.LoadSnapshot(*baseFile)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	headSnap, err := collector.LoadSnapshot(*headFile)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	cfg, err := pricing.LoadConfig(*pricingPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	cost := pricing.Calculate(baseSnap, headSnap, cfg)
	eval := policy.Evaluate(baseSnap, headSnap, cost.DeltaMonthlyINR, cfg.Thresholds())
	commit := gitblame.ReadCommitInfo(".")
	if *baseCommit != "" {
		commit.SHA = *baseCommit
	}
	if *author != "" {
		commit.Author = *author
	}
	if *branch != "" {
		commit.Branch = *branch
	}

	receipt := gitblame.BillReceipt{
		Commit: commit,
		Base:   baseSnap,
		Head:   headSnap,
		Eval:   eval,
		Cost:   cost,
	}

	switch *format {
	case "terminal":
		fmt.Fprint(stdout, gitblame.RenderTerminal(receipt))
	case "markdown":
		fmt.Fprint(stdout, gitblame.RenderMarkdown(receipt))
	default:
		fmt.Fprint(stdout, gitblame.RenderTerminal(receipt))
		fmt.Fprintln(stdout)
		fmt.Fprint(stdout, gitblame.RenderMarkdown(receipt))
	}

	if eval.Blocked {
		return 1
	}
	return 0
}

func runGuard(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("guard", flag.ContinueOnError)
	fs.SetOutput(stderr)

	promURL := fs.String("prom-url", "http://localhost:9090", "Prometheus base URL")
	alloyURL := fs.String("alloy-url", "http://localhost:12345", "Grafana Alloy base URL")
	grafanaURL := fs.String("grafana-url", "http://localhost:3000", "Grafana base URL")
	tmplPath := fs.String("tmpl", "deploy/alloy/config.alloy.tmpl", "Path to config.alloy.tmpl")
	configPath := fs.String("config", "/etc/alloy/config.alloy", "Path to live config.alloy")
	pricingPath := fs.String("pricing", "pricing.json", "Path to pricing.json")
	interval := fs.Duration("interval", 10*time.Second, "TSDB poll interval")
	metricsAddr := fs.String("metrics-addr", ":9101", "Listen address for CanaryTax /metrics")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	logger := slog.New(slog.NewJSONHandler(stdout, nil))
	cfg, err := pricing.LoadConfig(*pricingPath)
	if err != nil {
		logger.Error("load pricing config failed", slog.String("error", err.Error()))
		return 2
	}

	promClient := collector.NewClient(*promURL)
	rec := alloy.NewReconciler(*tmplPath, *configPath, *alloyURL, logger)
	ann := grafana.NewAnnotator(*grafanaURL)
	metrics := grafana.NewMetrics()

	srv := &http.Server{
		Addr:              *metricsAddr,
		Handler:           metrics.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("metrics server failed", slog.String("error", err.Error()))
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	quarantined := make(map[string]int64)
	logger.Info("canarytax guard started", slog.Duration("interval", *interval), slog.String("metrics_addr", *metricsAddr))

	ticker := time.NewTicker(*interval)
	defer ticker.Stop()

	guardTick(ctx, promClient, rec, ann, metrics, cfg, quarantined, logger)
	for {
		select {
		case <-ctx.Done():
			_ = srv.Shutdown(context.Background())
			return 0
		case <-ticker.C:
			guardTick(ctx, promClient, rec, ann, metrics, cfg, quarantined, logger)
		}
	}
}

func guardTick(
	ctx context.Context,
	promClient *collector.Client,
	rec *alloy.Reconciler,
	ann *grafana.Annotator,
	metrics *grafana.Metrics,
	cfg pricing.Config,
	quarantined map[string]int64,
	logger *slog.Logger,
) {
	tickCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	snap, err := promClient.FetchTSDB(tickCtx)
	if err != nil {
		logger.Warn("tsdb poll failed", slog.String("error", err.Error()))
		return
	}

	maxCard := cfg.GateThresholds.MaxLabelCardinality
	var newlyDetected []string
	for label, count := range snap.ValuesByLabel {
		if count > maxCard && !policy.IsProtected(label) {
			if _, exists := quarantined[label]; !exists {
				newlyDetected = append(newlyDetected, label)
			}
			if count > quarantined[label] {
				quarantined[label] = count
			}
		}
	}
	if len(newlyDetected) == 0 {
		return
	}

	sort.Strings(newlyDetected)
	allDrop := make([]string, 0, len(quarantined))
	var seriesSaved int64
	for label, count := range quarantined {
		allDrop = append(allDrop, label)
		seriesSaved += count
	}
	sort.Strings(allDrop)

	changed, err := rec.Reconcile(tickCtx, allDrop)
	if err != nil {
		metrics.IncRollbacks()
		for _, lbl := range newlyDetected {
			delete(quarantined, lbl)
		}
		logger.Error("quarantine reload failed and rolled back", slog.String("error", err.Error()))
		return
	}

	savingsUSD := (float64(seriesSaved) / 1000.0) * cfg.UnitRates.Per1000ActiveSeries
	savingsINR := savingsUSD * cfg.Currency.USDToINR
	metrics.UpdateQuarantine(len(allDrop), seriesSaved, savingsINR)

	if changed {
		msg := fmt.Sprintf("CanaryTax quarantined label(s): %s (est. %d series, ₹%.0f/mo saved)",
			strings.Join(newlyDetected, ", "), seriesSaved, savingsINR)
		logger.Info("quarantine applied", slog.String("labels", strings.Join(allDrop, ",")), slog.Float64("savings_inr", savingsINR))
		if err := ann.PostQuarantine(tickCtx, msg, newlyDetected); err != nil {
			logger.Warn("grafana annotation failed", slog.String("error", err.Error()))
		}
	}
}
