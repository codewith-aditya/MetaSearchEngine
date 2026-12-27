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

// newRawwebForTest builds the engine through the registry, so the test covers
// the init() registration and the metadata mapping as well as the parser.
func newRawwebForTest(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "rawweb", Engine: "rawweb"})
	if err != nil {
		t.Fatalf("engine.New(rawweb): %v", err)
	}
	return eng
}

func rawwebFixture(t *testing.T, name string) []byte {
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

func TestRawwebInfo(t *testing.T) {
	info := newRawwebForTest(t).Info()
	if info.Key != "rawweb" {
		t.Errorf("key = %q, want rawweb", info.Key)
	}
	if info.Shortcut != "rw" {
		t.Errorf("shortcut = %q, want rw", info.Shortcut)
	}
	if !info.Paging || info.MaxPage != 10 {
		t.Errorf("paging = %v, maxPage = %d, want true/10", info.Paging, info.MaxPage)
	}
	want := map[string]bool{models.CategoryGeneral: true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

// TestRawwebRequest pins the two parameters the API really reads: "keyword"
// (not "q") and the "lang" wildcard, which has to survive URL encoding.
func TestRawwebRequest(t *testing.T) {
	eng := newRawwebForTest(t)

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
	if got, want := parsed.Host, "api.rawweb.org"; got != want {
		t.Errorf("host = %q, want %q", got, want)
	}
	args := parsed.Query()
	if got := args.Get("keyword"); got != "golang" {
		t.Errorf("keyword = %q, want golang", got)
	}
	if _, ok := args["q"]; ok {
		t.Errorf("URL %q must not carry the ignored q= parameter", req.URL)
	}
	if got := args.Get("lang"); got != "*" {
		t.Errorf("lang = %q, want * (the wildcard, not an empty language)", got)
	}
	if got := args.Get("page"); got != "1" {
		t.Errorf("page = %q, want 1", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 4})
	if err != nil {
		t.Fatalf("Request(page 4): %v", err)
	}
	if parsed, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := parsed.Query().Get("page"); got != "4" {
		t.Errorf("page 4 page = %q, want 4", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 11})
	if err != nil {
		t.Fatalf("Request(page 11): %v", err)
	}
	if req != nil {
		t.Fatalf("page 11 returned a request (%q), want nil", req.URL)
	}
}

// TestRawwebResponse parses testdata/rawweb.json, a live capture of
// https://api.rawweb.org/api/search?keyword=golang&lang=%2A&page=1 taken on
// 2026-12-27 with a Chrome user agent (200, 3949 bytes, 10 rows of 2205
// matches) and asserts the invariants every engine owes the orchestrator.
func TestRawwebResponse(t *testing.T) {
	eng := newRawwebForTest(t)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://api.rawweb.org/api/search?keyword=golang&lang=%2A&page=1",
		Body:       rawwebFixture(t, "rawweb.json"),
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
		if res.Engine != "rawweb" {
			t.Errorf("result %d: engine = %q, want rawweb", i, res.Engine)
		}
		if strings.Contains(res.Title, "<em>") || strings.Contains(res.Content, "<em>") {
			t.Errorf("result %d: highlight markup survived: %q / %q", i, res.Title, res.Content)
		}
		if n := utf8.RuneCountInString(res.Content); n > rawwebSnippetRunes {
			t.Errorf("result %d: content is %d runes, want at most %d", i, n, rawwebSnippetRunes)
		}
	}

	// The first row's title is only the highlighted query, which the parser has
	// to unwrap to "Golang".
	first := out.Results[0]
	if got, want := first.URL, "https://kula.blog/posts/golang/"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Title, "Golang"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if first.PublishedDate == nil {
		t.Error("first result: publish_time was not decoded into a date")
	}
}

// TestRawwebText covers the two things title and content carry: the <em>
// highlight around the match and HTML entities from the feed body.
func TestRawwebText(t *testing.T) {
	if got, want := rawwebText("<em>Go</em>lang &#34;quoted&#34; &amp; more"), `Golang "quoted" & more`; got != want {
		t.Errorf("rawwebText = %q, want %q", got, want)
	}
	if got := rawwebText(""); got != "" {
		t.Errorf("rawwebText of empty = %q, want empty", got)
	}
	// A value with no markup is returned unchanged, whitespace collapsed.
	if got, want := rawwebText("  plain   text  "), "plain text"; got != want {
		t.Errorf("rawwebText = %q, want %q", got, want)
	}
}

// TestRawwebBadJSON keeps a truncated answer an error instead of a silently
// empty result list.
func TestRawwebBadJSON(t *testing.T) {
	eng := newRawwebForTest(t)

	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://api.rawweb.org/api/search?keyword=golang",
		Body:       []byte(`{"total": 1, "data": [`),
	}, &models.SearchQuery{Query: "golang"})
	if err == nil {
		t.Fatal("expected a parse error, got nil")
	}
	if !strings.Contains(err.Error(), "rawweb") {
		t.Errorf("error = %q, want it to name the engine", err)
	}
}

func TestRawwebClip(t *testing.T) {
	got := rawwebClip(strings.Repeat("Grüße Welt ", 40), rawwebSnippetRunes)
	if n := utf8.RuneCountInString(got); n != rawwebSnippetRunes {
		t.Errorf("clip = %d runes, want %d", n, rawwebSnippetRunes)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("clip = %q, want a trailing ellipsis", got)
	}
	if !utf8.ValidString(got) {
		t.Errorf("clip split a multi-byte rune: %q", got)
	}
	if got, want := rawwebClip("  short  ", rawwebSnippetRunes), "short"; got != want {
		t.Errorf("clip kept %q, want %q", got, want)
	}
	if got := rawwebClip("", rawwebSnippetRunes); got != "" {
		t.Errorf("clip of empty = %q, want empty", got)
	}
}
