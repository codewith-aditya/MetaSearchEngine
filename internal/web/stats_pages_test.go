package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
	"metasucherengine/internal/search"
)

// statsErrorEngineKey is the registry key of the fake engine that always
// fails. The registry is global, so it is registered exactly once, and it is
// deliberately not the webtestfake key: the healthy engine and the failing one
// must be different implementations.
const statsErrorEngineKey = "stats_error_fake"

// statsErrorEngineName is the display name the failing engine is configured
// with.
const statsErrorEngineName = "broken"

func init() {
	engine.Register(statsErrorEngineKey, func(ec config.EngineConfig) (engine.Engine, error) {
		return &statsErrorEngine{Base: engine.NewBase(ec, engine.Info{
			Categories: engine.JoinCategories(models.CategoryGeneral),
			Weight:     1,
		})}, nil
	})
}

// statsErrorEngine asks a loopback endpoint that answers 500. The failure is
// produced by the real request/parse path — netx turns the status into an
// error, the orchestrator records it in the counters and the breaker — instead
// of being a canned error value.
type statsErrorEngine struct {
	*engine.Base
}

func (f *statsErrorEngine) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	url := f.Config().ExtraStr("url", "")
	if url == "" {
		return nil, errors.New("stats error fake engine has no url configured")
	}
	return netx.NewRequest(http.MethodGet, url), nil
}

func (f *statsErrorEngine) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	return &engine.Results{}, nil
}

// newStatsPageHandler builds a Server whose engine list holds a healthy fake
// engine and, when withFailing is set, a second engine that always fails.
//
// The returned mux carries the two routes this file owns plus /search. The
// routes belong in Server.Handler() (server.go, shared), so wiring them here
// keeps the test independent of that edit while still exercising the handlers
// through net/http.
func newStatsPageHandler(t *testing.T, withFailing bool) http.Handler {
	t.Helper()

	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "https://example.test/one|Alpha result|first snippet\n")
	}))
	t.Cleanup(healthy.Close)

	engines := []config.EngineConfig{{
		Name:       "fake",
		Engine:     webFakeEngineKey,
		Shortcut:   "fk",
		Categories: []string{models.CategoryGeneral},
		Extra:      map[string]any{"url": healthy.URL + "/results"},
	}}

	if withFailing {
		failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "engine is broken", http.StatusInternalServerError)
		}))
		t.Cleanup(failing.Close)
		engines = append(engines, config.EngineConfig{
			Name:       statsErrorEngineName,
			Engine:     statsErrorEngineKey,
			Shortcut:   "bk",
			Categories: []string{models.CategoryGeneral},
			Extra:      map[string]any{"url": failing.URL + "/results"},
		})
	}

	cfg := config.Default()
	cfg.Engines = engines
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate config: %v", err)
	}

	searcher, err := search.New(cfg, nil)
	if err != nil {
		t.Fatalf("new searcher: %v", err)
	}
	srv, err := New(cfg, searcher, nil)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(srv.Close)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /search", srv.handleSearch)
	mux.HandleFunc("GET /stats/errors", srv.handleStatsErrors)
	mux.HandleFunc("GET /engine_descriptions.json", srv.handleEngineDescriptions)
	mux.HandleFunc("/", srv.handleNotFound)
	return mux
}

// statsPageRunQuery sends one search, so the engines' counters are populated.
func statsPageRunQuery(t *testing.T, h http.Handler) {
	t.Helper()
	rec := request(t, h, http.MethodGet, "/search?q=golang&format=json", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("search status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
}

func TestStatsErrorsPageEmptyState(t *testing.T) {
	h := newStatsPageHandler(t, false)

	rec := request(t, h, http.MethodGet, "/stats/errors", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", ct)
	}

	body := rec.Body.String()
	if !strings.Contains(body, "No engine has failed since start-up.") {
		t.Errorf("empty state is missing from the page:\n%s", body)
	}
	if !strings.Contains(body, "Engine errors") {
		t.Errorf("page does not name itself: %s", body)
	}
	if strings.Contains(body, statsErrorEngineName) {
		t.Errorf("page mentions the failing engine %q on a server that never ran it", statsErrorEngineName)
	}
	if !strings.Contains(body, "/static/style.css") {
		t.Errorf("page does not use the shared stylesheet: %s", body)
	}
}

func TestStatsErrorsPageListsFailingEngine(t *testing.T) {
	h := newStatsPageHandler(t, true)
	statsPageRunQuery(t, h)

	// The reason labels come from the JSON document so the HTML assertion does
	// not hard-code a classifier label that may change.
	jsonRec := request(t, h, http.MethodGet, "/stats/errors?format=json", nil)
	if jsonRec.Code != http.StatusOK {
		t.Fatalf("json status = %d, want 200 (body: %s)", jsonRec.Code, jsonRec.Body.String())
	}
	var payload struct {
		Engines []struct {
			Engine  string           `json:"engine"`
			Reasons map[string]int64 `json:"reasons"`
		} `json:"engines"`
	}
	if err := json.Unmarshal(jsonRec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("response is not valid JSON: %v\nbody: %s", err, jsonRec.Body.String())
	}
	var reasons []string
	for _, row := range payload.Engines {
		if row.Engine != statsErrorEngineName {
			continue
		}
		for reason := range row.Reasons {
			reasons = append(reasons, reason)
		}
	}
	if len(reasons) == 0 {
		t.Fatalf("no failure reason recorded for %q: %+v", statsErrorEngineName, payload.Engines)
	}

	rec := request(t, h, http.MethodGet, "/stats/errors", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, statsErrorEngineName) {
		t.Errorf("page does not list the failing engine %q:\n%s", statsErrorEngineName, body)
	}
	if !strings.Contains(body, `<table class="engines-table">`) {
		t.Errorf("page does not use the engines-table class:\n%s", body)
	}
	if strings.Contains(body, "No engine has failed since start-up.") {
		t.Errorf("page shows the empty state although an engine has failed:\n%s", body)
	}
	for _, reason := range reasons {
		if !strings.Contains(body, reason) {
			t.Errorf("page does not show the reason %q:\n%s", reason, body)
		}
	}
	if !strings.Contains(body, "<td>"+statsErrorEngineName+"</td>") {
		t.Errorf("the engine name is not a table cell of its own:\n%s", body)
	}
}

func TestStatsErrorsJSONPayload(t *testing.T) {
	h := newStatsPageHandler(t, true)
	statsPageRunQuery(t, h)

	rec := request(t, h, http.MethodGet, "/stats/errors?format=json", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	var payload struct {
		Version       string   `json:"version"`
		UptimeSeconds int64    `json:"uptime_seconds"`
		Generated     string   `json:"generated"`
		TotalErrors   int64    `json:"total_errors"`
		Suspended     []string `json:"suspended"`
		Engines       []struct {
			Engine  string           `json:"engine"`
			Errors  int64            `json:"errors"`
			Reasons map[string]int64 `json:"reasons"`
			Last    string           `json:"last"`
			Breaker struct {
				Failures         int    `json:"failures"`
				Level            int    `json:"level"`
				Until            string `json:"until"`
				Suspended        bool   `json:"suspended"`
				RemainingSeconds int64  `json:"remaining_seconds"`
				LastError        string `json:"last_error"`
			} `json:"breaker"`
		} `json:"engines"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("response is not valid JSON: %v\nbody: %s", err, rec.Body.String())
	}

	if payload.Version == "" {
		t.Error("version is empty")
	}
	if payload.UptimeSeconds < 0 {
		t.Errorf("uptime_seconds = %d, want a non-negative number", payload.UptimeSeconds)
	}
	if _, err := time.Parse(time.RFC3339, payload.Generated); err != nil {
		t.Errorf("generated = %q is not RFC 3339: %v", payload.Generated, err)
	}
	if payload.Suspended == nil {
		t.Error("suspended is null, want [] so clients can iterate it")
	}
	if len(payload.Suspended) != 0 {
		t.Errorf("suspended = %v, want empty after a single failure", payload.Suspended)
	}
	if payload.TotalErrors != 1 {
		t.Errorf("total_errors = %d, want 1", payload.TotalErrors)
	}
	if len(payload.Engines) != 1 {
		t.Fatalf("engines = %+v, want only the failing engine", payload.Engines)
	}

	row := payload.Engines[0]
	if row.Engine != statsErrorEngineName {
		t.Errorf("engine = %q, want %q", row.Engine, statsErrorEngineName)
	}
	if row.Errors != 1 {
		t.Errorf("errors = %d, want 1", row.Errors)
	}
	if len(row.Reasons) == 0 {
		t.Error("reasons is empty, want the failure label")
	}
	var reasonTotal int64
	for _, count := range row.Reasons {
		reasonTotal += count
	}
	if reasonTotal != row.Errors {
		t.Errorf("reasons sum to %d, errors = %d", reasonTotal, row.Errors)
	}
	if row.Last == "" {
		t.Error("last is empty, want the most recent failure label")
	}
	if _, ok := row.Reasons[row.Last]; !ok {
		t.Errorf("last = %q is not one of the counted reasons %v", row.Last, row.Reasons)
	}
	if row.Breaker.Failures != 1 {
		t.Errorf("breaker.failures = %d, want 1", row.Breaker.Failures)
	}
	if row.Breaker.Level != 0 {
		t.Errorf("breaker.level = %d, want 0 before the threshold", row.Breaker.Level)
	}
	if row.Breaker.Suspended {
		t.Error("breaker.suspended is true after a single failure, want false")
	}
	if row.Breaker.Until != "" {
		t.Errorf("breaker.until = %q, want empty for an engine that was never suspended", row.Breaker.Until)
	}
	if row.Breaker.RemainingSeconds != 0 {
		t.Errorf("breaker.remaining_seconds = %d, want 0", row.Breaker.RemainingSeconds)
	}
	if row.Breaker.LastError != row.Last {
		t.Errorf("breaker.last_error = %q, want the row's last %q", row.Breaker.LastError, row.Last)
	}
}

func TestStatsErrorsReportsSuspension(t *testing.T) {
	h := newStatsPageHandler(t, true)

	// Three consecutive failures close the circuit breaker
	// (suspension.Threshold), which is the state the page has to explain.
	for i := 0; i < 3; i++ {
		statsPageRunQuery(t, h)
	}

	rec := request(t, h, http.MethodGet, "/stats/errors?format=json", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	var payload struct {
		Suspended []string `json:"suspended"`
		Engines   []struct {
			Engine  string `json:"engine"`
			Errors  int64  `json:"errors"`
			Breaker struct {
				Level            int    `json:"level"`
				Until            string `json:"until"`
				Suspended        bool   `json:"suspended"`
				RemainingSeconds int64  `json:"remaining_seconds"`
			} `json:"breaker"`
		} `json:"engines"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("response is not valid JSON: %v\nbody: %s", err, rec.Body.String())
	}

	if len(payload.Suspended) != 1 || payload.Suspended[0] != statsErrorEngineName {
		t.Fatalf("suspended = %v, want [%s]", payload.Suspended, statsErrorEngineName)
	}
	if len(payload.Engines) != 1 || payload.Engines[0].Engine != statsErrorEngineName {
		t.Fatalf("engines = %+v, want the failing engine", payload.Engines)
	}

	row := payload.Engines[0]
	if row.Errors != 3 {
		t.Errorf("errors = %d, want 3 failed requests", row.Errors)
	}
	if !row.Breaker.Suspended {
		t.Error("breaker.suspended is false after three failures, want true")
	}
	if row.Breaker.Level != 1 {
		t.Errorf("breaker.level = %d, want 1 for the first suspension", row.Breaker.Level)
	}
	if row.Breaker.RemainingSeconds <= 0 {
		t.Errorf("breaker.remaining_seconds = %d, want the backoff still ahead", row.Breaker.RemainingSeconds)
	}
	until, err := time.Parse(time.RFC3339, row.Breaker.Until)
	if err != nil {
		t.Fatalf("breaker.until = %q is not RFC 3339: %v", row.Breaker.Until, err)
	}
	if !until.After(time.Now().Add(-time.Second)) {
		t.Errorf("breaker.until = %s, want a moment in the future", until)
	}

	page := request(t, h, http.MethodGet, "/stats/errors", nil)
	body := page.Body.String()
	for _, want := range []string{
		`<span class="badge">suspended</span>`,
		"s left",
		statsErrorEngineName,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page does not show %q:\n%s", want, body)
		}
	}
}

func TestStatsErrorsFileFormatNegotiation(t *testing.T) {
	h := newStatsPageHandler(t, false)

	tests := []struct {
		name   string
		target string
		accept string
		status int
		wantCT string
	}{
		{name: "default html", target: "/stats/errors", status: http.StatusOK, wantCT: "text/html"},
		{name: "explicit json", target: "/stats/errors?format=json", status: http.StatusOK, wantCT: "application/json"},
		{name: "accept header", target: "/stats/errors", accept: "application/json", status: http.StatusOK, wantCT: "application/json"},
		{
			name: "format wins over accept", target: "/stats/errors?format=html",
			accept: "application/json", status: http.StatusOK, wantCT: "text/html",
		},
		{name: "unknown format", target: "/stats/errors?format=xml", status: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			headers := map[string]string{}
			if tt.accept != "" {
				headers["Accept"] = tt.accept
			}
			rec := request(t, h, http.MethodGet, tt.target, headers)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tt.status, rec.Body.String())
			}
			if tt.wantCT == "" {
				return
			}
			if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, tt.wantCT) {
				t.Errorf("Content-Type = %q, want %s", ct, tt.wantCT)
			}
		})
	}

	refused := request(t, h, http.MethodGet, "/stats/errors?format=xml", nil)
	if !strings.Contains(refused.Body.String(), "html or json") {
		t.Errorf("refusal does not say which formats are served: %s", refused.Body.String())
	}
}

func TestEngineDescriptionsListsEngines(t *testing.T) {
	h := newStatsPageHandler(t, true)

	rec := request(t, h, http.MethodGet, "/engine_descriptions.json", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	var payload map[string]map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("response is not valid JSON: %v\nbody: %s", err, rec.Body.String())
	}
	if len(payload) != 2 {
		t.Fatalf("got %d engines, want the two configured ones: %v", len(payload), payload)
	}
	for _, name := range []string{"fake", statsErrorEngineName} {
		if _, ok := payload[name]; !ok {
			t.Fatalf("engine %q is missing from %v", name, payload)
		}
	}

	eng := payload["fake"]
	for _, key := range []string{
		"name", "key", "shortcut", "categories", "paging", "max_page",
		"time_range", "language", "safe_search", "weight", "timeout_ms",
	} {
		if _, ok := eng[key]; !ok {
			t.Errorf("engine object has no %q key: %v", key, eng)
		}
	}
	if eng["name"] != "fake" {
		t.Errorf("name = %v, want fake", eng["name"])
	}
	if eng["key"] != webFakeEngineKey {
		t.Errorf("key = %v, want %s", eng["key"], webFakeEngineKey)
	}
	if eng["shortcut"] != "fk" {
		t.Errorf("shortcut = %v, want fk", eng["shortcut"])
	}
	categories, ok := eng["categories"].([]any)
	if !ok || len(categories) != 1 || categories[0] != models.CategoryGeneral {
		t.Errorf("categories = %v, want [%s]", eng["categories"], models.CategoryGeneral)
	}
	if weight, ok := eng["weight"].(float64); !ok || weight != 1 {
		t.Errorf("weight = %v, want 1", eng["weight"])
	}
	if timeout, ok := eng["timeout_ms"].(float64); !ok || timeout <= 0 {
		t.Errorf("timeout_ms = %v, want a positive number of milliseconds", eng["timeout_ms"])
	}
	if maxPage, ok := eng["max_page"].(float64); !ok || maxPage < 1 {
		t.Errorf("max_page = %v, want at least 1", eng["max_page"])
	}

	// encoding/json sorts map keys, so the document is stable: "broken" before
	// "fake" in the raw body, not just in the decoded map.
	body := rec.Body.String()
	if i, j := strings.Index(body, `"`+statsErrorEngineName+`"`), strings.Index(body, `"fake"`); i < 0 || j < 0 || i > j {
		t.Errorf("engine keys are not sorted in the document (broken at %d, fake at %d):\n%s", i, j, body)
	}
}
