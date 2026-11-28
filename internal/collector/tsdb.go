package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

type TSDBSnapshot struct {
	CapturedAt     time.Time        `json:"captured_at"`
	TotalSeries    int64            `json:"total_series"`
	SeriesByMetric map[string]int64 `json:"series_by_metric"`
	ValuesByLabel  map[string]int64 `json:"values_by_label"`
	LokiBytesPerS  float64          `json:"loki_bytes_per_sec"`
	TempoSpansPerS float64          `json:"tempo_spans_per_sec"`
}

type Client struct {
	PromURL    string
	HTTPClient *http.Client
}

func NewClient(promURL string) *Client {
	return &Client{
		PromURL:    strings.TrimRight(promURL, "/"),
		HTTPClient: &http.Client{Timeout: 5 * time.Second},
	}
}

type tsdbStatusResp struct {
	Status string `json:"status"`
	Data   struct {
		HeadStats struct {
			NumSeries int64 `json:"numSeries"`
		} `json:"headStats"`
		SeriesCountByMetricName []struct {
			Name  string `json:"name"`
			Value int64  `json:"value"`
		} `json:"seriesCountByMetricName"`
		LabelValueCountByLabelName []struct {
			Name  string `json:"name"`
			Value int64  `json:"value"`
		} `json:"labelValueCountByLabelName"`
	} `json:"data"`
}

func (c *Client) FetchTSDB(ctx context.Context) (TSDBSnapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.PromURL+"/api/v1/status/tsdb?limit=50", nil)
	if err != nil {
		return TSDBSnapshot{}, fmt.Errorf("build tsdb request: %w", err)
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return TSDBSnapshot{}, fmt.Errorf("query prometheus tsdb: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return TSDBSnapshot{}, fmt.Errorf("prometheus tsdb status: HTTP %d", resp.StatusCode)
	}

	var parsed tsdbStatusResp
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return TSDBSnapshot{}, fmt.Errorf("decode tsdb response: %w", err)
	}

	snap := TSDBSnapshot{
		CapturedAt:     time.Now().UTC(),
		TotalSeries:    parsed.Data.HeadStats.NumSeries,
		SeriesByMetric: make(map[string]int64, len(parsed.Data.SeriesCountByMetricName)),
		ValuesByLabel:  make(map[string]int64, len(parsed.Data.LabelValueCountByLabelName)),
	}
	for _, item := range parsed.Data.SeriesCountByMetricName {
		snap.SeriesByMetric[item.Name] = item.Value
	}
	for _, item := range parsed.Data.LabelValueCountByLabelName {
		snap.ValuesByLabel[item.Name] = item.Value
	}

	lokiRate, err := c.QueryScalar(ctx, `sum(rate(loki_distributor_bytes_received_total[1m]))`)
	if err != nil {
		return TSDBSnapshot{}, fmt.Errorf("query loki ingestion rate: %w", err)
	}
	tempoRate, err := c.QueryScalar(ctx, `sum(rate(tempo_distributor_spans_received_total[1m]))`)
	if err != nil {
		return TSDBSnapshot{}, fmt.Errorf("query tempo span rate: %w", err)
	}

	snap.LokiBytesPerS = lokiRate
	snap.TempoSpansPerS = tempoRate
	return snap, nil
}

func SaveSnapshot(path string, snap TSDBSnapshot) error {
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal snapshot: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write snapshot %s: %w", path, err)
	}
	return nil
}

func LoadSnapshot(path string) (TSDBSnapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return TSDBSnapshot{}, fmt.Errorf("read snapshot %s: %w", path, err)
	}
	var snap TSDBSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return TSDBSnapshot{}, fmt.Errorf("decode snapshot %s: %w", path, err)
	}
	return snap, nil
}
