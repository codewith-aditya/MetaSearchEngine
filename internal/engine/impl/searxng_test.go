// SPDX-License-Identifier: AGPL-3.0-or-later

package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// searxngFixtureEndpoint is the call the saved payload documents:
//
//	GET http://127.0.0.1:8900/search?q=golang+context&format=json
//
// The fixture is a **real capture**: the JSON document this project's own
// server answers on /search?format=json, taken from a live run (the JSON shape
// is SearXNG's, which this project reproduces field by field, see
// ARCHITECTURE.md §1). It was captured locally because every public SearXNG
// instance reachable from the development host gates format=json: all 80
// instances of https://searx.space answered the probe with an antibot challenge
// page (`searx.be`, `baresearch.org`), HTTP 429 (`priv.au`, `opnxng.com`) or an
// authentication redirect (`search.seddens.net`). The capture keeps the six
// leading results of the original 149, unmodified, plus the suggestion list and
// the unresponsive_engines array.
const searxngFixtureEndpoint = "http://127.0.0.1:8900/search?q=golang+context&format=json"

func searxngTestEngine(t *testing.T, base string) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:   "searxng",
		Engine: "searxng",
		Extra:  map[string]any{"base_url": base},
	})
	if err != nil {
		t.Fatalf("engine.New(searxng): %v", err)
	}
	return eng
}

// TestSearxngMissingBaseURL proves the instance URL is read from the settings
// entry and that its absence is a clear error.
func TestSearxngMissingBaseURL(t *testing.T) {
	_, err := engine.New(config.EngineConfig{Name: "searxng", Engine: "searxng"})
	if err == nil {
		t.Fatal("engine.New(searxng) without base_url succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("error = %v, want it to name the missing base_url option", err)
	}
}

// TestSearxngRejectsBadBaseURL proves a malformed instance URL is refused at
// start-up instead of on every query.
func TestSearxngRejectsBadBaseURL(t *testing.T) {
	for _, base := range []string{"searx.example.org", "ftp://searx.example.org", "https://"} {
		if _, err := engine.New(config.EngineConfig{
			Name:   "searxng",
			Engine: "searxng",
			Extra:  map[string]any{"base_url": base},
		}); err == nil {
			t.Errorf("base_url %q was accepted, want an error", base)
		}
	}
}

func TestSearxngRequest(t *testing.T) {
	eng := searxngTestEngine(t, "https://searx.example.org/")

	req, err := eng.Request(context.Background(), &models.SearchQuery{
		Query:      "  golang   context ",
		PageNo:     3,
		Language:   "de",
		SafeSearch: 2,
		TimeRange:  "week",
	})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for a supported page")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request URL %q: %v", req.URL, err)
	}
	if got, want := parsed.Host, "searx.example.org"; got != want {
		t.Errorf("host = %q, want %q", got, want)
	}
	if got, want := parsed.Path, "/search"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	params := parsed.Query()
	for key, want := range map[string]string{
		"q":          "golang context",
		"format":     "json",
		"pageno":     "3",
		"language":   "de",
		"safesearch": "2",
		"time_range": "week",
	} {
		if got := params.Get(key); got != want {
			t.Errorf("query param %s = %q, want %q", key, got, want)
		}
	}
	if got := req.Header.Get("Accept"); got != "application/json" {
		t.Errorf("Accept = %q, want application/json", got)
	}
}

// TestSearxngResponse parses the real capture.
func TestSearxngResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/searxng.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/searxng.json is empty")
	}

	eng := searxngTestEngine(t, "http://127.0.0.1:8900")
	res, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body},
		&models.SearchQuery{Query: "golang context"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(res.Results))
	}
	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("result %d has no title: %+v", i, r)
		}
		if !strings.HasPrefix(r.URL, "http") {
			t.Errorf("result %d URL = %q, want an absolute http URL", i, r.URL)
		}
		if r.Engine != "searxng" {
			t.Errorf("result %d engine = %q, want searxng", i, r.Engine)
		}
		if got := len([]rune(r.Content)); got > searxngSnippet {
			t.Errorf("result %d content = %d runes, want at most %d", i, got, searxngSnippet)
		}
	}

	first := res.Results[0]
	if got, want := first.URL, "https://pkg.go.dev/context"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Title, "context package - context - Go Packages"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if got, want := first.Metadata["sources"], "duckduckgo, rightdao, google"; got != want {
		t.Errorf("first sources = %q, want %q", got, want)
	}
	if got, want := first.Metadata["instance_category"], "general"; got != want {
		t.Errorf("first instance category = %q, want %q", got, want)
	}
	if !strings.HasPrefix(first.Content, "See https://blog.golang.org/context") {
		t.Errorf("first content = %q, want the instance snippet", first.Content)
	}

	if len(res.Suggestions) < 3 {
		t.Fatalf("got %d suggestions, want the instance's list", len(res.Suggestions))
	}
	if got, want := res.Suggestions[0], "golang context example"; got != want {
		t.Errorf("first suggestion = %q, want %q", got, want)
	}
}

// TestSearxngPublishedDate proves a dated hit from an instance keeps its date;
// the capture for "golang context" carries none, so this uses an inline
// document with the field the API documents.
func TestSearxngPublishedDate(t *testing.T) {
	eng := searxngTestEngine(t, "https://searx.example.org")
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body: []byte(`{"results":[{"url":"https://example.com/a","title":"A",` +
			`"content":"body","publishedDate":"2024-05-06T09:00:00+00:00"}]}`),
	}, &models.SearchQuery{Query: "a"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) != 1 {
		t.Fatalf("got %d results, want 1", len(res.Results))
	}
	if res.Results[0].PublishedDate == nil {
		t.Fatal("publishedDate was dropped")
	}
	if got, want := res.Results[0].PublishedDate.Year(), 2024; got != want {
		t.Errorf("published year = %d, want %d", got, want)
	}
}

// TestSearxngAntibotPage proves an HTML answer is an error that names the
// instance, not an empty result set. This is the shape every public instance
// returned during development.
func TestSearxngAntibotPage(t *testing.T) {
	eng := searxngTestEngine(t, "https://searx.be")
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<!doctype html><html><head><title>Verifying your browser…</title></head></html>`),
	}, &models.SearchQuery{Query: "golang"})
	if err == nil {
		t.Fatal("an HTML challenge page was not reported as an error")
	}
	if !strings.Contains(err.Error(), "searx.be") || !strings.Contains(err.Error(), "did not answer JSON") {
		t.Errorf("error = %v, want it to name the instance and the missing JSON", err)
	}
}

// TestSearxngInstanceError proves the instance's own error object is reported.
func TestSearxngInstanceError(t *testing.T) {
	eng := searxngTestEngine(t, "https://searx.example.org")
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"error":"search error: too many requests"}`),
	}, &models.SearchQuery{Query: "golang"})
	if err == nil {
		t.Fatal("an instance error was not reported")
	}
	if !strings.Contains(err.Error(), "too many requests") {
		t.Errorf("error = %v, want the instance message", err)
	}
}

// TestSearxngEmptyAnswer proves a search without hits is an empty result set.
func TestSearxngEmptyAnswer(t *testing.T) {
	eng := searxngTestEngine(t, "https://searx.example.org")
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"query":"zzqqxx","number_of_results":0,"results":[],"suggestions":[],"unresponsive_engines":[]}`),
	}, &models.SearchQuery{Query: "zzqqxx"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("got %d results, want none", len(res.Results))
	}
}

// TestSearxngSnippetCap proves the 300 rune budget, ellipsis included.
func TestSearxngSnippetCap(t *testing.T) {
	clipped := searxngClip(strings.Repeat("é", 400), searxngSnippet)
	if got := len([]rune(clipped)); got != searxngSnippet {
		t.Errorf("clipped content = %d runes, want %d", got, searxngSnippet)
	}
}

// TestSearxngLive queries a real instance. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 and SEARXNG_BASE_URL are set; the instance must
// serve format=json (search.formats in its settings.yml).
func TestSearxngLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 and SEARXNG_BASE_URL to query a live SearXNG instance")
	}
	base := strings.TrimSpace(os.Getenv("SEARXNG_BASE_URL"))
	if base == "" {
		t.Skip("set SEARXNG_BASE_URL to query a live SearXNG instance")
	}
	eng, err := engine.New(config.EngineConfig{
		Name:   "searxng",
		Engine: "searxng",
		Extra:  map[string]any{"base_url": base},
	})
	if err != nil {
		t.Fatalf("engine.New(searxng): %v", err)
	}

	q := &models.SearchQuery{Query: "golang context", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("searxng: Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("searxng: live request: %v", err)
	}
	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("searxng: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("searxng: live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("searxng: live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("searxng live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
