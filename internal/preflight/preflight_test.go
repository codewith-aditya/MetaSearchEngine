// SPDX-License-Identifier: AGPL-3.0-or-later

package preflight

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// fakeKey is the registry key of the test engine. The registry is process
// global and engine.Register panics on a duplicate key, so it is registered
// exactly once, from init.
const fakeKey = "preflightfake"

func init() {
	engine.Register(fakeKey, func(ec config.EngineConfig) (engine.Engine, error) {
		return &fakeEngine{Base: engine.NewBase(ec, engine.Info{
			Categories: engine.JoinCategories(models.CategoryGeneral),
			Weight:     1,
		})}, nil
	})
}

// fakeEngine is a test double: its behaviour comes from the "mode" extra of its
// settings entry, and a successful run reads "url|title|content" lines from a
// local test endpoint, so a probe really travels through netx.
type fakeEngine struct {
	*engine.Base

	mu          sync.Mutex
	calls       int
	lastQuery   string
	lastTimeout time.Duration
}

func (f *fakeEngine) Info() engine.Info {
	if f.Config().ExtraStr("mode", "ok") == "badinfo" {
		panic("fake engine has no info")
	}
	return f.Base.Info()
}

func (f *fakeEngine) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	f.mu.Lock()
	f.calls++
	f.lastQuery = q.Query
	f.lastTimeout = q.Timeout
	f.mu.Unlock()

	switch f.Config().ExtraStr("mode", "ok") {
	case "error":
		return nil, errors.New("boom")
	case "skip":
		return nil, nil
	case "slow":
		<-ctx.Done()
		return nil, ctx.Err()
	}
	rawURL := f.Config().ExtraStr("url", "")
	if rawURL == "" {
		return nil, errors.New("fake engine has no url configured")
	}
	return netx.NewRequest(http.MethodGet, rawURL), nil
}

func (f *fakeEngine) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	if f.Config().ExtraStr("mode", "ok") == "panic" {
		panic("fake parser exploded")
	}
	out := &engine.Results{}
	for _, line := range strings.Split(string(resp.Body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 2 {
			continue
		}
		res := models.Result{URL: parts[0], Title: parts[1]}
		if len(parts) > 2 {
			res.Content = parts[2]
		}
		out.Add(f.Base.Info().Name, res)
	}
	return out, nil
}

func (f *fakeEngine) seen() (calls int, query string, timeout time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls, f.lastQuery, f.lastTimeout
}

// newFake builds one fake engine through the registry, the way the searcher
// would.
func newFake(t *testing.T, name, mode, rawURL string) *fakeEngine {
	t.Helper()
	extra := map[string]any{"mode": mode}
	if rawURL != "" {
		extra["url"] = rawURL
	}
	eng, err := engine.New(config.EngineConfig{
		Name:       name,
		Engine:     fakeKey,
		Categories: []string{models.CategoryGeneral},
		Extra:      extra,
	})
	if err != nil {
		t.Fatalf("build fake engine %q: %v", name, err)
	}
	fake, ok := eng.(*fakeEngine)
	if !ok {
		t.Fatalf("engine %q is %T, want *fakeEngine", name, eng)
	}
	return fake
}

// newEndpoint serves two result lines on /results and an empty body on /empty.
func newEndpoint(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		switch r.URL.Path {
		case "/results":
			_, _ = io.WriteString(w, "https://example.test/one|One result|first\n"+
				"https://example.test/two|Two result|second")
		case "/empty":
			// 200 with nothing in it: an engine that answers without results.
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestStatusOf(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		results int
		want    string
	}{
		{"results", nil, 3, StatusOK},
		{"single result", nil, 1, StatusOK},
		{"no results", nil, 0, StatusEmpty},
		{"error", errors.New("boom"), 0, StatusError},
		{"error with results", errors.New("boom"), 4, StatusError},
		{"timeout", context.DeadlineExceeded, 0, StatusError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := statusOf(tc.err, tc.results); got != tc.want {
				t.Errorf("statusOf(%v, %d) = %q, want %q", tc.err, tc.results, got, tc.want)
			}
		})
	}
}

func TestSummary(t *testing.T) {
	cases := []struct {
		name    string
		results []Result
		want    string
	}{
		{"no engines", nil, "0 engines, 0 ok, 0 empty, 0 error"},
		{"one engine", []Result{{Name: "a", Status: StatusOK}}, "1 engine, 1 ok, 0 empty, 0 error"},
		{
			"mixed",
			[]Result{
				{Name: "a", Status: StatusOK},
				{Name: "b", Status: StatusOK},
				{Name: "c", Status: StatusEmpty},
				{Name: "d", Status: StatusError, Error: "boom"},
			},
			"4 engines, 2 ok, 1 empty, 1 error",
		},
		{
			"all empty",
			[]Result{{Status: StatusEmpty}, {Status: StatusEmpty}},
			"2 engines, 0 ok, 2 empty, 0 error",
		},
		{
			"unknown status counts as error",
			[]Result{{Status: StatusOK}, {Status: "bogus"}},
			"2 engines, 1 ok, 0 empty, 1 error",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Summary(tc.results); got != tc.want {
				t.Errorf("Summary() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExitCode(t *testing.T) {
	cases := []struct {
		name    string
		results []Result
		want    int
	}{
		{"no engines", nil, 0},
		{"all ok", []Result{{Status: StatusOK}, {Status: StatusOK}}, 0},
		{"ok and empty", []Result{{Status: StatusOK}, {Status: StatusEmpty}}, 0},
		{"one error", []Result{{Status: StatusOK}, {Status: StatusError}}, 1},
		{"unknown status", []Result{{Status: "bogus"}}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExitCode(tc.results); got != tc.want {
				t.Errorf("ExitCode() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestRunProbesEveryEngineOnce(t *testing.T) {
	srv := newEndpoint(t)

	ok := newFake(t, "fake ok", "ok", srv.URL+"/results")
	empty := newFake(t, "fake empty", "ok", srv.URL+"/empty")
	broken := newFake(t, "fake error", "error", "")
	crashing := newFake(t, "fake panic", "panic", srv.URL+"/results")

	var mu sync.Mutex
	proxied := map[string]bool{}
	results := Run(context.Background(),
		[]engine.Engine{ok, empty, broken, crashing},
		Options{
			Query:   "golang",
			Timeout: 2 * time.Second,
			Proxy: func(name string) *url.URL {
				mu.Lock()
				proxied[name] = true
				mu.Unlock()
				return nil
			},
		})

	want := []struct {
		name    string
		status  string
		results int
	}{
		{"fake ok", StatusOK, 2},
		{"fake empty", StatusEmpty, 0},
		{"fake error", StatusError, 0},
		{"fake panic", StatusError, 0},
	}
	if len(results) != len(want) {
		t.Fatalf("got %d results, want %d: %+v", len(results), len(want), results)
	}
	for i, w := range want {
		got := results[i]
		if got.Name != w.name || got.Status != w.status || got.Results != w.results {
			t.Errorf("results[%d] = %+v, want name %q, status %q, %d results", i, got, w.name, w.status, w.results)
		}
		if got.ElapsedMS < 0 {
			t.Errorf("results[%d].ElapsedMS = %d, want a non-negative duration", i, got.ElapsedMS)
		}
		if w.status == StatusError && got.Error == "" {
			t.Errorf("results[%d] has no error message", i)
		}
		if w.status != StatusError && got.Error != "" {
			t.Errorf("results[%d] reported %q for a healthy engine", i, got.Error)
		}
	}
	if !strings.Contains(results[2].Error, "boom") {
		t.Errorf("error result = %+v, want the adapter's error", results[2])
	}
	if !strings.Contains(results[3].Error, "panic: fake parser exploded") {
		t.Errorf("panic result = %+v, want the panic recovered and reported", results[3])
	}

	// One request per engine, no retries and no second pass.
	for _, fake := range []*fakeEngine{ok, empty, broken, crashing} {
		if calls, _, _ := fake.seen(); calls != 1 {
			t.Errorf("%s was requested %d times, want 1", fake.Info().Name, calls)
		}
	}

	// The probe query and budget reach the adapter.
	if _, query, timeout := ok.seen(); query != "golang" || timeout != 2*time.Second {
		t.Errorf("adapter saw query %q and timeout %v, want golang and 2s", query, timeout)
	}

	// Proxy routing is asked once for every engine that built a request.
	mu.Lock()
	defer mu.Unlock()
	if len(proxied) != 3 || !proxied["fake ok"] || !proxied["fake empty"] || !proxied["fake panic"] {
		t.Errorf("proxy resolver saw %v, want the three engines that built a request", proxied)
	}

	if got, wantLine := Summary(results), "4 engines, 1 ok, 1 empty, 2 error"; got != wantLine {
		t.Errorf("Summary() = %q, want %q", got, wantLine)
	}
	if got := ExitCode(results); got != 1 {
		t.Errorf("ExitCode() = %d, want 1 with a failing engine", got)
	}
}

func TestRunHonoursTimeout(t *testing.T) {
	slow := newFake(t, "fake slow", "slow", "")

	start := time.Now()
	results := Run(context.Background(), []engine.Engine{slow}, Options{Timeout: 100 * time.Millisecond})
	elapsed := time.Since(start)

	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	if results[0].Status != StatusError {
		t.Errorf("status = %q, want %q: %+v", results[0].Status, StatusError, results[0])
	}
	if !strings.Contains(results[0].Error, "deadline") {
		t.Errorf("error = %q, want the deadline the option set", results[0].Error)
	}
	if elapsed > 2*time.Second {
		t.Errorf("run took %v, the 100ms probe budget was not honoured", elapsed)
	}
	if results[0].ElapsedMS < 50 || results[0].ElapsedMS > 5000 {
		t.Errorf("ElapsedMS = %d, want roughly the 100ms budget", results[0].ElapsedMS)
	}
}

func TestRunUsesDefaultQueryAndTimeout(t *testing.T) {
	srv := newEndpoint(t)
	fake := newFake(t, "fake ok", "ok", srv.URL+"/results")

	results := Run(context.Background(), []engine.Engine{fake}, Options{})

	if len(results) != 1 || results[0].Status != StatusOK {
		t.Fatalf("results = %+v, want one ok engine", results)
	}
	_, query, timeout := fake.seen()
	if query != DefaultQuery {
		t.Errorf("adapter saw query %q, want the default %q", query, DefaultQuery)
	}
	if timeout != DefaultTimeout {
		t.Errorf("adapter saw timeout %v, want the default %v", timeout, DefaultTimeout)
	}
}

func TestRunSurvivesBrokenAdapters(t *testing.T) {
	srv := newEndpoint(t)
	// Info panics but the probe itself would succeed: the report must still
	// carry the engine, under a name the operator can look up in settings.yml.
	badInfo := newFake(t, "fake bad info", "badinfo", srv.URL+"/results")

	results := Run(context.Background(), []engine.Engine{badInfo, nil}, Options{Timeout: time.Second})

	if len(results) != 2 {
		t.Fatalf("got %d results, want 2: %+v", len(results), results)
	}
	if results[0].Name != "engine #1" {
		t.Errorf("name = %q, want the positional fallback", results[0].Name)
	}
	if results[0].Status != StatusOK || results[0].Results != 2 {
		t.Errorf("results[0] = %+v, want the probe to succeed despite the panicking Info", results[0])
	}
	if results[1].Name != "engine #2" || results[1].Status != StatusError || results[1].Error == "" {
		t.Errorf("nil engine entry = %+v, want an error result under its position", results[1])
	}
	if got := ExitCode(results); got != 1 {
		t.Errorf("ExitCode() = %d, want 1 for a nil engine entry", got)
	}
}

func TestWriteTextAndJSON(t *testing.T) {
	results := []Result{
		{Name: "fake ok", Status: StatusOK, Results: 3, ElapsedMS: 120},
		{Name: "fake error", Status: StatusError, ElapsedMS: 5000, Error: "timeout:\n  dial tcp 1.2.3.4"},
	}

	var buf bytes.Buffer
	if err := Write(&buf, results, Options{}); err != nil {
		t.Fatalf("write text report: %v", err)
	}
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if len(lines) != len(results)+1 {
		t.Fatalf("got %d lines, want the summary plus one per engine: %q", len(lines), buf.String())
	}
	if lines[0] != Summary(results) {
		t.Errorf("first line = %q, want the summary %q", lines[0], Summary(results))
	}
	if !strings.Contains(lines[1], "fake ok") || !strings.Contains(lines[1], StatusOK) || !strings.Contains(lines[1], "3") {
		t.Errorf("ok line = %q, want name, status and result count", lines[1])
	}
	if !strings.Contains(lines[2], "timeout: dial tcp 1.2.3.4") {
		t.Errorf("error line = %q, want the error collapsed onto one line", lines[2])
	}

	buf.Reset()
	if err := Write(&buf, results, Options{JSON: true}); err != nil {
		t.Fatalf("write JSON report: %v", err)
	}
	if !strings.HasPrefix(strings.TrimSpace(buf.String()), "[") {
		t.Errorf("JSON report does not start with an array: %q", buf.String())
	}
	var decoded []Result
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("decode JSON report: %v", err)
	}
	if len(decoded) != len(results) {
		t.Fatalf("decoded %d results, want %d", len(decoded), len(results))
	}
	for i := range results {
		if decoded[i] != results[i] {
			t.Errorf("decoded[%d] = %+v, want %+v", i, decoded[i], results[i])
		}
	}
}

func TestClientAndProxyResolver(t *testing.T) {
	cfg := config.Default()
	cfg.Engines = []config.EngineConfig{{
		Name:       "fake ok",
		Engine:     fakeKey,
		Categories: []string{models.CategoryGeneral},
		Proxies:    map[string]string{"all": "socks5h://127.0.0.1:9050"},
	}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate config: %v", err)
	}

	client, err := Client(cfg)
	if err != nil {
		t.Fatalf("Client() failed on a default configuration: %v", err)
	}
	if client == nil {
		t.Fatal("Client() returned nil")
	}

	// netx normalises socks5h to socks5, which is the same behaviour (Go always
	// resolves at the proxy).
	proxy := ProxyResolver(cfg, nil)
	if got := proxy("FAKE OK"); got == nil || got.String() != "socks5://127.0.0.1:9050" {
		t.Errorf("proxy for the configured engine = %v, want its socks5 entry", got)
	}
	if got := proxy("other"); got != nil {
		t.Errorf("proxy for an engine without an entry = %v, want none", got)
	}

	bad := config.Default()
	bad.Outgoing.Impersonate = "netscape"
	if _, err := Client(bad); err == nil {
		t.Fatal("Client() accepted an unknown impersonation profile")
	}
}
