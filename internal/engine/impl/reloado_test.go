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

// newReloadoForTest builds the engine through the registry, so the test covers
// the init() registration and the metadata mapping as well as the parser.
func newReloadoForTest(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "reloado", Engine: "reloado"})
	if err != nil {
		t.Fatalf("engine.New(reloado): %v", err)
	}
	return eng
}

func reloadoFixture(t *testing.T, name string) []byte {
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

func TestReloadoInfo(t *testing.T) {
	info := newReloadoForTest(t).Info()
	if info.Key != "reloado" {
		t.Errorf("key = %q, want reloado", info.Key)
	}
	if info.Shortcut != "rel" {
		t.Errorf("shortcut = %q, want rel", info.Shortcut)
	}
	if !info.Paging || info.MaxPage != 10 {
		t.Errorf("paging = %v, maxPage = %d, want true/10", info.Paging, info.MaxPage)
	}
	if info.Language {
		t.Error("language = true, want false: the index answers in the language it crawled")
	}
	want := map[string]bool{models.CategoryGeneral: true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestReloadoRequest(t *testing.T) {
	eng := newReloadoForTest(t)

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
	if got, want := parsed.Path, "/search"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	if got := parsed.Query().Get("q"); got != "golang" {
		t.Errorf("q = %q, want golang", got)
	}
	// Page one is the bare query; page= is the pager's parameter.
	if _, ok := parsed.Query()["page"]; ok {
		t.Errorf("page 1 URL %q must not carry page=", req.URL)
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

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 11})
	if err != nil {
		t.Fatalf("Request(page 11): %v", err)
	}
	if req != nil {
		t.Fatalf("page 11 returned a request (%q), want nil", req.URL)
	}
}

// TestReloadoResponse parses testdata/reloado.html, a live capture of
// https://reloado.com/search?q=golang taken on 2026-12-27 with a Chrome user
// agent (200, 85960 bytes, 35 rows) and asserts the invariants every engine owes
// the orchestrator.
func TestReloadoResponse(t *testing.T) {
	eng := newReloadoForTest(t)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://reloado.com/search?q=golang",
		Body:       reloadoFixture(t, "reloado.html"),
	}, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(out.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(out.Results))
	}
	if got, want := len(out.Results), 35; got != want {
		t.Errorf("got %d results, want %d (one per row of the capture)", got, want)
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d (%s): empty title", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: URL %q is not absolute", i, res.URL)
		}
		if res.Engine != "reloado" {
			t.Errorf("result %d: engine = %q, want reloado", i, res.Engine)
		}
		if n := utf8.RuneCountInString(res.Content); n > reloadoSnippetRunes {
			t.Errorf("result %d: content is %d runes, want at most %d", i, n, reloadoSnippetRunes)
		}
	}

	first := out.Results[0]
	if got, want := first.URL, "https://de.wikipedia.org/wiki/Go_%28Programmiersprache%29"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Title, "Go (Programmiersprache)"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if !strings.HasPrefix(first.Content, "Go (auch Golang) ist") {
		t.Errorf("first content = %q, want the excerpt block", first.Content)
	}
}

// TestReloadoResponseSkipsRelatedKeepsTheRow covers the anchor that a positional
// selector would pick by mistake: each row also carries a "result-extra" block
// of related hits, whose anchors are not the row's own target.
func TestReloadoResponseSkipsRelatedKeepsTheRow(t *testing.T) {
	eng := newReloadoForTest(t)

	body := []byte(`<html><body>
		<div class="result-item">
			<a href="https://example.org/related">Related hit</a>
			<h2 class="result-title h6 m-0"><a href="https://example.org/page">Example Title</a></h2>
			<div class="result-excerpt">Snippet text.</div>
			<div class="result-extra"><a href="https://example.org/more">more from this site</a></div>
		</div>
		<div class="result-item">
			<div class="result-excerpt">excerpt without a title heading</div>
		</div>
	</body></html>`)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://reloado.com/search?q=example",
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("got %d results, want 1", len(out.Results))
	}
	if got, want := out.Results[0].URL, "https://example.org/page"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
	if got, want := out.Results[0].Content, "Snippet text."; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

func TestReloadoClip(t *testing.T) {
	got := reloadoClip(strings.Repeat("Grüße Welt ", 40), reloadoSnippetRunes)
	if n := utf8.RuneCountInString(got); n != reloadoSnippetRunes {
		t.Errorf("clip = %d runes, want %d", n, reloadoSnippetRunes)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("clip = %q, want a trailing ellipsis", got)
	}
	if !utf8.ValidString(got) {
		t.Errorf("clip split a multi-byte rune: %q", got)
	}
	if got, want := reloadoClip("  kurz  ", reloadoSnippetRunes), "kurz"; got != want {
		t.Errorf("clip kept %q, want %q", got, want)
	}
}
