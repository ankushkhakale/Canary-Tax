package grafana

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type Annotator struct {
	GrafanaURL string
	HTTPClient *http.Client
}

func NewAnnotator(grafanaURL string) *Annotator {
	return &Annotator{
		GrafanaURL: strings.TrimRight(grafanaURL, "/"),
		HTTPClient: &http.Client{Timeout: 5 * time.Second},
	}
}

func (a *Annotator) PostQuarantine(ctx context.Context, text string, extraTags []string) error {
	tags := []string{"canarytax", "quarantine"}
	tags = append(tags, extraTags...)

	payload := map[string]any{
		"time": time.Now().UnixMilli(),
		"tags": tags,
		"text": text,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal annotation: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.GrafanaURL+"/api/annotations", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build annotation request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := a.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("post grafana annotation: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("grafana annotation status: HTTP %d", resp.StatusCode)
	}
	return nil
}
