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

// newFyndForTest builds the engine through the registry, so the test covers the
// init() registration and the metadata mapping as well as the parser.
func newFyndForTest(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "fynd", Engine: "fynd"})
	if err != nil {
		t.Fatalf("engine.New(fynd): %v", err)
	}
	return eng
}

func fyndFixture(t *testing.T, name string) []byte {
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

func TestFyndInfo(t *testing.T) {
	info := newFyndForTest(t).Info()
	if info.Key != "fynd" {
		t.Errorf("key = %q, want fynd", info.Key)
	}
	if info.Shortcut != "fynd" {
		t.Errorf("shortcut = %q, want fynd", info.Shortcut)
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

func TestFyndRequest(t *testing.T) {
	eng := newFyndForTest(t)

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
	if got := parsed.Query().Get("search"); got != "golang" {
		t.Errorf("search = %q, want golang", got)
	}
	// offset is zero based, so page one is requested without it.
	if _, ok := parsed.Query()["offset"]; ok {
		t.Errorf("page 1 URL %q must not carry offset=", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 2})
	if err != nil {
		t.Fatalf("Request(page 2): %v", err)
	}
	if parsed, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := parsed.Query().Get("offset"); got != "10" {
		t.Errorf("page 2 offset = %q, want 10 (the site's own next link)", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 4})
	if err != nil {
		t.Fatalf("Request(page 4): %v", err)
	}
	if parsed, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := parsed.Query().Get("offset"); got != "30" {
		t.Errorf("page 4 offset = %q, want 30", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 11})
	if err != nil {
		t.Fatalf("Request(page 11): %v", err)
	}
	if req != nil {
		t.Fatalf("page 11 returned a request (%q), want nil", req.URL)
	}
}

// TestFyndResponse parses testdata/fynd.html, a live capture of
// https://fynd.bot/?search=golang taken on 2026-12-27 with a Chrome user agent
// (200, 62632 bytes, 10 rows) and asserts the invariants every engine owes the
// orchestrator.
func TestFyndResponse(t *testing.T) {
	eng := newFyndForTest(t)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://fynd.bot/?search=golang",
		Body:       fyndFixture(t, "fynd.html"),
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
		if res.Engine != "fynd" {
			t.Errorf("result %d: engine = %q, want fynd", i, res.Engine)
		}
		if n := utf8.RuneCountInString(res.Content); n > fyndSnippetRunes {
			t.Errorf("result %d: content is %d runes, want at most %d", i, n, fyndSnippetRunes)
		}
	}

	// The title anchor also holds the favicon <span>; its text must not end up in
	// the title.
	first := out.Results[0]
	if got, want := first.URL, "https://golang.com.br/"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Title, "Go (Golang) em Português: Documentação, Tutoriais e Vagas"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if !strings.HasPrefix(first.Content, "Documentação e tutoriais de Go") {
		t.Errorf("first content = %q, want the description block", first.Content)
	}
}

// TestFyndResponseSkipsRowsWithoutTitle keeps a row without a title anchor out of
// the result list instead of adding an unclickable blank.
func TestFyndResponseSkipsRowsWithoutTitle(t *testing.T) {
	eng := newFyndForTest(t)

	body := []byte(`<html><body>
		<div class="result-item">
			<div class="result-inner"><div class="result-body">
				<div class="title-line"><a href="https://example.org/a"><span class="mobile-favicon"><img src="x"></span> Kept</a></div>
				<div class="description">Snippet.</div>
			</div></div>
		</div>
		<div class="result-item"><div class="result-inner"><div class="result-body">
			<div class="url-container"><span class="url">https://example.org/no-title</span></div>
		</div></div></div>
	</body></html>`)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://fynd.bot/?search=example",
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("got %d results, want 1", len(out.Results))
	}
	if got, want := out.Results[0].Title, "Kept"; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}
}

func TestFyndClip(t *testing.T) {
	got := fyndClip(strings.Repeat("Grüße Welt ", 40), fyndSnippetRunes)
	if n := utf8.RuneCountInString(got); n != fyndSnippetRunes {
		t.Errorf("clip = %d runes, want %d", n, fyndSnippetRunes)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("clip = %q, want a trailing ellipsis", got)
	}
	if !utf8.ValidString(got) {
		t.Errorf("clip split a multi-byte rune: %q", got)
	}
	if got, want := fyndClip("  short  ", fyndSnippetRunes), "short"; got != want {
		t.Errorf("clip kept %q, want %q", got, want)
	}
}
