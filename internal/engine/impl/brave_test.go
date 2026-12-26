package impl

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// braveFixture loads the live search.brave.com response saved in testdata/.
func braveFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "brave.html"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/brave.html is empty")
	}
	return body
}

// newBrave builds the engine through the registry, so the test also covers
// registration and the settings mapping.
func newBrave(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "brave",
		Engine:     "brave",
		Shortcut:   "br",
		Categories: []string{"general", "web"},
	})
	if err != nil {
		t.Fatalf("engine.New(brave): %v", err)
	}
	return eng
}

// braveRequestArgs parses the query string of a built request URL.
func braveRequestArgs(t *testing.T, raw string) url.Values {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse request url %q: %v", raw, err)
	}
	return u.Query()
}

func TestBraveInfo(t *testing.T) {
	info := newBrave(t).Info()
	if info.Key != "brave" {
		t.Errorf("key = %q, want brave", info.Key)
	}
	if info.Shortcut != "br" {
		t.Errorf("shortcut = %q, want br", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if !info.TimeRange {
		t.Error("time_range = false, want true")
	}
	if !info.Language {
		t.Error("language = false, want true")
	}
	found := false
	for _, c := range info.Categories {
		if c == "general" {
			found = true
		}
	}
	if !found {
		t.Errorf("categories = %v, want general", info.Categories)
	}
}

func TestBraveRequest(t *testing.T) {
	eng := newBrave(t)

	q := &models.SearchQuery{Query: "golang context", PageNo: 1, Language: "de-DE", Locale: "de-DE", TimeRange: "week", SafeSearch: 2}
	req, err := eng.Request(context.Background(), q)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, braveEndpoint+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, braveEndpoint+"?")
	}
	args := braveRequestArgs(t, req.URL)
	for key, want := range map[string]string{
		"q":          "golang context",
		"tf":         "pw",
		"safesearch": "strict",
		"lang":       "de-de",
		// Brave's own region table is lower case, which is what its web client
		// sends; the engine now reads it from the ported traits.
		"country": "de",
	} {
		if got := args.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	for _, absent := range []string{"offset", "spellcheck"} {
		if args.Has(absent) {
			t.Errorf("%s = %q on page 1, want absent", absent, args.Get(absent))
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 3})
	if err != nil {
		t.Fatalf("Request page 3: %v", err)
	}
	args = braveRequestArgs(t, req.URL)
	if got := args.Get("offset"); got != "2" {
		t.Errorf("offset = %q, want 2 (Brave counts pages from zero)", got)
	}
	if got := args.Get("spellcheck"); got != "0" {
		t.Errorf("spellcheck = %q, want 0", got)
	}
	if got := args.Get("safesearch"); got != "off" {
		t.Errorf("safesearch = %q, want off", got)
	}
	if args.Has("tf") {
		t.Errorf("tf = %q without a time range, want absent", args.Get("tf"))
	}
	if args.Has("lang") {
		t.Errorf("lang = %q for an unresolved language, want absent", args.Get("lang"))
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestBraveResponse(t *testing.T) {
	eng := newBrave(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        braveEndpoint + "?q=golang+context+package&source=web",
		Body:       braveFixture(t),
	}

	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang context package"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if res.URL == "" {
			t.Errorf("result %d: empty url", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q does not start with http", i, res.URL)
		}
		if strings.Contains(res.URL, "/go/v1/") {
			t.Errorf("result %d: url %q is a Brave cloak link", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if res.Engine != "brave" {
			t.Errorf("result %d: engine = %q, want brave", i, res.Engine)
		}
	}

	// The fixture is the live answer to q=golang context package, so the top
	// hit is pinned: the target comes from the source-site breadcrumb, and a
	// regression in the markup or in the rebuild shows up here.
	first := out.Results[0]
	if first.Title != "context package - context - Go Packages" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://pkg.go.dev/context" {
		t.Errorf("first url = %q", first.URL)
	}
	if first.Metadata["site"] != "Go Packages" {
		t.Errorf("first site label = %q, want Go Packages", first.Metadata["site"])
	}
	if first.PublishedDate == nil {
		t.Error("first result: PublishedDate not parsed from the snippet date row")
	} else if got := first.PublishedDate.Format("2006-01-02"); got != "2026-11-10" {
		t.Errorf("first published date = %q, want 2026-11-10", got)
	}
	if !strings.HasPrefix(first.Content, "Package context defines the Context type") {
		t.Errorf("first content = %q, want the snippet without the date prefix", first.Content)
	}
	// The date label is stripped from the snippet and kept as PublishedDate.
	dated := 0
	for i, res := range out.Results {
		if res.PublishedDate != nil {
			dated++
			continue
		}
		if strings.HasPrefix(res.Content, first.PublishedDate.String()) {
			t.Errorf("result %d: date label leaked into the snippet", i)
		}
	}
	if dated < 10 {
		t.Errorf("results with a parsed PublishedDate = %d, want >= 10", dated)
	}

	// A hit whose breadcrumb is a deep slug keeps the whole path.
	var deep bool
	for _, res := range out.Results {
		if res.URL == "https://dev.to/pedro-silva-dev/golang-context-package-a-guide-to-one-of-the-most-used-packages-in-go-a3g" {
			deep = true
		}
	}
	if !deep {
		t.Error("deep dev.to breadcrumb was not rebuilt into a full URL")
	}

	if len(out.Suggestions) < 3 {
		t.Errorf("suggestions = %v, want the related-query chips", out.Suggestions)
	}
	if !braveContains(out.Suggestions, "golang context best practices") {
		t.Errorf("suggestions = %v, want the first related query", out.Suggestions)
	}
}

// TestBraveResponseNonSearchPage covers a body that is not a result page at
// all (bot wall, error): it must be reported, not answered with zero hits.
func TestBraveResponseNonSearchPage(t *testing.T) {
	eng := newBrave(t)
	body := []byte(`<html><body><div>Please prove you are human.</div></body></html>`)
	if _, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: braveEndpoint, Body: body}, &models.SearchQuery{Query: "golang"}); err == nil {
		t.Fatal("Response accepted a non-search page, want an error")
	}
}

// TestBraveResponseEmpty covers a search page that simply has no organic hits:
// that is an empty answer, not an engine failure.
func TestBraveResponseEmpty(t *testing.T) {
	eng := newBrave(t)
	body := []byte(`<html><body><form data-testid="searchform"><textarea name="q">zzz</textarea></form>
		<div class="snippet svelte-jmfu5f" data-pos="0" data-type="cluster"></div></body></html>`)
	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: braveEndpoint, Body: body}, &models.SearchQuery{Query: "zzz"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("results = %d, want 0", len(out.Results))
	}
}

func TestBraveURL(t *testing.T) {
	cases := []struct{ cite, want string }{
		{"https://pkg.go.dev › context", "https://pkg.go.dev/context"},
		{"coddy.tech  › docs  › go  › context package", "https://coddy.tech/docs/go"},
		{"https://dev.to › pedro-silva-dev › golang-context-a3g", "https://dev.to/pedro-silva-dev/golang-context-a3g"},
		{"reddit.com  › r/golang  › what even is context?", "https://reddit.com/r/golang"},
		{"go.dev › blog › context", "https://go.dev/blog/context"},
		{"gobyexample.com", "https://gobyexample.com"},
		{"http://example.com › a", "http://example.com/a"},
		{"› leading crumb only", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := braveURL(tc.cite); got != tc.want {
			t.Errorf("braveURL(%q) = %q, want %q", tc.cite, got, tc.want)
		}
	}
}

// TestBraveTargetURL covers the two link shapes: an uncloaked absolute href is
// kept, a cloak token is replaced by the breadcrumb (and dropped when there is
// none, because the token is not resolvable outside Brave's WebAssembly).
func TestBraveTargetURL(t *testing.T) {
	doc := engine.ParseHTML([]byte(`<div class="snippet" data-type="web">
		<div class="result-content"><a href="/go/v1/AXY1woZOPAQUE">x</a></div>
		<cite class="snippet-url desktop-small-regular">https://go.dev › blog › context</cite>
	</div>`))
	item := engine.FindOne(doc, `//div[@data-type = "web"]`)
	if item == nil {
		t.Fatal("test fragment did not parse")
	}
	if got := braveTargetURL(item, "/go/v1/AXY1woZOPAQUE"); got != "https://go.dev/blog/context" {
		t.Errorf("cloaked href rebuilt to %q, want https://go.dev/blog/context", got)
	}
	if got := braveTargetURL(item, "https://example.com/direct"); got != "https://example.com/direct" {
		t.Errorf("absolute href = %q, want it kept", got)
	}

	bare := engine.ParseHTML([]byte(`<div class="snippet" data-type="web">
		<div class="result-content"><a href="/go/v1/AXY1woZOPAQUE">x</a></div>
	</div>`))
	item = engine.FindOne(bare, `//div[@data-type = "web"]`)
	if got := braveTargetURL(item, "/go/v1/AXY1woZOPAQUE"); got != "" {
		t.Errorf("cloak without a breadcrumb = %q, want empty", got)
	}
}

// braveContains reports whether list holds want.
func braveContains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
