package impl

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// newMarginaliaForTest builds the engine through the registry, so the test
// covers the init() registration as well as the parser.
func newMarginaliaForTest(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "marginalia", Engine: "marginalia"})
	if err != nil {
		t.Fatalf("engine.New(marginalia): %v", err)
	}
	return eng
}

func marginaliaFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return body
}

// TestMarginaliaResponse parses testdata/marginalia.json, a live capture of
// https://api.marginalia.nu/public/search/golang%20concurrency taken on
// 2026-12-27 with a Chrome user agent (200, 9255 bytes, 20 hits of 11 pages).
func TestMarginaliaResponse(t *testing.T) {
	eng := newMarginaliaForTest(t)
	if info := eng.Info(); info.Shortcut != "mg" || !info.Paging || info.MaxPage != 10 {
		t.Fatalf("unexpected info: %+v", info)
	}

	body := marginaliaFixture(t, "marginalia.json")

	// The envelope is decoded by the same types the parser uses, so the page
	// metadata the parser ignores is still checked against the capture.
	var answer marginaliaAnswer
	if err := json.Unmarshal(body, &answer); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}
	if answer.Page != 1 || answer.Pages != 11 {
		t.Errorf("envelope page/pages = %d/%d, want 1/11", answer.Page, answer.Pages)
	}
	if answer.Query != "golang concurrency" {
		t.Errorf("envelope query = %q", answer.Query)
	}
	if len(answer.Results) != 20 {
		t.Errorf("envelope results = %d, want 20", len(answer.Results))
	}

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://api.marginalia.nu/public/search/golang%20concurrency",
		Body:       body,
	}, &models.SearchQuery{Query: "golang concurrency", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if got, want := len(out.Results), 20; got != want {
		t.Fatalf("got %d results, want %d", got, want)
	}
	complete := 0
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d (%s): empty title", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: URL %q is not absolute", i, res.URL)
		}
		if res.Engine != "marginalia" {
			t.Errorf("result %d: engine = %q, want marginalia", i, res.Engine)
		}
		if res.Content != "" {
			complete++
		}
	}
	if complete < 3 {
		t.Fatalf("only %d results have a snippet, want at least 3", complete)
	}

	first := out.Results[0]
	if got, want := first.URL, "https://husobee.github.io/golang/concurrency/2015/12/09/golang-concurrency.html"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if !strings.HasPrefix(first.Title, "golang concurrency empirical evidence") {
		t.Errorf("first title = %q", first.Title)
	}
	if !strings.HasPrefix(first.Content, "It would seem that the golang concurrency was too much") {
		t.Errorf("first content = %q", first.Content)
	}
}

// TestMarginaliaRequest checks the two things the endpoint insists on: the query
// is a path segment and paging is "page".
func TestMarginaliaRequest(t *testing.T) {
	eng := newMarginaliaForTest(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang concurrency", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if got, want := req.URL, "https://api.marginalia.nu/public/search/golang%20concurrency"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
	if got, want := req.Header.Get("Accept"), "application/json"; got != want {
		t.Errorf("Accept = %q, want %q", got, want)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang concurrency", PageNo: 3})
	if err != nil {
		t.Fatalf("Request(page 3): %v", err)
	}
	if got, want := req.URL, "https://api.marginalia.nu/public/search/golang%20concurrency?page=3"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}

	// A slash in the query must not turn into a second path segment.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "rust/cargo", PageNo: 1})
	if err != nil {
		t.Fatalf("Request(slash): %v", err)
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse URL %q: %v", req.URL, err)
	}
	if got, want := parsed.Path, "/public/search/rust/cargo"; got != want {
		t.Errorf("decoded path = %q, want %q", got, want)
	}
	if !strings.Contains(req.URL, "rust%2Fcargo") {
		t.Errorf("URL = %q, want the slash escaped as %%2F", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 11})
	if err != nil {
		t.Fatalf("Request(page 11): %v", err)
	}
	if req != nil {
		t.Fatalf("page 11 returned a request (%q), want nil", req.URL)
	}
}

// TestMarginaliaDropsUntitled keeps an empty hit out of the result list: the API
// has been seen to answer with a hit whose title is blank, and a blank row is
// worse than a shorter list.
func TestMarginaliaDropsUntitled(t *testing.T) {
	eng := newMarginaliaForTest(t)

	body := []byte(`{"page":1,"pages":1,"query":"example","results":[` +
		`{"url":"https://example.com/a","title":"A","description":"One"},` +
		`{"url":"https://example.com/b","title":"","description":"Two"}]}`)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://api.marginalia.nu/public/search/example",
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("got %d results, want 1", len(out.Results))
	}
	if got, want := out.Results[0].URL, "https://example.com/a"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
}
