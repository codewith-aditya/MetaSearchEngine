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

// newAuthenticForTest builds the engine through the registry, so the test covers
// the init() registration and the metadata mapping as well as the parser.
func newAuthenticForTest(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "authentic", Engine: "authentic"})
	if err != nil {
		t.Fatalf("engine.New(authentic): %v", err)
	}
	return eng
}

func authenticFixture(t *testing.T, name string) []byte {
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

func TestAuthenticInfo(t *testing.T) {
	info := newAuthenticForTest(t).Info()
	if info.Key != "authentic" {
		t.Errorf("key = %q, want authentic", info.Key)
	}
	if info.Shortcut != "aut" {
		t.Errorf("shortcut = %q, want aut", info.Shortcut)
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

func TestAuthenticRequest(t *testing.T) {
	eng := newAuthenticForTest(t)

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
	if got, want := parsed.Host, "authentic.inbeta.cc"; got != want {
		t.Errorf("host = %q, want %q", got, want)
	}
	if got := parsed.Query().Get("q"); got != "golang" {
		t.Errorf("q = %q, want golang", got)
	}
	// p is zero based, so page one is requested without it.
	if _, ok := parsed.Query()["p"]; ok {
		t.Errorf("page 1 URL %q must not carry p=", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 2})
	if err != nil {
		t.Fatalf("Request(page 2): %v", err)
	}
	if parsed, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := parsed.Query().Get("p"); got != "1" {
		t.Errorf("page 2 p = %q, want 1", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 11})
	if err != nil {
		t.Fatalf("Request(page 11): %v", err)
	}
	if req != nil {
		t.Fatalf("page 11 returned a request (%q), want nil", req.URL)
	}
}

// TestAuthenticResponse parses testdata/authentic.html, a live capture of
// https://authentic.inbeta.cc/?q=golang taken on 2026-12-27 with a Chrome user
// agent (200, 18531 bytes, 10 rows of 295 matches) and asserts the invariants
// every engine owes the orchestrator.
func TestAuthenticResponse(t *testing.T) {
	eng := newAuthenticForTest(t)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://authentic.inbeta.cc/?q=golang",
		Body:       authenticFixture(t, "authentic.html"),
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
		if res.Engine != "authentic" {
			t.Errorf("result %d: engine = %q, want authentic", i, res.Engine)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if n := utf8.RuneCountInString(res.Content); n > authenticSnippetRunes {
			t.Errorf("result %d: content is %d runes, want at most %d", i, n, authenticSnippetRunes)
		}
	}

	first := out.Results[0]
	if got, want := first.URL, "https://github.com/danielmiessler/fabric"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if !strings.HasPrefix(first.Title, "GitHub - danielmiessler/Fabric") {
		t.Errorf("first title = %q, want the anchor text", first.Title)
	}
	if !strings.HasPrefix(first.Content, "…For Intel based macs or linux # Golang environment variables") {
		t.Errorf("first content = %q, want the snippet block", first.Content)
	}
}

// TestAuthenticResponseSkipsRowsWithoutLink keeps a row without a title anchor
// out of the result list instead of adding an unclickable blank.
func TestAuthenticResponseSkipsRowsWithoutLink(t *testing.T) {
	eng := newAuthenticForTest(t)

	body := []byte(`<html><body>
		<ol class="res" start="1">
			<li><a class="t" href="https://example.org/a">Kept</a><div class="s">Snippet.</div>
				<div class="u">example.org <span>-</span> 4 KB</div></li>
			<li><div class="s">no anchor at all</div></li>
			<li><a class="t" href="not-a-url">Relative</a></li>
		</ol>
	</body></html>`)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://authentic.inbeta.cc/?q=example",
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("got %d results, want 2", len(out.Results))
	}
	if got, want := out.Results[0].Content, "Snippet."; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
	// A relative href is resolved against the site instead of being dropped.
	if got, want := out.Results[1].URL, "https://authentic.inbeta.cc/not-a-url"; got != want {
		t.Errorf("relative URL = %q, want %q", got, want)
	}
}

func TestAuthenticClip(t *testing.T) {
	got := authenticClip(strings.Repeat("Grüße Welt ", 40), authenticSnippetRunes)
	if n := utf8.RuneCountInString(got); n != authenticSnippetRunes {
		t.Errorf("clip = %d runes, want %d", n, authenticSnippetRunes)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("clip = %q, want a trailing ellipsis", got)
	}
	if !utf8.ValidString(got) {
		t.Errorf("clip split a multi-byte rune: %q", got)
	}
	if got, want := authenticClip("  short  ", authenticSnippetRunes), "short"; got != want {
		t.Errorf("clip kept %q, want %q", got, want)
	}
}
