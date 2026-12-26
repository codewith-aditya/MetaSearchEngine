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

// newSeznamForTest builds the engine through the registry, so the test covers
// the init() registration as well as the parser.
func newSeznamForTest(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "seznam", Engine: "seznam"})
	if err != nil {
		t.Fatalf("engine.New(seznam): %v", err)
	}
	return eng
}

func seznamFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return body
}

// TestSeznamResponse parses testdata/seznam.html, a live capture of
// https://search.seznam.cz/?q=golang+concurrency taken on 2026-12-27 with a
// Chrome user agent (200, 211964 bytes, 10 organic hits).
func TestSeznamResponse(t *testing.T) {
	eng := newSeznamForTest(t)
	if info := eng.Info(); info.Shortcut != "szn" || !info.Paging || info.MaxPage != 10 {
		t.Fatalf("unexpected info: %+v", info)
	}

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://search.seznam.cz/?q=golang+concurrency&count=10",
		Body:       seznamFixture(t, "seznam.html"),
	}, &models.SearchQuery{Query: "golang concurrency", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if got, want := len(out.Results), 10; got != want {
		t.Fatalf("got %d results, want %d (one per a[data-e-a=heading] in the capture)", got, want)
	}
	withSnippet := 0
	for i, res := range out.Results {
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: URL %q is not absolute", i, res.URL)
		}
		if res.Title == "" {
			t.Errorf("result %d (%s): empty title", i, res.URL)
		}
		if res.Engine != "seznam" {
			t.Errorf("result %d: engine = %q, want seznam", i, res.Engine)
		}
		if res.Content != "" {
			withSnippet++
		}
	}
	// Seznam leaves the snippet box out for a few result types; the capture has
	// nine snippets for ten hits. The assertion asks for enough complete rows to
	// be a real result list, not for a snippet on every row.
	if withSnippet < 3 {
		t.Fatalf("only %d results have a snippet, want at least 3", withSnippet)
	}

	first := out.Results[0]
	if got, want := first.URL, "https://acceltc.com/golang/"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Title, "Golang – Acceltc – Accel Technology Consulting"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if !strings.HasPrefix(first.Content, "Golang has many advantages") {
		t.Errorf("first content = %q", first.Content)
	}

	// Title highlights arrive as <b class=sec> inside the heading; they must be
	// flattened to text rather than leaking markup.
	if got := out.Results[1].Title; got != "Golang Concurrency Explained with Best Practices | GoLinuxCloud" {
		t.Errorf("second title = %q", got)
	}
}

// TestSeznamRelativeURL proves a relative href is resolved against the search
// host instead of being dropped: the live page uses absolute links today, and
// the parser must not depend on that.
func TestSeznamRelativeURL(t *testing.T) {
	eng := newSeznamForTest(t)

	body := []byte(`<html><body>` +
		`<div data-n-id="i1"><h3><a data-e-a="heading" href="/doc/1">Relative hit</a></h3>` +
		`<div data-n-id="i2"><div><span>Snippet one</span></div></div></div>` +
		`<div data-n-id="i3"><h3><a data-e-a="heading" href="//example.com/two">Protocol relative</a></h3></div>` +
		`</body></html>`)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://search.seznam.cz/?q=example",
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("got %d results, want 2", len(out.Results))
	}
	if got, want := out.Results[0].URL, "https://search.seznam.cz/doc/1"; got != want {
		t.Errorf("relative URL = %q, want %q", got, want)
	}
	if got, want := out.Results[0].Content, "Snippet one"; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
	if got, want := out.Results[1].URL, "https://example.com/two"; got != want {
		t.Errorf("protocol relative URL = %q, want %q", got, want)
	}
	if got := out.Results[1].Content; got != "" {
		t.Errorf("content = %q, want empty (that box has no snippet div)", got)
	}
}

func TestSeznamRequest(t *testing.T) {
	eng := newSeznamForTest(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang concurrency", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://search.seznam.cz/?") {
		t.Errorf("URL = %q", req.URL)
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse URL %q: %v", req.URL, err)
	}
	query := parsed.Query()
	if got, want := query.Get("q"), "golang concurrency"; got != want {
		t.Errorf("q = %q, want %q", got, want)
	}
	if got, want := query.Get("count"), "10"; got != want {
		t.Errorf("count = %q, want %q", got, want)
	}
	if _, ok := query["from"]; ok {
		t.Errorf("page 1 must not carry from=, URL = %q", req.URL)
	}
	if got, want := req.Header.Get("Accept-Language"), "cs,en;q=0.8"; got != want {
		t.Errorf("Accept-Language = %q, want %q", got, want)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{
		Query: "goroutiny", PageNo: 3, Language: "cs",
	})
	if err != nil {
		t.Fatalf("Request(page 3): %v", err)
	}
	parsed, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse URL %q: %v", req.URL, err)
	}
	if got, want := parsed.Query().Get("from"), "20"; got != want {
		t.Errorf("from = %q, want %q", got, want)
	}
	if got := req.Header.Get("Accept-Language"); !strings.HasPrefix(got, "cs-CZ,cs") {
		t.Errorf("Accept-Language = %q, want it to start with cs-CZ,cs", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "goroutiny", PageNo: 2, Language: "de"})
	if err != nil {
		t.Fatalf("Request(page 2, de): %v", err)
	}
	if got, want := req.Header.Get("Accept-Language"), "de,en;q=0.8"; got != want {
		t.Errorf("Accept-Language = %q, want %q", got, want)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "goroutiny", PageNo: 11})
	if err != nil {
		t.Fatalf("Request(page 11): %v", err)
	}
	if req != nil {
		t.Fatalf("page 11 returned a request (%q), want nil", req.URL)
	}
}
