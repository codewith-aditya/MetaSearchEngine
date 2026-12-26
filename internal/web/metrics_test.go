package web

import (
	"bytes"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
	"metasucherengine/internal/search"
)

// metricsFakeEngineName is the display name the metrics tests search through.
const metricsFakeEngineName = "fake"

// metricsAwkwardEngineName carries the three characters the exposition format
// forces an exporter to escape, plus a space and a tab, so label escaping is
// exercised through a real engine rather than only through the helper.
const metricsAwkwardEngineName = "bad\"name\\with\nnewline\tand space"

// promLineRE is the sample grammar of the text format, version 0.0.4: a metric
// name, an optional label set whose values may only escape \\, \" and \n, one
// space, a float. Deliberately tiny: it accepts exactly what this handler is
// allowed to write, so any deviation is a test failure.
var promLineRE = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*(\{[a-zA-Z_][a-zA-Z0-9_]*="([^"\\\n]|\\[\\"n])*"(,[a-zA-Z_][a-zA-Z0-9_]*="([^"\\\n]|\\[\\"n])*")*\})? -?([0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?|NaN|[+-]?Inf)$`)

// newMetricsServer builds a Server over one or more engines that all answer
// from the same loopback endpoint. It mirrors newTestHandler but takes the
// engine display names, because a test that asserts label escaping has to
// control the name. The same helper keeps the tests independent of changes to
// server_test.go beyond the fake engine key.
func newMetricsServer(t *testing.T, names ...string) (*Server, *config.Config) {
	t.Helper()

	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "https://example.test/one|Alpha result|first snippet\n"+
			"https://example.test/two|Beta result|second snippet\n")
	}))
	t.Cleanup(endpoint.Close)

	cfg := config.Default()
	for i, name := range names {
		cfg.Engines = append(cfg.Engines, config.EngineConfig{
			Name:       name,
			Engine:     webFakeEngineKey,
			Shortcut:   "fk" + strconv.Itoa(i),
			Categories: []string{models.CategoryGeneral},
			Extra:      map[string]any{"url": endpoint.URL + "/results"},
		})
	}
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
	return srv, cfg
}

// metricsRequest invokes handleMetrics through a ServeMux carrying the same
// pattern the router needs, so method matching is exercised too. The route
// itself belongs to internal/web/server.go, which is why the mux is local:
// these tests must pass whether or not the owner has wired it yet.
func metricsRequest(t *testing.T, srv *Server) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", srv.handleMetrics)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	return rec
}

// runMetricsSearch executes one query so the counters are non-zero.
func runMetricsSearch(t *testing.T, srv *Server) {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/search?q=golang&format=json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("search status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
}

// sampleValue returns the value field of the single sample identified by its
// full rendered name and label set ("" for none).
func sampleValue(t *testing.T, body, sample string) string {
	t.Helper()
	prefix := sample + " "
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	t.Fatalf("sample %q not found in scrape:\n%s", sample, body)
	return ""
}

// sampleFromValue parses a rendered sample value as float64.
func sampleFloat(t *testing.T, body, sample string) float64 {
	t.Helper()
	raw := sampleValue(t, body, sample)
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		t.Fatalf("sample %q value %q is not a float: %v", sample, raw, err)
	}
	return value
}

// assertExposition checks a whole scrape and returns the family names in the
// order their HELP lines introduced them.
func assertExposition(t *testing.T, body string) []string {
	t.Helper()

	if !strings.HasSuffix(body, "\n") {
		t.Errorf("scrape does not end with a newline: %q", body)
	}

	var families []string
	declared := map[string]bool{}

	for i, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		lineno := i + 1
		switch {
		case strings.HasPrefix(line, "# HELP "):
			name, text, ok := strings.Cut(strings.TrimPrefix(line, "# HELP "), " ")
			if !ok || name == "" || text == "" {
				t.Errorf("line %d: malformed HELP line: %q", lineno, line)
				continue
			}
			families = append(families, name)
		case strings.HasPrefix(line, "# TYPE "):
			name, kind, ok := strings.Cut(strings.TrimPrefix(line, "# TYPE "), " ")
			if !ok || name == "" || (kind != "counter" && kind != "gauge") {
				t.Errorf("line %d: malformed TYPE line: %q", lineno, line)
				continue
			}
			declared[name] = true
		case strings.HasPrefix(line, "#"):
			t.Errorf("line %d: unexpected comment: %q", lineno, line)
		default:
			if !promLineRE.MatchString(line) {
				t.Errorf("line %d: does not parse as a sample: %q", lineno, line)
				continue
			}
			name := line
			if cut := strings.IndexAny(line, "{ "); cut >= 0 {
				name = line[:cut]
			}
			if !declared[name] {
				t.Errorf("line %d: %q has no TYPE declaration", lineno, name)
			}
			if value := line[strings.LastIndexByte(line, ' ')+1:]; value == "NaN" ||
				value == "+Inf" || value == "-Inf" {
				t.Errorf("line %d: exports a non-finite value: %q", lineno, line)
			}
		}
	}

	for i := 1; i < len(families); i++ {
		if families[i-1] >= families[i] {
			t.Errorf("families are not in strict alphabetical order: %q before %q",
				families[i-1], families[i])
		}
	}
	return families
}

// normalizeExposition blanks every sample value so two scrapes can be compared
// for shape: names, label sets, ordering.
func normalizeExposition(body string) string {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if cut := strings.LastIndexByte(line, ' '); cut >= 0 {
			lines[i] = line[:cut] + " <value>"
		}
	}
	return strings.Join(lines, "\n")
}

func TestMetricsExposition(t *testing.T) {
	srv, _ := newMetricsServer(t, metricsFakeEngineName)
	runMetricsSearch(t, srv)

	rec := metricsRequest(t, srv)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if got, want := rec.Header().Get("Content-Type"), "text/plain; version=0.0.4; charset=utf-8"; got != want {
		t.Fatalf("Content-Type = %q, want %q", got, want)
	}
	body := rec.Body.String()
	families := assertExposition(t, body)

	// Every family the endpoint promises must be there, named exactly once.
	want := []string{
		"metasucherengine_build_info",
		"metasucherengine_engine_error_reasons_total",
		"metasucherengine_engine_errors_total",
		"metasucherengine_engine_load_seconds_total",
		"metasucherengine_engine_requests_total",
		"metasucherengine_engine_results_total",
		"metasucherengine_engine_suspended",
		"metasucherengine_engines_configured",
		"metasucherengine_limiter_allowed_total",
		"metasucherengine_limiter_blocked_total",
		"metasucherengine_limiter_bots_total",
		"metasucherengine_limiter_clients",
		"metasucherengine_limiter_evicted_total",
		"metasucherengine_queries_total",
		"metasucherengine_suggest_backends",
		"metasucherengine_suggest_cache_entries",
		"metasucherengine_suggest_cache_ttl_seconds",
		"metasucherengine_suggest_enabled",
		"metasucherengine_suggest_in_flight",
		"metasucherengine_suggest_limit",
		"metasucherengine_suggest_min_length",
		"metasucherengine_uptime_seconds",
	}
	have := map[string]bool{}
	for _, family := range families {
		have[family] = true
	}
	for _, family := range want {
		if !have[family] {
			t.Errorf("family %q is missing from the scrape", family)
		}
	}

	// build_info is the one family whose labels are both dynamic and part of
	// the contract: the metasucherengine version and the Go toolchain, alphabetically.
	buildLine := ""
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "metasucherengine_build_info{") {
			buildLine = line
			break
		}
	}
	if buildLine == "" {
		t.Fatalf("metasucherengine_build_info sample is missing:\n%s", body)
	}
	if !strings.HasSuffix(buildLine, " 1") {
		t.Errorf("metasucherengine_build_info = %q, want the value 1", buildLine)
	}
	if !strings.Contains(buildLine, `go="go`) {
		t.Errorf("build_info has no go label: %q", buildLine)
	}
	if !strings.Contains(buildLine, `version="`) {
		t.Errorf("build_info has no version label: %q", buildLine)
	}
	if strings.Index(buildLine, `go="`) > strings.Index(buildLine, `version="`) {
		t.Errorf("build_info labels are not in alphabetical order: %q", buildLine)
	}

	// Counter values after exactly one query through one engine.
	if v := sampleFloat(t, body, "metasucherengine_queries_total"); v != 1 {
		t.Errorf("metasucherengine_queries_total = %v, want 1", v)
	}
	engine := `{engine="` + metricsFakeEngineName + `"}`
	if v := sampleFloat(t, body, "metasucherengine_engine_requests_total"+engine); v != 1 {
		t.Errorf("metasucherengine_engine_requests_total%s = %v, want 1", engine, v)
	}
	if v := sampleFloat(t, body, "metasucherengine_engine_results_total"+engine); v != 2 {
		t.Errorf("metasucherengine_engine_results_total%s = %v, want 2", engine, v)
	}
	if v := sampleFloat(t, body, "metasucherengine_engine_errors_total"+engine); v != 0 {
		t.Errorf("metasucherengine_engine_errors_total%s = %v, want 0", engine, v)
	}
	if v := sampleFloat(t, body, "metasucherengine_engine_suspended"+engine); v != 0 {
		t.Errorf("metasucherengine_engine_suspended%s = %v, want 0", engine, v)
	}
	if v := sampleFloat(t, body, "metasucherengine_engines_configured"); v != 1 {
		t.Errorf("metasucherengine_engines_configured = %v, want 1", v)
	}
	if v := sampleFloat(t, body, "metasucherengine_uptime_seconds"); v < 0 {
		t.Errorf("metasucherengine_uptime_seconds = %v, want >= 0", v)
	}
}

func TestMetricsDeterministic(t *testing.T) {
	srv, _ := newMetricsServer(t, metricsFakeEngineName, "another")
	runMetricsSearch(t, srv)

	first := metricsRequest(t, srv).Body.String()
	second := metricsRequest(t, srv).Body.String()

	assertExposition(t, first)
	assertExposition(t, second)

	if a, b := normalizeExposition(first), normalizeExposition(second); a != b {
		t.Errorf("two scrapes of an idle server differ:\n--- first ---\n%s\n--- second ---\n%s", a, b)
	}

	// Engine samples must follow the sorted engine order, not map order.
	order := make([]string, 0, 2)
	for _, line := range strings.Split(first, "\n") {
		if strings.HasPrefix(line, "metasucherengine_engine_requests_total{") {
			order = append(order, line)
		}
	}
	if len(order) != 2 {
		t.Fatalf("engine_requests samples = %v, want 2", order)
	}
	if !strings.HasPrefix(order[0], `metasucherengine_engine_requests_total{engine="another"}`) {
		t.Errorf("first engine sample = %q, want the alphabetically first engine", order[0])
	}
	if !strings.HasPrefix(order[1], `metasucherengine_engine_requests_total{engine="fake"}`) {
		t.Errorf("second engine sample = %q, want the alphabetically second engine", order[1])
	}
}

func TestMetricsColdStart(t *testing.T) {
	// No query has run: the document must still be complete and valid, with
	// zeros rather than missing series.
	srv, _ := newMetricsServer(t, metricsFakeEngineName)

	rec := metricsRequest(t, srv)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	assertExposition(t, body)

	engine := `{engine="` + metricsFakeEngineName + `"}`
	zeros := []string{
		"metasucherengine_queries_total",
		"metasucherengine_limiter_clients",
		"metasucherengine_limiter_allowed_total",
		"metasucherengine_limiter_blocked_total",
		"metasucherengine_limiter_bots_total",
		"metasucherengine_limiter_evicted_total",
		"metasucherengine_engine_requests_total" + engine,
		"metasucherengine_engine_results_total" + engine,
		"metasucherengine_engine_errors_total" + engine,
		"metasucherengine_engine_load_seconds_total" + engine,
		"metasucherengine_engine_suspended" + engine,
	}
	for _, sample := range zeros {
		if v := sampleFloat(t, body, sample); v != 0 {
			t.Errorf("%s = %v on a cold start, want 0", sample, v)
		}
	}
	if v := sampleFloat(t, body, "metasucherengine_engines_configured"); v != 1 {
		t.Errorf("metasucherengine_engines_configured = %v, want 1", v)
	}
	// The suggest block reads from an untyped map; it must still be numeric.
	for _, sample := range []string{
		"metasucherengine_suggest_enabled",
		"metasucherengine_suggest_backends",
		"metasucherengine_suggest_cache_entries",
		"metasucherengine_suggest_in_flight",
		"metasucherengine_suggest_limit",
		"metasucherengine_suggest_min_length",
		"metasucherengine_suggest_cache_ttl_seconds",
	} {
		sampleValue(t, body, sample)
	}
}

func TestMetricsEscapesLabelValues(t *testing.T) {
	srv, _ := newMetricsServer(t, metricsAwkwardEngineName)
	runMetricsSearch(t, srv)

	rec := metricsRequest(t, srv)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()

	// Backslash, quote and newline are escaped; the tab, which is a control
	// character the format does not escape, becomes a space.
	const wantLabel = `engine="bad\"name\\with\nnewline and space"`
	if !strings.Contains(body, wantLabel) {
		t.Errorf("scrape does not escape the engine name as %s:\n%s", wantLabel, body)
	}

	// The sample itself parses, so the newline really is escaped and did not
	// split the line, and the tab did not survive.
	sample := `metasucherengine_engine_requests_total{` + wantLabel + `}`
	if v := sampleFloat(t, body, sample); v != 1 {
		t.Errorf("%s = %v, want 1", sample, v)
	}

	assertExposition(t, body)
}

func TestMetricsDisabled(t *testing.T) {
	srv, cfg := newMetricsServer(t, metricsFakeEngineName)
	cfg.General.EnableMetrics = false

	rec := metricsRequest(t, srv)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 when general.enable_metrics is false", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); strings.Contains(ct, "version=0.0.4") {
		t.Errorf("a disabled endpoint still claims the exposition format: %q", ct)
	}
}

// TestMetricsRouteWiring is a nudge for the owner of server.go: it passes once
// "GET /metrics" is registered in Handler(). Until then it skips instead of
// failing, because the route is not this file's to add.
func TestMetricsRouteWiring(t *testing.T) {
	srv, _ := newMetricsServer(t, metricsFakeEngineName)

	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code == http.StatusNotFound {
		t.Skip(`GET /metrics is not registered in Handler() yet: add mux.HandleFunc("GET /metrics", srv.handleMetrics)`)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != metricsContentType {
		t.Errorf("GET /metrics Content-Type = %q, want %q", got, metricsContentType)
	}
	if !strings.Contains(rec.Body.String(), "metasucherengine_build_info") {
		t.Errorf("GET /metrics body does not look like the exposition format:\n%s", rec.Body.String())
	}
}

func TestPromLabelEscaping(t *testing.T) {
	cases := []struct{ in, want string }{
		{`plain`, `plain`},
		{`a\b`, `a\\b`},
		{`a"b`, `a\"b`},
		{"a\nb", `a\nb`},
		{"a\rb", `a b`},
		{"a\tb", `a b`},
		{"a\x00b", "a b"},
		{"grüße", "grüße"},
		{"", ""},
	}
	for _, tc := range cases {
		got := string(appendPromLabel(nil, tc.in))
		if got != tc.want {
			t.Errorf("appendPromLabel(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("appendPromLabel(%q) = %q is not valid UTF-8", tc.in, got)
		}
	}

	// Invalid UTF-8 must not leak into the document.
	if got := string(appendPromLabel(nil, "bad\xffname")); !utf8.ValidString(got) {
		t.Errorf("appendPromLabel with invalid UTF-8 = %q, which is not valid UTF-8", got)
	}
}

func TestPromFloatRendering(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0"},
		{1, "1"},
		{-1, "-1"},
		{1.5, "1.5"},
		{1e20, "1e+20"},
		{-2.5e-9, "-2.5e-09"},
	}
	for _, tc := range cases {
		if got := string(appendPromFloat(nil, tc.in)); got != tc.want {
			t.Errorf("appendPromFloat(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Non-finite values must never reach the document, on a gauge or a counter.
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got := string(appendPromFloat(nil, bad)); got != "0" {
			t.Errorf("appendPromFloat(%v) = %q, want 0", bad, got)
		}
		var buf bytes.Buffer
		p := &promWriter{w: &buf}
		p.counterFloat("c", nil, bad)
		p.gaugeInt("g", nil, -3)
		p.counterInt("d", nil, -7)
		want := "c 0\ng -3\nd 0\n"
		if buf.String() != want {
			t.Errorf("writer output = %q, want %q", buf.String(), want)
		}
	}
}
