package grafana

import (
	"fmt"
	"net/http"
	"sync"
)

type Metrics struct {
	mu                sync.RWMutex
	activeQuarantines int
	seriesSaved       int64
	monthlySavingsINR float64
	reloadRollbacks   uint64
}

func NewMetrics() *Metrics {
	return &Metrics{}
}

func (m *Metrics) UpdateQuarantine(active int, seriesSaved int64, savingsINR float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.activeQuarantines = active
	m.seriesSaved = seriesSaved
	m.monthlySavingsINR = savingsINR
}

func (m *Metrics) IncRollbacks() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadRollbacks++
}

func (m *Metrics) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		m.mu.RLock()
		aq := m.activeQuarantines
		ss := m.seriesSaved
		ms := m.monthlySavingsINR
		rb := m.reloadRollbacks
		m.mu.RUnlock()

		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		fmt.Fprintf(w, "# HELP canarytax_active_quarantines Number of labels currently quarantined in Alloy.\n")
		fmt.Fprintf(w, "# TYPE canarytax_active_quarantines gauge\n")
		fmt.Fprintf(w, "canarytax_active_quarantines %d\n", aq)
		fmt.Fprintf(w, "# HELP canarytax_estimated_series_saved Estimated active series prevented by quarantine rules.\n")
		fmt.Fprintf(w, "# TYPE canarytax_estimated_series_saved gauge\n")
		fmt.Fprintf(w, "canarytax_estimated_series_saved %d\n", ss)
		fmt.Fprintf(w, "# HELP canarytax_estimated_monthly_savings_inr Real-time projected monthly INR savings.\n")
		fmt.Fprintf(w, "# TYPE canarytax_estimated_monthly_savings_inr gauge\n")
		fmt.Fprintf(w, "canarytax_estimated_monthly_savings_inr %.2f\n", ms)
		fmt.Fprintf(w, "# HELP canarytax_reload_rollbacks_total Count of Alloy config rollbacks.\n")
		fmt.Fprintf(w, "# TYPE canarytax_reload_rollbacks_total counter\n")
		fmt.Fprintf(w, "canarytax_reload_rollbacks_total %d\n", rb)
	})
	return mux
}
