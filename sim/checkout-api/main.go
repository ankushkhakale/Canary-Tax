package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type chaosState struct {
	Cardinality atomic.Bool `json:"cardinality"`
	LogFlood    atomic.Bool `json:"logflood"`
	Errors      atomic.Bool `json:"errors"`
}

type chaosResponse struct {
	Cardinality bool `json:"cardinality"`
	LogFlood    bool `json:"logflood"`
	Errors      bool `json:"errors"`
}

type metricKey struct {
	Method string
	Status string
	UserID string
}

type histKey struct {
	Method string
	Status string
}

type histogramData struct {
	Buckets      []float64
	Counts       []uint64
	Sum          float64
	Count        uint64
	LastTraceID  string
	LastValue    float64
	LastUnixNano int64
}

type metricsStore struct {
	mu       sync.Mutex
	requests map[metricKey]uint64
	latency  map[histKey]*histogramData
	buckets  []float64
}

func newMetricsStore() *metricsStore {
	return &metricsStore{
		requests: make(map[metricKey]uint64),
		latency:  make(map[histKey]*histogramData),
		buckets:  []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1.0},
	}
}

func (m *metricsStore) observe(method, status, userID, traceID string, dur time.Duration) {
	sec := dur.Seconds()
	nowNano := time.Now().UnixNano()

	m.mu.Lock()
	defer m.mu.Unlock()

	m.requests[metricKey{Method: method, Status: status, UserID: userID}]++

	hk := histKey{Method: method, Status: status}
	h, ok := m.latency[hk]
	if !ok {
		h = &histogramData{
			Buckets: m.buckets,
			Counts:  make([]uint64, len(m.buckets)),
		}
		m.latency[hk] = h
	}
	for i, bound := range h.Buckets {
		if sec <= bound {
			h.Counts[i]++
		}
	}
	h.Sum += sec
	h.Count++
	h.LastTraceID = traceID
	h.LastValue = sec
	h.LastUnixNano = nowNano
}

func (m *metricsStore) renderOpenMetrics() string {
	m.mu.Lock()
	defer m.mu.Unlock()

	var b strings.Builder
	b.WriteString("# HELP http_requests Total HTTP requests handled by checkout-api.\n")
	b.WriteString("# TYPE http_requests counter\n")

	reqKeys := make([]metricKey, 0, len(m.requests))
	for k := range m.requests {
		reqKeys = append(reqKeys, k)
	}
	sort.Slice(reqKeys, func(i, j int) bool {
		if reqKeys[i].Method != reqKeys[j].Method {
			return reqKeys[i].Method < reqKeys[j].Method
		}
		if reqKeys[i].Status != reqKeys[j].Status {
			return reqKeys[i].Status < reqKeys[j].Status
		}
		return reqKeys[i].UserID < reqKeys[j].UserID
	})

	for _, k := range reqKeys {
		val := m.requests[k]
		if k.UserID != "" {
			fmt.Fprintf(&b, "http_requests_total{service=\"checkout-api\",env=\"prod\",http_method=%q,status_code=%q,user_id=%q} %d\n",
				k.Method, k.Status, k.UserID, val)
		} else {
			fmt.Fprintf(&b, "http_requests_total{service=\"checkout-api\",env=\"prod\",http_method=%q,status_code=%q} %d\n",
				k.Method, k.Status, val)
		}
	}

	b.WriteString("# HELP http_request_duration_seconds HTTP request latency in seconds.\n")
	b.WriteString("# TYPE http_request_duration_seconds histogram\n")

	hKeys := make([]histKey, 0, len(m.latency))
	for k := range m.latency {
		hKeys = append(hKeys, k)
	}
	sort.Slice(hKeys, func(i, j int) bool {
		if hKeys[i].Method != hKeys[j].Method {
			return hKeys[i].Method < hKeys[j].Method
		}
		return hKeys[i].Status < hKeys[j].Status
	})

	for _, k := range hKeys {
		h := m.latency[k]
		for i, bound := range h.Buckets {
			line := fmt.Sprintf("http_request_duration_seconds_bucket{service=\"checkout-api\",env=\"prod\",http_method=%q,status_code=%q,le=\"%g\"} %d",
				k.Method, k.Status, bound, h.Counts[i])
			if i == len(h.Buckets)-1 && h.LastTraceID != "" {
				ts := float64(h.LastUnixNano) / 1e9
				line += fmt.Sprintf(" # {trace_id=%q} %.6f %.3f", h.LastTraceID, h.LastValue, ts)
			}
			b.WriteString(line + "\n")
		}
		fmt.Fprintf(&b, "http_request_duration_seconds_bucket{service=\"checkout-api\",env=\"prod\",http_method=%q,status_code=%q,le=\"+Inf\"} %d\n",
			k.Method, k.Status, h.Count)
		fmt.Fprintf(&b, "http_request_duration_seconds_sum{service=\"checkout-api\",env=\"prod\",http_method=%q,status_code=%q} %.6f\n",
			k.Method, k.Status, h.Sum)
		fmt.Fprintf(&b, "http_request_duration_seconds_count{service=\"checkout-api\",env=\"prod\",http_method=%q,status_code=%q} %d\n",
			k.Method, k.Status, h.Count)
	}

	b.WriteString("# EOF\n")
	return b.String()
}

type otlpSpan struct {
	TraceID           string
	SpanID            string
	Name              string
	StartTimeUnixNano int64
	EndTimeUnixNano   int64
	Method            string
	Route             string
	StatusCode        int
	IsError           bool
}

type otlpExporter struct {
	endpoint string
	client   *http.Client
	ch       chan otlpSpan
}

func newOTLPExporter(endpoint string) *otlpExporter {
	exp := &otlpExporter{
		endpoint: endpoint,
		client:   &http.Client{Timeout: 2 * time.Second},
		ch:       make(chan otlpSpan, 1024),
	}
	go exp.run()
	return exp
}

func (e *otlpExporter) emit(s otlpSpan) {
	select {
	case e.ch <- s:
	default:
	}
}

func (e *otlpExporter) run() {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	batch := make([]otlpSpan, 0, 64)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		e.sendBatch(batch)
		batch = batch[:0]
	}

	for {
		select {
		case s := <-e.ch:
			batch = append(batch, s)
			if len(batch) >= 64 {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (e *otlpExporter) sendBatch(spans []otlpSpan) {
	if e.endpoint == "" {
		return
	}
	otlpSpans := make([]map[string]any, 0, len(spans))
	for _, s := range spans {
		statusObj := map[string]any{"code": 1}
		if s.IsError {
			statusObj = map[string]any{"code": 2, "message": "internal server error"}
		}
		otlpSpans = append(otlpSpans, map[string]any{
			"traceId":           s.TraceID,
			"spanId":            s.SpanID,
			"name":              s.Name,
			"kind":              2,
			"startTimeUnixNano": strconv.FormatInt(s.StartTimeUnixNano, 10),
			"endTimeUnixNano":   strconv.FormatInt(s.EndTimeUnixNano, 10),
			"attributes": []map[string]any{
				{"key": "http.method", "value": map[string]any{"stringValue": s.Method}},
				{"key": "http.route", "value": map[string]any{"stringValue": s.Route}},
				{"key": "http.status_code", "value": map[string]any{"intValue": s.StatusCode}},
			},
			"status": statusObj,
		})
	}

	payload := map[string]any{
		"resourceSpans": []map[string]any{
			{
				"resource": map[string]any{
					"attributes": []map[string]any{
						{"key": "service.name", "value": map[string]any{"stringValue": "checkout-api"}},
						{"key": "deployment.environment", "value": map[string]any{"stringValue": "prod"}},
					},
				},
				"scopeSpans": []map[string]any{
					{
						"scope": map[string]any{"name": "sim/checkout-api"},
						"spans": otlpSpans,
					},
				},
			},
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return
	}
	_ = resp.Body.Close()
}

type otlpLogRecord struct {
	TimeUnixNano int64
	SeverityText string
	Body         string
	TraceID      string
	Route        string
	StatusCode   int
}

type otlpLogExporter struct {
	endpoint string
	client   *http.Client
	ch       chan otlpLogRecord
}

func newOTLPLogExporter(endpoint string) *otlpLogExporter {
	exp := &otlpLogExporter{
		endpoint: endpoint,
		client:   &http.Client{Timeout: 2 * time.Second},
		ch:       make(chan otlpLogRecord, 2048),
	}
	go exp.run()
	return exp
}

func (e *otlpLogExporter) emit(r otlpLogRecord) {
	select {
	case e.ch <- r:
	default:
	}
}

func (e *otlpLogExporter) run() {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	batch := make([]otlpLogRecord, 0, 128)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		e.sendBatch(batch)
		batch = batch[:0]
	}

	for {
		select {
		case r := <-e.ch:
			batch = append(batch, r)
			if len(batch) >= 128 {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (e *otlpLogExporter) sendBatch(records []otlpLogRecord) {
	if e.endpoint == "" {
		return
	}
	otlpRecords := make([]map[string]any, 0, len(records))
	for _, r := range records {
		otlpRecords = append(otlpRecords, map[string]any{
			"timeUnixNano": strconv.FormatInt(r.TimeUnixNano, 10),
			"severityText": r.SeverityText,
			"body":         map[string]any{"stringValue": r.Body},
			"traceId":      r.TraceID,
			"attributes": []map[string]any{
				{"key": "service.name", "value": map[string]any{"stringValue": "checkout-api"}},
				{"key": "http.route", "value": map[string]any{"stringValue": r.Route}},
				{"key": "http.status_code", "value": map[string]any{"intValue": r.StatusCode}},
				{"key": "trace_id", "value": map[string]any{"stringValue": r.TraceID}},
			},
		})
	}

	payload := map[string]any{
		"resourceLogs": []map[string]any{
			{
				"resource": map[string]any{
					"attributes": []map[string]any{
						{"key": "service.name", "value": map[string]any{"stringValue": "checkout-api"}},
						{"key": "deployment.environment", "value": map[string]any{"stringValue": "prod"}},
					},
				},
				"scopeLogs": []map[string]any{
					{
						"scope":      map[string]any{"name": "sim/checkout-api"},
						"logRecords": otlpRecords,
					},
				},
			},
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return
	}
	_ = resp.Body.Close()
}

type app struct {
	chaos       *chaosState
	metrics     *metricsStore
	exporter    *otlpExporter
	logExporter *otlpLogExporter
	logger      *slog.Logger
	reqSeq      atomic.Uint64
}

func newApp(otlpTracesEndpoint, otlpLogsEndpoint string, logger *slog.Logger) *app {
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	a := &app{
		chaos:       &chaosState{},
		metrics:     newMetricsStore(),
		exporter:    newOTLPExporter(otlpTracesEndpoint),
		logExporter: newOTLPLogExporter(otlpLogsEndpoint),
		logger:      logger,
	}
	// Demo regression: attach unbounded user_id label on every request.
	a.chaos.Cardinality.Store(true)
	return a
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.handleHealthz)
	mux.HandleFunc("POST /api/checkout", a.handleCheckout)
	mux.HandleFunc("GET /api/orders", a.handleOrders)
	mux.HandleFunc("GET /metrics", a.handleMetrics)
	mux.HandleFunc("POST /chaos/mode", a.handleChaosMode)
	return mux
}

func (a *app) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (a *app) handleCheckout(w http.ResponseWriter, r *http.Request) {
	a.handleTracked(w, r, "/api/checkout", func() (int, string) {
		seq := a.reqSeq.Add(1)
		forceFail := r.URL.Query().Get("fail") == "1"
		if forceFail || (a.chaos.Errors.Load() && seq%10 == 0) {
			return http.StatusInternalServerError, `{"error":"payment gateway timeout"}`
		}
		return http.StatusOK, fmt.Sprintf(`{"order_id":"ord-%d","status":"confirmed"}`, seq)
	})
}

func (a *app) handleOrders(w http.ResponseWriter, r *http.Request) {
	a.handleTracked(w, r, "/api/orders", func() (int, string) {
		seq := a.reqSeq.Add(1)
		if a.chaos.Errors.Load() && seq%10 == 0 {
			return http.StatusInternalServerError, `{"error":"orders db timeout"}`
		}
		return http.StatusOK, `{"orders":[{"id":"ord-101","amount_inr":1499},{"id":"ord-102","amount_inr":2999}]}`
	})
}

func (a *app) handleTracked(w http.ResponseWriter, r *http.Request, route string, fn func() (int, string)) {
	start := time.Now()
	traceID := randomHex(16)
	spanID := randomHex(8)

	statusCode, body := fn()
	dur := time.Since(start)
	if dur < time.Millisecond {
		dur = time.Millisecond
	}

	userID := ""
	if a.chaos.Cardinality.Load() {
		userID = "usr-" + randomHex(4)
	}

	statusStr := strconv.Itoa(statusCode)
	a.metrics.observe(r.Method, statusStr, userID, traceID, dur)

	isErr := statusCode >= 500
	a.exporter.emit(otlpSpan{
		TraceID:           traceID,
		SpanID:            spanID,
		Name:              r.Method + " " + route,
		StartTimeUnixNano: start.UnixNano(),
		EndTimeUnixNano:   start.Add(dur).UnixNano(),
		Method:            r.Method,
		Route:             route,
		StatusCode:        statusCode,
		IsError:           isErr,
	})

	if isErr {
		a.logger.Error("request failed",
			slog.String("service", "checkout-api"),
			slog.String("route", route),
			slog.Int("status_code", statusCode),
			slog.String("trace_id", traceID),
		)
		a.logExporter.emit(otlpLogRecord{
			TimeUnixNano: time.Now().UnixNano(),
			SeverityText: "ERROR",
			Body:         fmt.Sprintf(`{"level":"ERROR","service":"checkout-api","route":%q,"status_code":%d,"trace_id":%q,"msg":"request failed"}`, route, statusCode, traceID),
			TraceID:      traceID,
			Route:        route,
			StatusCode:   statusCode,
		})
	} else {
		a.logExporter.emit(otlpLogRecord{
			TimeUnixNano: time.Now().UnixNano(),
			SeverityText: "INFO",
			Body:         fmt.Sprintf(`{"level":"INFO","service":"checkout-api","route":%q,"status_code":%d,"trace_id":%q,"msg":"request ok"}`, route, statusCode, traceID),
			TraceID:      traceID,
			Route:        route,
			StatusCode:   statusCode,
		})
		if a.chaos.LogFlood.Load() {
			pad := strings.Repeat("debug_noise_", 16)
			for i := 0; i < 10; i++ {
				a.logger.Debug("verbose checkout payload dump",
					slog.String("service", "checkout-api"),
					slog.String("route", route),
					slog.Int("chunk", i),
					slog.String("trace_id", traceID),
					slog.String("payload", pad),
				)
				a.logExporter.emit(otlpLogRecord{
					TimeUnixNano: time.Now().UnixNano(),
					SeverityText: "DEBUG",
					Body:         fmt.Sprintf(`{"level":"DEBUG","service":"checkout-api","route":%q,"chunk":%d,"trace_id":%q,"payload":%q}`, route, i, traceID, pad),
					TraceID:      traceID,
					Route:        route,
					StatusCode:   statusCode,
				})
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Trace-Id", traceID)
	w.WriteHeader(statusCode)
	_, _ = w.Write([]byte(body))
}

func (a *app) handleMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/openmetrics-text; version=1.0.0; charset=utf-8")
	_, _ = w.Write([]byte(a.metrics.renderOpenMetrics()))
}

func (a *app) handleChaosMode(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	applyBool := func(key string, target *atomic.Bool) {
		switch strings.ToLower(q.Get(key)) {
		case "on", "true", "1":
			target.Store(true)
		case "off", "false", "0":
			target.Store(false)
		}
	}
	applyBool("cardinality", &a.chaos.Cardinality)
	applyBool("logflood", &a.chaos.LogFlood)
	applyBool("errors", &a.chaos.Errors)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(chaosResponse{
		Cardinality: a.chaos.Cardinality.Load(),
		LogFlood:    a.chaos.LogFlood.Load(),
		Errors:      a.chaos.Errors.Load(),
	})
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	otlpEndpoint := os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT")
	if otlpEndpoint == "" {
		otlpEndpoint = "http://alloy:4318/v1/traces"
	}
	otlpLogsEndpoint := os.Getenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT")
	if otlpLogsEndpoint == "" {
		otlpLogsEndpoint = "http://alloy:4318/v1/logs"
	}

	application := newApp(otlpEndpoint, otlpLogsEndpoint, nil)
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           application.routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	application.logger.Info("starting checkout-api", slog.String("port", port), slog.String("otlp_endpoint", otlpEndpoint))
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		application.logger.Error("server exited", slog.String("error", err.Error()))
		os.Exit(1)
	}
}
