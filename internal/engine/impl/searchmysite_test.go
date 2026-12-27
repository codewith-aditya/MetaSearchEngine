package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// newSearchmysiteForTest builds the engine through the registry, so the test
// covers the init() registration and the metadata mapping as well as the parser.
func newSearchmysiteForTest(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "searchmysite", Engine: "searchmysite"})
	if err != nil {
		t.Fatalf("engine.New(searchmysite): %v", err)
	}
	return eng
}

func searchmysiteFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	if len(body) == 0 {
		t.Fatalf("fixture %s is empty", name)
	}
	return body
}

func TestSearchmysiteInfo(t *testing.T) {
	info := newSearchmysiteForTest(t).Info()
	if info.Key != "searchmysite" {
		t.Errorf("key = %q, want searchmysite", info.Key)
	}
	if info.Shortcut != "sms" {
		t.Errorf("shortcut = %q, want sms", info.Shortcut)
	}
	// Page two is behind a Cloudflare challenge, so the engine advertises no
	// paging at all.
	if info.Paging || info.MaxPage != 1 {
		t.Errorf("paging = %v, maxPage = %d, want false/1", info.Paging, info.MaxPage)
	}
	want := map[string]bool{models.CategoryGeneral: true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestSearchmysiteRequest(t *testing.T) {
	eng := newSearchmysiteForTest(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got, want := parsed.Path, "/search/"; got != want {
		t.Errorf("path = %q, want %q (the slash-less form redirects)", got, want)
	}
	if got := parsed.Query().Get("q"); got != "golang" {
		t.Errorf("q = %q, want golang", got)
	}
	if _, ok := parsed.Query()["page"]; ok {
		t.Errorf("page 1 URL %q must not carry page=", req.URL)
	}

	// Page two opts out instead of asking for a page Cloudflare refuses.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 2})
	if err != nil {
		t.Fatalf("Request(page 2): %v", err)
	}
	if req != nil {
		t.Fatalf("page 2 returned a request (%q), want nil", req.URL)
	}
}

// TestSearchmysiteResponse parses testdata/searchmysite.html, a live capture of
// https://searchmysite.net/search/?q=golang taken on 2026-12-27 with a Chrome
// user agent (200, 24818 bytes, 10 rows) and asserts the invariants every engine
// owes the orchestrator.
func TestSearchmysiteResponse(t *testing.T) {
	eng := newSearchmysiteForTest(t)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://searchmysite.net/search/?q=golang",
		Body:       searchmysiteFixture(t, "searchmysite.html"),
	}, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(out.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(out.Results))
	}
	if got, want := len(out.Results), 10; got != want {
		t.Errorf("got %d results, want %d (one per row of the capture)", got, want)
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d (%s): empty title", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: URL %q is not absolute", i, res.URL)
		}
		if res.Engine != "searchmysite" {
			t.Errorf("result %d: engine = %q, want searchmysite", i, res.Engine)
		}
		if n := utf8.RuneCountInString(res.Content); n > searchmysiteSnippetRunes {
			t.Errorf("result %d: content is %d runes, want at most %d", i, n, searchmysiteSnippetRunes)
		}
	}

	first := out.Results[0]
	if got, want := first.URL, "https://rachsmith.com/"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Title, "Rach Smith's notes & nuggets"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if !strings.Contains(first.Content, "golang") {
		t.Errorf("first content = %q, want the highlighted snippet", first.Content)
	}
}

// TestSearchmysiteSubresultsIgnored covers the per-domain rows that sit inside
// the same result div: only the a.result-link target is the hit, so the row is
// not duplicated and the title comes from the span, not from the subresults.
func TestSearchmysiteSubresultsIgnored(t *testing.T) {
	eng := newSearchmysiteForTest(t)

	body := []byte(`<html><body>
		<div class="search-result sms-b-72">
			<h2><a href="https://example.org/page" class="result-title">
				<span class="result-title-txt">Example Title</span></a></h2>
			<p class="sms-p3"><a href="https://example.org/page" class="result-link">https://example.org/page</a></p>
			<p id="result-hightlight" class="sms-p1">  Snippet   text  </p>
			<p class="sms-p3 sms-subresult"><a href="?q=example&amp;domain=example.org" class="result-title-other">All 3 results from example.org</a></p>
		</div>
		<div class="search-result sms-b-72">
			<h2><a href="/relative" class="result-title"><span class="result-title-txt">Relative</span></a></h2>
		</div>
	</body></html>`)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://searchmysite.net/search/?q=example",
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("got %d results, want 1 (the row without a.result-link is dropped)", len(out.Results))
	}
	if got, want := out.Results[0].Title, "Example Title"; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}
	if got, want := out.Results[0].Content, "Snippet text"; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

func TestSearchmysiteClip(t *testing.T) {
	got := searchmysiteClip(strings.Repeat("Grüße Welt ", 40), searchmysiteSnippetRunes)
	if n := utf8.RuneCountInString(got); n != searchmysiteSnippetRunes {
		t.Errorf("clip = %d runes, want %d", n, searchmysiteSnippetRunes)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("clip = %q, want a trailing ellipsis", got)
	}
	if !utf8.ValidString(got) {
		t.Errorf("clip split a multi-byte rune: %q", got)
	}
	if got, want := searchmysiteClip("  short  ", searchmysiteSnippetRunes), "short"; got != want {
		t.Errorf("clip kept %q, want %q", got, want)
	}
	if got := searchmysiteClip("", searchmysiteSnippetRunes); got != "" {
		t.Errorf("clip of empty = %q, want empty", got)
	}
}
