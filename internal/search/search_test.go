package search

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// fakeEngineKey is the registry key of the test engine. The engine registry is
// process global and engine.Register panics on a duplicate key, so it is
// registered exactly once, from init.
const fakeEngineKey = "searchtestfake"

func init() {
	engine.Register(fakeEngineKey, func(ec config.EngineConfig) (engine.Engine, error) {
		return &fakeEngine{Base: engine.NewBase(ec, engine.Info{
			Categories: engine.JoinCategories(models.CategoryGeneral),
			Weight:     1,
		})}, nil
	})
}

// fakeEngine is a test double: its behaviour is chosen by the "mode" extra of
// the engine entry, and a successful run reads "url|title|content" lines from
// a local test endpoint so results really travel through netx.
type fakeEngine struct {
	*engine.Base
	calls atomic.Int64
}

func (f *fakeEngine) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	f.calls.Add(1)
	ec := f.Config()
	switch ec.ExtraStr("mode", "ok") {
	case "error":
		return nil, errors.New("boom")
	case "skip":
		return nil, nil
	case "slow":
		<-ctx.Done()
		return nil, ctx.Err()
	}
	url := ec.ExtraStr("url", "")
	if url == "" {
		return nil, errors.New("fake engine has no url configured")
	}
	return netx.NewRequest(http.MethodGet, url), nil
}

func (f *fakeEngine) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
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
		out.Add(f.Info().Name, res)
	}
	return out, nil
}

func callsOf(t *testing.T, s *Searcher, name string) int64 {
	t.Helper()
	eng, ok := s.Engine(name)
	if !ok {
		t.Fatalf("engine %q is not registered in the searcher", name)
	}
	fake, ok := eng.(*fakeEngine)
	if !ok {
		t.Fatalf("engine %q is %T, want *fakeEngine", name, eng)
	}
	return fake.calls.Load()
}

// newEndpoint serves one body per URL path, e.g. {"/a": "body of a"}.
func newEndpoint(t *testing.T, bodies map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := bodies[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// fakeEntry builds the settings entry of one fake engine.
func fakeEntry(name, mode, url string, timeoutSeconds float64) config.EngineConfig {
	extra := map[string]any{"mode": mode}
	if url != "" {
		extra["url"] = url
	}
	entry := config.EngineConfig{
		Name:       name,
		Engine:     fakeEngineKey,
		Categories: []string{models.CategoryGeneral},
		Extra:      extra,
	}
	if timeoutSeconds > 0 {
		timeout := timeoutSeconds
		entry.Timeout = &timeout
	}
	return entry
}

func newTestSearcher(t *testing.T, entries ...config.EngineConfig) *Searcher {
	t.Helper()
	cfg := config.Default()
	cfg.Engines = entries
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate config: %v", err)
	}
	s, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("new searcher: %v", err)
	}
	return s
}

func testQuery(engines ...string) *models.SearchQuery {
	return &models.SearchQuery{
		Query:      "golang",
		Categories: []string{models.CategoryGeneral},
		Engines:    engines,
		PageNo:     1,
	}
}

func resultURLs(results []models.Result) []string {
	out := make([]string, 0, len(results))
	for _, res := range results {
		out = append(out, res.URL)
	}
	return out
}

func sortedStrings(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

func sortedInts(in []int) []int {
	out := append([]int(nil), in...)
	sort.Ints(out)
	return out
}

func hasPair(pairs [][2]string, name, reason string) bool {
	for _, p := range pairs {
		if p[0] == name && p[1] == reason {
			return true
		}
	}
	return false
}

func TestSearchMergesResultsFromTwoEngines(t *testing.T) {
	endpoint := newEndpoint(t, map[string]string{
		"/a": "https://example.test/alpha|Alpha result|alpha snippet\n" +
			"https://example.test/shared|Shared page|short",
		// The second engine ranks the shared page first, the first engine ranks
		// it second, so the merged result holds positions 2 and 1.
		"/b": "https://example.test/shared|Shared page with the longer title|a considerably longer snippet\n" +
			"https://example.test/beta|Beta result|beta snippet",
	})

	s := newTestSearcher(t,
		fakeEntry("fake one", "ok", endpoint.URL+"/a", 0),
		fakeEntry("fake two", "ok", endpoint.URL+"/b", 0),
	)

	resp := s.Search(context.Background(), testQuery())

	if len(resp.Results) != 3 {
		t.Fatalf("got %d results, want 3 (2 unique + 2 merged): %+v", len(resp.Results), resultURLs(resp.Results))
	}
	if resp.NumberOfResults != len(resp.Results) {
		t.Errorf("NumberOfResults = %d, len(Results) = %d", resp.NumberOfResults, len(resp.Results))
	}
	if resp.Query != "golang" {
		t.Errorf("Query = %q, want %q", resp.Query, "golang")
	}
	if len(resp.UnresponsiveEngines) != 0 {
		t.Errorf("UnresponsiveEngines = %v, want none", resp.UnresponsiveEngines)
	}
	if len(resp.Timings) != 2 {
		t.Errorf("got %d timings, want one per engine (2)", len(resp.Timings))
	}

	// The shared page carries both engines and both positions, and wins on
	// score: weight = 2, 2/2 + 2/1 = 3.
	shared := resp.Results[0]
	if shared.URL != "https://example.test/shared" {
		t.Fatalf("best result = %q, want the shared page (order: %v)", shared.URL, resultURLs(resp.Results))
	}
	if got := sortedStrings(shared.Engines); len(got) != 2 || got[0] != "fake one" || got[1] != "fake two" {
		t.Errorf("shared Engines = %v, want both fake engines", shared.Engines)
	}
	if got := sortedInts(shared.Positions); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("shared Positions = %v, want [1 2]", shared.Positions)
	}
	// The published score is the merge score scaled by the relevance pass, so the
	// merge formula is asserted on its own inputs: two engines, positions 2 and 1,
	// weight 1 each -> 2/2 + 2/1 = 3.
	weights := map[string]float64{"fake one": 1, "fake two": 1}
	if got := score(&shared, weights); !almostEqual(got, 3.0) {
		t.Errorf("merge score = %v, want 3.0", got)
	}
	if shared.Score <= 0 {
		t.Errorf("published Score = %v, want the merge score scaled by relevance", shared.Score)
	}
	if shared.Title != "Shared page with the longer title" {
		t.Errorf("shared Title = %q, want the longer title", shared.Title)
	}
	if shared.Content != "a considerably longer snippet" {
		t.Errorf("shared Content = %q, want the longer snippet", shared.Content)
	}

	// The two single hits score 1 each and are ordered by URL.
	if got := resultURLs(resp.Results[1:]); got[0] != "https://example.test/alpha" || got[1] != "https://example.test/beta" {
		t.Errorf("remaining order = %v, want alpha then beta (tie break by URL)", got)
	}
	for _, res := range resp.Results {
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result URL %q does not start with http", res.URL)
		}
		if res.Title == "" {
			t.Errorf("result %q has an empty title", res.URL)
		}
	}

	// Two requests went out, one per engine, and the counters noticed.
	if a, b := callsOf(t, s, "fake one"), callsOf(t, s, "fake two"); a != 1 || b != 1 {
		t.Errorf("engine calls = (%d, %d), want (1, 1)", a, b)
	}
	snap := s.Stats().Snapshot()
	if snap.Queries != 1 {
		t.Errorf("queries counter = %d, want 1", snap.Queries)
	}
	if stat := snap.Engines["fake one"]; stat.Requests != 1 || stat.Results != 2 || stat.Errors != 0 {
		t.Errorf("stats for fake one = %+v, want 1 request, 2 results, 0 errors", stat)
	}
}

func TestSearchReportsUnresponsiveEngines(t *testing.T) {
	endpoint := newEndpoint(t, map[string]string{
		"/ok": "https://example.test/ok|Ok result|ok snippet",
	})

	s := newTestSearcher(t,
		fakeEntry("fake err", "error", "", 0),
		fakeEntry("fake slow", "slow", "", 0.05), // 50ms, well under the 1s budget
		fakeEntry("fake ok", "ok", endpoint.URL+"/ok", 0),
	)

	start := time.Now()
	resp := s.Search(context.Background(), testQuery())
	elapsed := time.Since(start)

	if !hasPair(resp.UnresponsiveEngines, "fake err", "unexpected crash") {
		t.Errorf("UnresponsiveEngines = %v, want [fake err unexpected crash]", resp.UnresponsiveEngines)
	}
	if !hasPair(resp.UnresponsiveEngines, "fake slow", "timeout") {
		t.Errorf("UnresponsiveEngines = %v, want [fake slow timeout]", resp.UnresponsiveEngines)
	}
	if len(resp.UnresponsiveEngines) != 2 {
		t.Errorf("got %d unresponsive engines, want 2: %v", len(resp.UnresponsiveEngines), resp.UnresponsiveEngines)
	}
	if elapsed > time.Second {
		t.Errorf("search took %v, the slow engine must be bounded by its 50ms timeout", elapsed)
	}

	// A failing engine never fails the query.
	if len(resp.Results) != 1 || resp.Results[0].URL != "https://example.test/ok" {
		t.Fatalf("results = %v, want just the healthy engine's hit", resultURLs(resp.Results))
	}
	if resp.NumberOfResults != len(resp.Results) {
		t.Errorf("NumberOfResults = %d, len(Results) = %d", resp.NumberOfResults, len(resp.Results))
	}
}

func TestSearchSelectsExplicitEngines(t *testing.T) {
	endpoint := newEndpoint(t, map[string]string{
		"/a": "https://example.test/alpha|Alpha result|alpha snippet",
		"/b": "https://example.test/beta|Beta result|beta snippet",
	})

	s := newTestSearcher(t,
		fakeEntry("fake one", "ok", endpoint.URL+"/a", 0),
		fakeEntry("fake two", "ok", endpoint.URL+"/b", 0),
	)

	resp := s.Search(context.Background(), testQuery("fake two"))

	if len(resp.Timings) != 1 {
		t.Errorf("got %d timings, want only the selected engine: %+v", len(resp.Timings), resp.Timings)
	}
	if got := resultURLs(resp.Results); len(got) != 1 || got[0] != "https://example.test/beta" {
		t.Fatalf("results = %v, want only the selected engine's hit", got)
	}
	if n := callsOf(t, s, "fake one"); n != 0 {
		t.Errorf("unselected engine was queried %d times, want 0", n)
	}
	if n := callsOf(t, s, "fake two"); n != 1 {
		t.Errorf("selected engine was queried %d times, want 1", n)
	}

	// An unknown engine name selects nothing at all: no engine, no results.
	resp = s.Search(context.Background(), testQuery("no such engine"))
	if len(resp.Results) != 0 || len(resp.Timings) != 0 {
		t.Errorf("unknown engine selection produced %d results and %d timings, want none", len(resp.Results), len(resp.Timings))
	}
}

func TestSearchUnknownCategoryReturnsEmptyResponse(t *testing.T) {
	s := newTestSearcher(t, fakeEntry("fake one", "ok", "", 0))

	q := &models.SearchQuery{
		Query:      "golang",
		Categories: []string{models.CategoryMusic}, // no engine serves music
		PageNo:     1,
	}
	resp := s.Search(context.Background(), q)

	if resp == nil {
		t.Fatal("Search returned nil for a category without engines")
	}
	if resp.Results == nil {
		t.Error("Results is nil, want an empty slice")
	}
	if len(resp.Results) != 0 || resp.NumberOfResults != 0 {
		t.Errorf("got %d results (Number=%d), want none", len(resp.Results), resp.NumberOfResults)
	}
	if len(resp.UnresponsiveEngines) != 0 {
		t.Errorf("UnresponsiveEngines = %v, want none", resp.UnresponsiveEngines)
	}
	if n := callsOf(t, s, "fake one"); n != 0 {
		t.Errorf("an engine outside the requested category was queried %d times", n)
	}
}

func TestSearchSkipsEngineThatDeclinesQuery(t *testing.T) {
	s := newTestSearcher(t, fakeEntry("fake skip", "skip", "", 0))

	resp := s.Search(context.Background(), testQuery())

	if len(resp.Results) != 0 {
		t.Errorf("results = %v, want none", resultURLs(resp.Results))
	}
	if len(resp.UnresponsiveEngines) != 0 {
		t.Errorf("a skipped engine must not be reported as unresponsive: %v", resp.UnresponsiveEngines)
	}
	if len(resp.Timings) != 1 {
		t.Errorf("got %d timings, want 1 for the skipped engine", len(resp.Timings))
	}
}

func TestSearchNilQuery(t *testing.T) {
	s := newTestSearcher(t, fakeEntry("fake one", "ok", "", 0))

	resp := s.Search(context.Background(), nil)
	if resp == nil {
		t.Fatal("Search(nil) returned nil")
	}
	if len(resp.Results) != 0 {
		t.Errorf("results = %v, want none", resultURLs(resp.Results))
	}
}

func TestNewSkipsUnknownEngineType(t *testing.T) {
	// An engine configured with a type no one compiled in is a warning, not a
	// fatal error, so a settings file can carry the full SearXNG list.
	endpoint := newEndpoint(t, map[string]string{
		"/a": "https://example.test/alpha|Alpha result|alpha snippet",
	})
	cfg := config.Default()
	cfg.Engines = []config.EngineConfig{
		{Name: "mystery", Engine: "no_such_engine_type", Categories: []string{models.CategoryGeneral}},
		fakeEntry("fake one", "ok", endpoint.URL+"/a", 0),
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate config: %v", err)
	}

	s, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New() rejected a settings entry with an unknown engine type: %v", err)
	}
	if len(s.Engines()) != 1 {
		t.Fatalf("got %d engines, want only the known one", len(s.Engines()))
	}
	if _, ok := s.Engine("mystery"); ok {
		t.Error("the unknown engine type was instantiated")
	}

	// Only unknown types left: nothing can serve a query, so New reports it.
	cfg.Engines = []config.EngineConfig{
		{Name: "mystery", Engine: "no_such_engine_type", Categories: []string{models.CategoryGeneral}},
	}
	if _, err := New(cfg, nil); err == nil {
		t.Fatal("New() accepted a configuration with no usable engine")
	}
}

func TestSearcherSelectionHelpers(t *testing.T) {
	s := newTestSearcher(t,
		fakeEntry("fake one", "ok", "", 0),
		fakeEntry("fake two", "ok", "", 0),
	)

	if !s.HasCategory("general") {
		t.Error("HasCategory(general) = false")
	}
	if s.HasCategory(models.CategoryMusic) {
		t.Error("HasCategory(music) = true, no engine serves it")
	}
	if got := s.Categories(); len(got) != 1 || got[0] != models.CategoryGeneral {
		t.Errorf("Categories() = %v, want [general]", got)
	}
	if got := s.EnginesByCategory("general"); len(got) != 2 {
		t.Errorf("EnginesByCategory(general) = %v, want both engines", got)
	}
	if name, ok := s.EngineByName("FAKE ONE"); !ok || name != "fake one" {
		t.Errorf("EngineByName(FAKE ONE) = (%q, %v), want (fake one, true)", name, ok)
	}

	// Shortcuts come from the settings entry; set one and resolve it.
	cfg := config.Default()
	entry := fakeEntry("fake shortcut", "ok", "", 0)
	entry.Shortcut = "fk"
	cfg.Engines = []config.EngineConfig{entry}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate config: %v", err)
	}
	s2, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("new searcher: %v", err)
	}
	if name, ok := s2.EngineByShortcut("FK"); !ok || name != "fake shortcut" {
		t.Errorf("EngineByShortcut(FK) = (%q, %v), want (fake shortcut, true)", name, ok)
	}
	if _, ok := s2.EngineByShortcut("nope"); ok {
		t.Error("EngineByShortcut(nope) resolved")
	}
}
