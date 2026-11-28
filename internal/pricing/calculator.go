package pricing

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/canarytax/canarytax/internal/collector"
	"github.com/canarytax/canarytax/internal/policy"
)

const secondsPerMonth = 2592000.0
const bytesPerGB = 1024.0 * 1024.0 * 1024.0

type Config struct {
	Currency struct {
		USDToINR float64 `json:"usd_to_inr"`
	} `json:"currency"`
	UnitRates struct {
		Per1000ActiveSeries float64 `json:"per_1000_active_series"`
		PerGBLogsIngested   float64 `json:"per_gb_logs_ingested"`
		PerGBTracesIngested float64 `json:"per_gb_traces_ingested"`
		AvgSpanBytes        float64 `json:"avg_span_bytes"`
	} `json:"unit_rates_usd_per_month"`
	GateThresholds struct {
		MaxLabelCardinality int64   `json:"max_label_cardinality"`
		MaxDeltaSeriesPct   float64 `json:"max_delta_series_pct"`
		MaxDeltaSeriesAbs   int64   `json:"max_delta_series_abs"`
		MaxMonthlyTaxINR    float64 `json:"max_monthly_tax_inr"`
	} `json:"gate_thresholds"`
}

func (c Config) Thresholds() policy.Thresholds {
	return policy.Thresholds{
		MaxLabelCardinality: c.GateThresholds.MaxLabelCardinality,
		MaxDeltaSeriesPct:   c.GateThresholds.MaxDeltaSeriesPct,
		MaxDeltaSeriesAbs:   c.GateThresholds.MaxDeltaSeriesAbs,
		MaxMonthlyTaxINR:    c.GateThresholds.MaxMonthlyTaxINR,
	}
}

type CostBreakdown struct {
	BaseMonthlyUSD  float64
	BaseMonthlyINR  float64
	HeadMonthlyUSD  float64
	HeadMonthlyINR  float64
	DeltaMonthlyUSD float64
	DeltaMonthlyINR float64
	DeltaLogGBMo    float64
	DeltaTraceGBMo  float64
}

func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read pricing config %s: %w", path, err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("decode pricing config %s: %w", path, err)
	}
	if cfg.UnitRates.AvgSpanBytes <= 0 {
		cfg.UnitRates.AvgSpanBytes = 1200
	}
	if cfg.Currency.USDToINR <= 0 {
		cfg.Currency.USDToINR = 84.0
	}
	return cfg, nil
}

func (c Config) monthlyCostUSD(s collector.TSDBSnapshot) (usd, logGB, traceGB float64) {
	seriesUSD := (float64(s.TotalSeries) / 1000.0) * c.UnitRates.Per1000ActiveSeries
	logGB = (s.LokiBytesPerS * secondsPerMonth) / bytesPerGB
	traceGB = (s.TempoSpansPerS * c.UnitRates.AvgSpanBytes * secondsPerMonth) / bytesPerGB
	usd = seriesUSD + logGB*c.UnitRates.PerGBLogsIngested + traceGB*c.UnitRates.PerGBTracesIngested
	return usd, logGB, traceGB
}

func Calculate(base, head collector.TSDBSnapshot, cfg Config) CostBreakdown {
	baseUSD, baseLogGB, baseTraceGB := cfg.monthlyCostUSD(base)
	headUSD, headLogGB, headTraceGB := cfg.monthlyCostUSD(head)
	deltaUSD := headUSD - baseUSD
	rate := cfg.Currency.USDToINR

	return CostBreakdown{
		BaseMonthlyUSD:  baseUSD,
		BaseMonthlyINR:  baseUSD * rate,
		HeadMonthlyUSD:  headUSD,
		HeadMonthlyINR:  headUSD * rate,
		DeltaMonthlyUSD: deltaUSD,
		DeltaMonthlyINR: deltaUSD * rate,
		DeltaLogGBMo:    headLogGB - baseLogGB,
		DeltaTraceGBMo:  headTraceGB - baseTraceGB,
	}
}
