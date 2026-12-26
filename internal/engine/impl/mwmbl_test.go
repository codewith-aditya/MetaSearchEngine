package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// newMwmblForTest builds the engine through the registry, so the test covers the
// init() registration as well as the parser.
func newMwmblForTest(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "mwmbl", Engine: "mwmbl"})
	if err != nil {
		t.Fatalf("engine.New(mwmbl): %v", err)
	}
	return eng
}

func mwmblFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return body
}

// TestMwmblResponse parses testdata/mwmbl.json, a live capture of
// https://api.mwmbl.org/search/?s=golang+concurrency taken on 2026-12-27 with a
// Chrome user agent (200, 9881 bytes, 16 hits).
func TestMwmblResponse(t *testing.T) {
	eng := newMwmblForTest(t)
	if info := eng.Info(); info.Shortcut != "mwm" || info.Paging || info.MaxPage != 1 {
		t.Fatalf("unexpected info: %+v", info)
	}

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://api.mwmbl.org/search/?s=golang+concurrency",
		Body:       mwmblFixture(t, "mwmbl.json"),
	}, &models.SearchQuery{Query: "golang concurrency", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The capture holds 16 hits, one of which has neither title nor extract; it
	// is dropped because a blank row helps nobody.
	if got, want := len(out.Results), 15; got != want {
		t.Fatalf("got %d results, want %d", got, want)
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d (%s): empty title", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: URL %q is not absolute", i, res.URL)
		}
		if res.Engine != "mwmbl" {
			t.Errorf("result %d: engine = %q, want mwmbl", i, res.Engine)
		}
	}
	withText := 0
	for _, res := range out.Results {
		if res.Content != "" {
			withText++
		}
	}
	if withText < 3 {
		t.Fatalf("only %d results have an extract, want at least 3", withText)
	}

	first := out.Results[0]
	if got, want := first.URL, "http://blog.golang.org/pipelines"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	// The index appends the site name and clips long titles with "…" itself;
	// both are kept verbatim rather than rewritten.
	if got, want := first.Title, "Go Concurrency Patterns: Pipelines and cancellation - The Go Pro…"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if !strings.HasPrefix(first.Content, "Go Concurrency Patterns: Pipelines and cancellation Introduction") {
		t.Errorf("first content = %q", first.Content)
	}
}

// TestMwmblFragments pins the one thing that is easy to get wrong: the API
// splits title and extract into highlighted runs whose spaces live inside the
// values, so joining the values with a separator would double every space.
func TestMwmblFragments(t *testing.T) {
	eng := newMwmblForTest(t)

	body := []byte(`[{"url":"https://example.com/a",` +
		`"title":[{"value":"Go ","is_bold":false},{"value":"Concurrency","is_bold":true}],` +
		`"extract":[{"value":"First  part ","is_bold":false},{"value":"of the extract","is_bold":true}],` +
		`"source":"mwmbl"},` +
		`{"url":"https://example.com/untitled","title":[],"extract":[],"source":"mwmbl"},` +
		`{"url":"not-a-url","title":[{"value":"Relative","is_bold":false}]}]`)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://api.mwmbl.org/search/?s=example",
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("got %d results, want 1 (the untitled hit and the relative URL are dropped)", len(out.Results))
	}
	if got, want := out.Results[0].Title, "Go Concurrency"; got != want {
		t.Errorf("Title = %q, want %q", got, want)
	}
	if got, want := out.Results[0].Content, "First part of the extract"; got != want {
		t.Errorf("Content = %q, want %q", got, want)
	}
}

// TestMwmblBadJSON keeps a truncated or proxied answer an error instead of a
// silently empty result list.
func TestMwmblBadJSON(t *testing.T) {
	eng := newMwmblForTest(t)

	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://api.mwmbl.org/search/?s=golang",
		Body:       []byte(`[{"url": `),
	}, &models.SearchQuery{Query: "golang"})
	if err == nil {
		t.Fatal("expected a parse error, got nil")
	}
	if !strings.Contains(err.Error(), "mwmbl") {
		t.Errorf("error = %q, want it to name the engine", err)
	}
}

func TestMwmblRequest(t *testing.T) {
	eng := newMwmblForTest(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang concurrency", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse URL %q: %v", req.URL, err)
	}
	if got, want := parsed.Path, "/search/"; got != want {
		t.Errorf("path = %q, want %q (the slash-less form only redirects)", got, want)
	}
	// "s" is the parameter the deployed API actually reads; "q" is ignored.
	if got, want := parsed.Query().Get("s"), "golang concurrency"; got != want {
		t.Errorf("s = %q, want %q", got, want)
	}
	if _, ok := parsed.Query()["q"]; ok {
		t.Errorf("URL %q must not carry the ignored q= parameter", req.URL)
	}
	if got, want := req.Header.Get("Accept"), "application/json"; got != want {
		t.Errorf("Accept = %q, want %q", got, want)
	}

	// The whole hit list arrives in one answer, so page 2 opts out rather than
	// repeating the same request.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang concurrency", PageNo: 2})
	if err != nil {
		t.Fatalf("Request(page 2): %v", err)
	}
	if req != nil {
		t.Fatalf("page 2 returned a request (%q), want nil", req.URL)
	}
}
