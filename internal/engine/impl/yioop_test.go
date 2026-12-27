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

// newYioopForTest builds the engine through the registry, so the test covers the
// init() registration and the metadata mapping as well as the parser.
func newYioopForTest(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "yioop", Engine: "yioop"})
	if err != nil {
		t.Fatalf("engine.New(yioop): %v", err)
	}
	return eng
}

func yioopFixture(t *testing.T, name string) []byte {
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

func TestYioopInfo(t *testing.T) {
	info := newYioopForTest(t).Info()
	if info.Key != "yioop" {
		t.Errorf("key = %q, want yioop", info.Key)
	}
	if info.Shortcut != "yio" {
		t.Errorf("shortcut = %q, want yio", info.Shortcut)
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

// TestYioopRequest pins the two things the instance needs: the c=search
// parameter the front page's own form posts, and the consent cookie without
// which every search answers 403.
func TestYioopRequest(t *testing.T) {
	eng := newYioopForTest(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang concurrency"})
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
	if got, want := parsed.Host, "yioop.com"; got != want {
		t.Errorf("host = %q, want %q", got, want)
	}
	args := parsed.Query()
	if got := args.Get("q"); got != "golang concurrency" {
		t.Errorf("q = %q, want %q", got, "golang concurrency")
	}
	if got := args.Get("c"); got != "search" {
		t.Errorf("c = %q, want search", got)
	}
	// Page one is the bare search: limit is the zero based batch number.
	if _, ok := args["limit"]; ok {
		t.Errorf("page 1 URL %q must not carry limit=", req.URL)
	}
	if got := yioopCookie(req, yioopConsentCookie); got != yioopConsentValue {
		t.Errorf("cookie %s = %q, want %q", yioopConsentCookie, got, yioopConsentValue)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 2})
	if err != nil {
		t.Fatalf("Request(page 2): %v", err)
	}
	if parsed, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := parsed.Query().Get("limit"); got != "1" {
		t.Errorf("page 2 limit = %q, want 1 (the page's own next link)", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 11})
	if err != nil {
		t.Fatalf("Request(page 11): %v", err)
	}
	if req != nil {
		t.Fatalf("page 11 returned a request (%q), want nil", req.URL)
	}
}

// yioopCookie returns the value of one cookie on the request, or "".
func yioopCookie(req *netx.Request, name string) string {
	return req.Cookies[name]
}

// TestYioopResponse parses testdata/yioop.html, a live capture of
// https://yioop.com/?q=golang+concurrency&c=search taken on 2026-12-27 with a
// Chrome user agent and the consent cookie (200, 48328 bytes, nine rows) and
// asserts the invariants every engine owes the orchestrator.
func TestYioopResponse(t *testing.T) {
	eng := newYioopForTest(t)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://yioop.com/?q=golang+concurrency&c=search",
		Body:       yioopFixture(t, "yioop.html"),
	}, &models.SearchQuery{Query: "golang concurrency"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(out.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(out.Results))
	}
	if got, want := len(out.Results), 9; got != want {
		t.Errorf("got %d results, want %d (one per row of the capture)", got, want)
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d (%s): empty title", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: URL %q is not absolute", i, res.URL)
		}
		if res.Engine != "yioop" {
			t.Errorf("result %d: engine = %q, want yioop", i, res.Engine)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if n := utf8.RuneCountInString(res.Content); n > yioopSnippetRunes {
			t.Errorf("result %d: content is %d runes, want at most %d", i, n, yioopSnippetRunes)
		}
	}

	first := out.Results[0]
	if got, want := first.URL, "https://dev.to/manojkhatri2026/the-thread-battle-go-concurrency-vs-nodejs-event-loop-from-first-principles-498g"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Title, "The Thread Battle: Go Concurrency vs. Node.js Event Loop from First Principles - DEV Community"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	// The snippet is the <p> that follows the title heading, not the word cloud
	// and score line that sit above it in .result-details.
	if !strings.HasPrefix(first.Content, "When building high-concurrency backend services") {
		t.Errorf("first content = %q, want the paragraph after the heading", first.Content)
	}
	if strings.Contains(first.Content, "Score:") || strings.Contains(first.Content, "Words:") {
		t.Errorf("first content = %q, it picked up the word cloud or the score line", first.Content)
	}
}

// TestYioopResponseSkipsRowsWithoutHeading keeps a row without a title anchor
// out of the result list instead of adding an unclickable blank, and resolves a
// relative target against the instance instead of dropping it.
func TestYioopResponseSkipsRowsWithoutHeading(t *testing.T) {
	eng := newYioopForTest(t)

	body := []byte(`<html><body>
		<div class="search-results">
			<div class="result"><h2><a href="https://example.org/a">Kept</a></h2><p>Snippet.</p></div>
			<div class="result"><div class="result-details">no heading at all</div></div>
			<div class="result"><h2><a href="">No target</a></h2><p>dropped.</p></div>
			<div class="result"><h2><a href="/relative">Relative</a></h2><p>Resolved.</p></div>
		</div>
	</body></html>`)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://yioop.com/?q=example&c=search",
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
	if got, want := out.Results[1].URL, "https://yioop.com/relative"; got != want {
		t.Errorf("relative URL = %q, want %q", got, want)
	}
}

// TestYioopEmpty keeps the zero state a non-error: the instance answers a query
// its index has nothing for with the normal page and no rows.
func TestYioopEmpty(t *testing.T) {
	eng := newYioopForTest(t)

	body := []byte(`<html><body><h2 class="search-stats">(0 Results)</h2>
		<div id='search-body' class="search-body"><div class="search-results"></div></div></body></html>`)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://yioop.com/?q=xjqzvbnmwplk&c=search",
		Body:       body,
	}, &models.SearchQuery{Query: "xjqzvbnmwplk"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 0 {
		t.Fatalf("got %d results, want 0", len(out.Results))
	}
}

func TestYioopClip(t *testing.T) {
	got := yioopClip(strings.Repeat("Grüße Welt ", 40), yioopSnippetRunes)
	if n := utf8.RuneCountInString(got); n != yioopSnippetRunes {
		t.Errorf("clip = %d runes, want %d", n, yioopSnippetRunes)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("clip = %q, want a trailing ellipsis", got)
	}
	if !utf8.ValidString(got) {
		t.Errorf("clip split a multi-byte rune: %q", got)
	}
	if got, want := yioopClip("  short  ", yioopSnippetRunes), "short"; got != want {
		t.Errorf("clip kept %q, want %q", got, want)
	}
	if got := yioopClip("abc", 1); got != "…" {
		t.Errorf("clip(max 1) = %q, want the ellipsis only", got)
	}
}
