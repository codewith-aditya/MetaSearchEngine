package impl

import (
	"context"
	"os"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// newMojeekEngine builds the engine through the registry, so the tests cover
// the init() registration as well as the parser.
func newMojeekEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "mojeek", Engine: "mojeek"})
	if err != nil {
		t.Fatalf("engine.New(mojeek): %v", err)
	}
	return eng
}

func mojeekFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return body
}

func mojeekAssertResults(t *testing.T, out *engine.Results, want int) {
	t.Helper()
	if out == nil {
		t.Fatal("nil results")
	}
	if len(out.Results) < want {
		t.Fatalf("got %d results, want at least %d", len(out.Results), want)
	}
	for i, res := range out.Results {
		if strings.TrimSpace(res.Title) == "" {
			t.Errorf("result %d (%s): empty title", i, res.URL)
		}
		if strings.TrimSpace(res.URL) == "" {
			t.Errorf("result %d (%q): empty URL", i, res.Title)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: URL %q does not start with http", i, res.URL)
		}
		if res.Engine == "" {
			t.Errorf("result %d: empty engine name", i)
		}
	}
}

// TestMojeekResponse parses testdata/mojeek_results.html. That file is NOT a
// live capture: Mojeek answers every /search from a non-browser client with an
// ALTCHA proof-of-work wall (see TestMojeekChallenge and the real response in
// testdata/mojeek.html), so the result markup could not be fetched. The fixture
// follows the structure SearXNG's mojeek.py parses and only uses class names
// that are still present in Mojeek's live stylesheet.
func TestMojeekResponse(t *testing.T) {
	eng := newMojeekEngine(t)
	if info := eng.Info(); info.Shortcut != "mj" || !info.Paging || !info.TimeRange {
		t.Fatalf("unexpected info: %+v", info)
	}

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://www.mojeek.com/search?q=golang+concurrency",
		Body:       mojeekFixture(t, "mojeek_results.html"),
	}, &models.SearchQuery{Query: "golang concurrency", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	mojeekAssertResults(t, out, 3)
	if len(out.Results) != 5 {
		t.Fatalf("got %d results, want 5 (the list item without a link must be skipped)", len(out.Results))
	}
	if got, want := out.Results[0].URL, "https://go.dev/tour/concurrency/11"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got := out.Results[0].Title; !strings.HasPrefix(got, "A Tour of Go") {
		t.Errorf("first title = %q", got)
	}
	if out.Results[0].Content == "" {
		t.Error("first result has no content")
	}
	// The 4th item has no overlay anchor, only h2 > a, and must still parse.
	if got := out.Results[3].URL; got != "https://github.com/golang/go/wiki/LearnConcurrency" {
		t.Errorf("result without overlay anchor: URL = %q", got)
	}
	if len(out.Suggestions) != 1 || out.Suggestions[0] != "golang concurrence" {
		t.Errorf("suggestions = %q", out.Suggestions)
	}
}

// TestMojeekChallenge verifies that the response Mojeek really serves today is
// reported as a CAPTCHA instead of silently returning zero results.
func TestMojeekChallenge(t *testing.T) {
	eng := newMojeekEngine(t)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://www.mojeek.com/search?q=golang+concurrency",
		Body:       mojeekFixture(t, "mojeek.html"),
	}, &models.SearchQuery{Query: "golang concurrency"})
	if err == nil {
		t.Fatalf("expected a CAPTCHA error, got %d results", len(out.Results))
	}
	if !strings.Contains(err.Error(), "CAPTCHA") {
		t.Fatalf("error = %q, want it to mention CAPTCHA", err)
	}
}

// TestMojeekOverlayURL keeps the SearXNG semantics: the listed URL comes from
// the overlay anchor, not from the h2 link.
func TestMojeekOverlayURL(t *testing.T) {
	eng := newMojeekEngine(t)

	body := []byte(`<html><body><ul class="results-standard"><li>` +
		`<a class="ob" href="https://example.com/target"></a>` +
		`<h2><a href="https://example.com/display">Display link</a></h2>` +
		`<p class="s">Snippet</p></li></ul></body></html>`)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://www.mojeek.com/search?q=example",
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	mojeekAssertResults(t, out, 1)
	if got, want := out.Results[0].URL, "https://example.com/target"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
	if got, want := out.Results[0].Content, "Snippet"; got != want {
		t.Errorf("Content = %q, want %q", got, want)
	}
}

func TestMojeekRequest(t *testing.T) {
	eng := newMojeekEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{
		Query: "golang", PageNo: 1, Language: "en", SafeSearch: 2,
	})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://www.mojeek.com/search?") {
		t.Errorf("URL = %q", req.URL)
	}
	for _, want := range []string{"q=golang", "safe=1"} {
		if !strings.Contains(req.URL, want) {
			t.Errorf("URL %q is missing %q", req.URL, want)
		}
	}
	if strings.Contains(req.URL, "s=") {
		t.Errorf("URL %q must not carry s= on page 1", req.URL)
	}
	if got := req.Cookies["lb"]; got != "en" {
		t.Errorf("lb cookie = %q, want en", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{
		Query: "golang", PageNo: 3, TimeRange: models.TimeRangeWeek, Locale: "en-US",
	})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	for _, want := range []string{"s=20", "since=", "safe=0"} {
		if !strings.Contains(req.URL, want) {
			t.Errorf("URL %q is missing %q", req.URL, want)
		}
	}
	if got := req.Cookies["arc"]; got != "us" {
		t.Errorf("arc cookie = %q, want us", got)
	}
}
