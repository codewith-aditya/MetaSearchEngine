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

// newWibyForTest builds the engine through the registry, so the test covers the
// init() registration and the metadata mapping as well as the parser.
func newWibyForTest(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "wiby", Engine: "wiby"})
	if err != nil {
		t.Fatalf("engine.New(wiby): %v", err)
	}
	return eng
}

func wibyFixture(t *testing.T, name string) []byte {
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

func TestWibyInfo(t *testing.T) {
	info := newWibyForTest(t).Info()
	if info.Key != "wiby" {
		t.Errorf("key = %q, want wiby", info.Key)
	}
	if info.Shortcut != "wy" {
		t.Errorf("shortcut = %q, want wy", info.Shortcut)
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

func TestWibyRequest(t *testing.T) {
	eng := newWibyForTest(t)

	// Page one is the site root with only q; wiby's own pager adds p= from the
	// second page on.
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "gopher"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if got, want := req.URL, "https://wiby.me/?q=gopher"; got != want {
		t.Errorf("page 1 URL = %q, want %q", got, want)
	}

	// p is a page number, not an offset: page 3 asks for p=3.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "mechanical keyboards", PageNo: 3})
	if err != nil {
		t.Fatalf("Request(page 3): %v", err)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("p"); got != "3" {
		t.Errorf("page 3 p = %q, want 3", got)
	}
	if got := u.Query().Get("q"); got != "mechanical keyboards" {
		t.Errorf("page 3 q = %q, want %q", got, "mechanical keyboards")
	}

	// Past MaxPage the engine opts out instead of asking for a page the site
	// does not serve.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "gopher", PageNo: 11})
	if err != nil {
		t.Fatalf("Request(page 11): %v", err)
	}
	if req != nil {
		t.Fatalf("page 11 returned a request (%q), want nil", req.URL)
	}
}

// TestWibyResponse parses testdata/wiby.html, a live capture of
// https://wiby.me/?q=gopher taken on 2026-12-27 with a Chrome user agent
// (200, 6020 bytes, 12 hits) and asserts the invariants every engine owes the
// orchestrator.
func TestWibyResponse(t *testing.T) {
	eng := newWibyForTest(t)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://wiby.me/?q=gopher",
		Body:       wibyFixture(t, "wiby.html"),
	}, &models.SearchQuery{Query: "gopher"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if got, want := len(out.Results), 12; got != want {
		t.Fatalf("got %d results, want %d (one per blockquote with a.tlink)", got, want)
	}

	complete := 0
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: URL %q is not absolute", i, res.URL)
		}
		if res.Engine != "wiby" {
			t.Errorf("result %d: engine = %q, want wiby", i, res.Engine)
		}
		if n := utf8.RuneCountInString(res.Content); n > wibySnippetRunes {
			t.Errorf("result %d: content is %d runes, want at most %d", i, n, wibySnippetRunes)
		}
		if strings.TrimSpace(res.Content) != "" {
			complete++
		}
	}
	// The assignment's floor: at least three rows carry everything a result
	// row needs, with an absolute URL.
	if complete < 3 {
		t.Fatalf("only %d results carry a snippet, want at least 3", complete)
	}

	// Pinning the first hit catches a renamed class (a.tlink → something else)
	// or a swapped field (title coming from p.url, snippet from the address
	// line).
	first := out.Results[0]
	if got, want := first.URL, "http://gopher.quux.org:70/"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Title, "Gopher"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if !strings.HasPrefix(first.Content, "Welcome to Gopherspace! You are browsing Gopher") {
		t.Errorf("first content = %q, want the page description", first.Content)
	}

	// Wiby writes the address twice (anchor href and p.url); the parser must
	// not hand the address line back as the snippet.
	for i, res := range out.Results {
		if res.Content != "" && res.Content == res.URL {
			t.Errorf("result %d: content repeats the URL (%q)", i, res.Content)
		}
	}
}

// TestWibyBreakKeepsWords covers the <br> inside a snippet. Wiby writes the
// matched excerpt directly after the description with a line break and no
// space, so a plain text walk turns "(Extender" + "An extremely comprehensive"
// into "(ExtenderAn extremely comprehensive".
func TestWibyBreakKeepsWords(t *testing.T) {
	eng := newWibyForTest(t)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://wiby.me/?q=gopher",
		Body:       wibyFixture(t, "wiby.html"),
	}, &models.SearchQuery{Query: "gopher"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	var hit *models.Result
	for i := range out.Results {
		if out.Results[i].Title == "Gopher Protocol" {
			hit = &out.Results[i]
			break
		}
	}
	if hit == nil {
		t.Fatal("result \"Gopher Protocol\" missing from the capture")
	}
	if !strings.Contains(hit.Content, "Extender An extremely comprehensive") {
		t.Errorf("content = %q, want a word break where the <br> is", hit.Content)
	}
	if strings.Contains(hit.Content, "ExtenderAn") {
		t.Errorf("content = %q, the <br> was dropped and the words were glued", hit.Content)
	}
}

func TestWibyClip(t *testing.T) {
	// The budget is honoured in runes, not bytes: a snippet of multi-byte
	// text is cut at 300 runes with the ellipsis included.
	long := strings.Repeat("Grüße ", 100)
	got := wibyClip(long, wibySnippetRunes)
	if n := utf8.RuneCountInString(got); n != wibySnippetRunes {
		t.Errorf("wibyClip = %d runes, want %d", n, wibySnippetRunes)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("wibyClip = %q, want a trailing ellipsis", got)
	}
	if !utf8.ValidString(got) {
		t.Errorf("wibyClip split a multi-byte rune: %q", got)
	}

	// Text inside the budget is returned untouched, only trimmed.
	if got, want := wibyClip("  short snippet  ", wibySnippetRunes), "short snippet"; got != want {
		t.Errorf("wibyClip kept %q, want %q", got, want)
	}
	if got := wibyClip("", wibySnippetRunes); got != "" {
		t.Errorf("wibyClip of empty = %q, want empty", got)
	}
	if got := wibyClip("abc", 1); got != "…" {
		t.Errorf("wibyClip(max 1) = %q, want the ellipsis only", got)
	}
}

// TestWibyEmpty keeps wiby's zero state a non-error: a query the index has
// nothing for answers "That's everything I could find." in a blockquote without
// a.tlink, so the engine returns zero results instead of claiming a failure.
func TestWibyEmpty(t *testing.T) {
	eng := newWibyForTest(t)

	// Live capture of https://wiby.me/?q=xjqzvbnmwplk (200, 1015 bytes).
	body := []byte(`<!DOCTYPE html>
<html>
  <body>
    <form method="get"><input type="text" name="q" value="xjqzvbnmwplk"/></form>
    <p class="pin"><br></p>
        <blockquote><p class="pin"> <br>That's everything I could find.<br>Help make me smarter by <a class="pin1" href="/submit">submitting a page</a>.</p></blockquote>
  </body>
</html>`)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://wiby.me/?q=xjqzvbnmwplk",
		Body:       body,
	}, &models.SearchQuery{Query: "xjqzvbnmwplk"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 0 {
		t.Fatalf("got %d results, want 0", len(out.Results))
	}
}

// TestWibyRelativeFallback covers a row whose anchor carries no usable href:
// the address printed in p.url is the only way to reach the target.
func TestWibyRelativeFallback(t *testing.T) {
	eng := newWibyForTest(t)

	body := []byte(`<html><body><blockquote>
		<a class="tlink" href="/relative/">Relative target</a><br>
		<p class="url">https://example.org/page</p>
		<p> Snippet text.<br>Second sentence. </p>
	</blockquote></body></html>`)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://wiby.me/?q=example",
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("got %d results, want 1", len(out.Results))
	}
	res := out.Results[0]
	if got, want := res.URL, "https://example.org/page"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
	if got, want := res.Content, "Snippet text. Second sentence."; got != want {
		t.Errorf("Content = %q, want %q", got, want)
	}
}
