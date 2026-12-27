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

// newEncyclosearchForTest builds the engine through the registry, so the test
// covers the init() registration and the metadata mapping as well as the parser.
func newEncyclosearchForTest(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "encyclosearch", Engine: "encyclosearch"})
	if err != nil {
		t.Fatalf("engine.New(encyclosearch): %v", err)
	}
	return eng
}

func encyclosearchFixture(t *testing.T, name string) []byte {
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

func TestEncyclosearchInfo(t *testing.T) {
	info := newEncyclosearchForTest(t).Info()
	if info.Key != "encyclosearch" {
		t.Errorf("key = %q, want encyclosearch", info.Key)
	}
	if info.Shortcut != "ecs" {
		t.Errorf("shortcut = %q, want ecs", info.Shortcut)
	}
	if !info.Paging || info.MaxPage != 10 {
		t.Errorf("paging = %v, maxPage = %d, want true/10", info.Paging, info.MaxPage)
	}
	if info.Weight != 1.0 {
		t.Errorf("weight = %v, want 1.0", info.Weight)
	}
	want := map[string]bool{models.CategoryGeneral: true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestEncyclosearchRequest(t *testing.T) {
	eng := newEncyclosearchForTest(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got, want := parsed.Path, "/encyclosphere/search"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	args := parsed.Query()
	if got := args.Get("q"); got != "golang" {
		t.Errorf("q = %q, want golang", got)
	}
	// page is 1-based and resultsPerPage is the page size the endpoint honours.
	if got := args.Get("page"); got != "1" {
		t.Errorf("page = %q, want 1", got)
	}
	if got := args.Get("resultsPerPage"); got != "15" {
		t.Errorf("resultsPerPage = %q, want 15", got)
	}
	if got, want := req.Header.Get("Accept"), "application/json"; got != want {
		t.Errorf("Accept = %q, want %q", got, want)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 3})
	if err != nil {
		t.Fatalf("Request(page 3): %v", err)
	}
	if parsed, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := parsed.Query().Get("page"); got != "3" {
		t.Errorf("page 3 page = %q, want 3", got)
	}

	// Past MaxPage the engine opts out instead of asking for a page the API
	// does not serve.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 11})
	if err != nil {
		t.Fatalf("Request(page 11): %v", err)
	}
	if req != nil {
		t.Fatalf("page 11 returned a request (%q), want nil", req.URL)
	}
}

// TestEncyclosearchResponse parses testdata/encyclosearch.json, a live capture of
// https://encyclosearch.org/encyclosphere/search?page=1&q=golang&resultsPerPage=15
// taken on 2026-12-27 with a Chrome user agent (200, 6328 bytes, 15 hits of 79
// matches, PageCount 6) and asserts the invariants every engine owes the
// orchestrator.
func TestEncyclosearchResponse(t *testing.T) {
	eng := newEncyclosearchForTest(t)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://encyclosearch.org/encyclosphere/search?page=1&q=golang&resultsPerPage=15",
		Body:       encyclosearchFixture(t, "encyclosearch.json"),
	}, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(out.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(out.Results))
	}
	if got, want := len(out.Results), 15; got != want {
		t.Errorf("got %d results, want %d (one per row of the capture)", got, want)
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d (%s): empty title", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: URL %q is not absolute", i, res.URL)
		}
		if res.Engine != "encyclosearch" {
			t.Errorf("result %d: engine = %q, want encyclosearch", i, res.Engine)
		}
		if n := utf8.RuneCountInString(res.Content); n > encyclosearchSnippetRunes {
			t.Errorf("result %d: content is %d runes, want at most %d", i, n, encyclosearchSnippetRunes)
		}
	}

	// The first hit is the PCMag encyclopedia entry, and its publisher is folded
	// into the snippet so the row says where the article comes from.
	first := out.Results[0]
	if got, want := first.URL, "https://www.pcmag.com/encyclopedia/term/golang"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Title, "Golang"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if got, want := first.Content, "pcmag: The Go programming language. See Go."; got != want {
		t.Errorf("first content = %q, want %q", got, want)
	}
}

// TestEncyclosearchResponseDropsBlankRows keeps a malformed row out of the
// result list: a hit without a target, or with a relative one, would render as an
// unclickable blank.
func TestEncyclosearchResponseDropsBlankRows(t *testing.T) {
	eng := newEncyclosearchForTest(t)

	body := []byte(`{"ResultsCount": 4, "PageCount": 1, "Results": [
		{"SourceURL": "https://example.org/a", "Title": "Kept", "Description": "Snippet"},
		{"SourceURL": "", "Title": "No target", "Description": "dropped"},
		{"SourceURL": "/relative", "Title": "Relative target", "Description": "dropped"},
		{"SourceURL": "https://example.org/b", "Title": "", "Description": "dropped"}
	]}`)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://encyclosearch.org/encyclosphere/search?page=1&q=example",
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("got %d results, want 1", len(out.Results))
	}
	// Without a publisher the snippet is not prefixed with a separator.
	if got, want := out.Results[0].Content, "Snippet"; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

// TestEncyclosearchBadJSON keeps a truncated or proxied answer an error instead
// of a silently empty result list.
func TestEncyclosearchBadJSON(t *testing.T) {
	eng := newEncyclosearchForTest(t)

	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://encyclosearch.org/encyclosphere/search?q=golang",
		Body:       []byte(`{"Results": [`),
	}, &models.SearchQuery{Query: "golang"})
	if err == nil {
		t.Fatal("expected a parse error, got nil")
	}
	if !strings.Contains(err.Error(), "encyclosearch") {
		t.Errorf("error = %q, want it to name the engine", err)
	}
}

func TestEncyclosearchClip(t *testing.T) {
	long := strings.Repeat("Grüße Welt ", 40)
	got := encyclosearchClip(long, encyclosearchSnippetRunes)
	if n := utf8.RuneCountInString(got); n != encyclosearchSnippetRunes {
		t.Errorf("clip = %d runes, want %d", n, encyclosearchSnippetRunes)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("clip = %q, want a trailing ellipsis", got)
	}
	if !utf8.ValidString(got) {
		t.Errorf("clip split a multi-byte rune: %q", got)
	}
	if got, want := encyclosearchClip("  short  ", encyclosearchSnippetRunes), "short"; got != want {
		t.Errorf("clip kept %q, want %q", got, want)
	}
	if got := encyclosearchClip("", encyclosearchSnippetRunes); got != "" {
		t.Errorf("clip of empty = %q, want empty", got)
	}
}
