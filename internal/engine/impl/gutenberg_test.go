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

// testGutenberg builds the engine through its own constructor, so the
// assertions cover the metadata the registry serves in production.
func testGutenberg() *gutenberg {
	return newGutenbergEngine(config.EngineConfig{Name: "gutenberg", Engine: "gutenberg"})
}

// TestGutenbergInfo pins the contract entry: key, shortcut, categories, paging.
func TestGutenbergInfo(t *testing.T) {
	info := testGutenberg().Info()
	if info.Key != "gutenberg" || info.Shortcut != "pg" {
		t.Fatalf("gutenberg: key/shortcut = %q/%q, want gutenberg/pg", info.Key, info.Shortcut)
	}
	want := map[string]bool{models.CategoryFiles: true, models.CategoryGeneral: true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("gutenberg: categories %v missing %v", info.Categories, want)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("gutenberg: paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}
	if info.Language {
		t.Error("gutenberg: the catalogue takes no language parameter, so the trait must stay off")
	}
}

// TestGutenbergRequest checks the search URL, the item-index paging (the site
// pages with ?start_index=, not with a page number) and the opt-out past the
// last page.
func TestGutenbergRequest(t *testing.T) {
	eng := testGutenberg()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "alice in wonderland", PageNo: 1})
	if err != nil {
		t.Fatalf("gutenberg: Request: %v", err)
	}
	if req == nil {
		t.Fatal("gutenberg: Request returned nil")
	}
	if !strings.HasPrefix(req.URL, gutenbergBaseURL+gutenbergSearchPath+"?") {
		t.Fatalf("gutenberg: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("gutenberg: parse request URL: %v", err)
	}
	if got := u.Query().Get("query"); got != "alice in wonderland" {
		t.Errorf("gutenberg: query = %q, want %q", got, "alice in wonderland")
	}
	// The first page is the site's default: no index parameter.
	if got := u.Query().Get("start_index"); got != "" {
		t.Errorf("gutenberg: start_index on page 1 = %q, want none", got)
	}
	if ua := req.Header.Get("User-Agent"); !strings.HasPrefix(ua, "metasucherengine/0.1 (metasearch)") {
		t.Errorf("gutenberg: user agent = %q, want the descriptive metasucherengine agent", ua)
	}

	// Page 2 is item 26; page 3 is item 51.
	for page, want := range map[int]string{2: "26", 3: "51"} {
		req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "alice", PageNo: page})
		if err != nil {
			t.Fatalf("gutenberg: Request page %d: %v", page, err)
		}
		if u, err = url.Parse(req.URL); err != nil {
			t.Fatalf("gutenberg: parse page %d URL: %v", page, err)
		}
		if got := u.Query().Get("start_index"); got != want {
			t.Errorf("gutenberg: page %d start_index = %q, want %q", page, got, want)
		}
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "alice", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("gutenberg: Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("gutenberg: Request past MaxPage = %q, want nil", req.URL)
	}

	// A `base_url` setting points the engine at a mirror.
	mirror := newGutenbergEngine(config.EngineConfig{
		Name:   "gutenberg",
		Engine: "gutenberg",
		Extra:  map[string]any{"base_url": "https://mirror.example.org/"},
	})
	req, err = mirror.Request(context.Background(), &models.SearchQuery{Query: "alice"})
	if err != nil {
		t.Fatalf("gutenberg: Request mirror: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://mirror.example.org"+gutenbergSearchPath+"?") {
		t.Errorf("gutenberg: mirror endpoint = %q", req.URL)
	}
}

// gutenbergFixture parses the saved answer of
//
//	https://www.gutenberg.org/ebooks/search/?query=alice+in+wonderland
//
// (saved 2026-12-27, twenty-five book links, all with a cover, two without an
// author).
func gutenbergFixture(t *testing.T) *engine.Results {
	t.Helper()
	eng := testGutenberg()
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       registryFixture(t, "gutenberg.html"),
		URL:        gutenbergBaseURL + gutenbergSearchPath,
	}, &models.SearchQuery{Query: "alice in wonderland", PageNo: 1})
	if err != nil {
		t.Fatalf("gutenberg: Response: %v", err)
	}
	return out
}

// TestGutenbergResponse parses the saved live page: absolute ebook URLs, the
// author and download count as the snippet, and absolute cover images.
func TestGutenbergResponse(t *testing.T) {
	out := gutenbergFixture(t)
	if len(out.Results) != 25 {
		t.Fatalf("gutenberg: results = %d, want the 25 book links of the fixture", len(out.Results))
	}

	covers := 0
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://www.gutenberg.org/ebooks/") {
			t.Errorf("result %d: url %q is not an absolute ebook page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d: empty content", i)
		}
		if !utf8.ValidString(res.Content) {
			t.Errorf("result %d: content is not valid UTF-8", i)
		}
		if n := utf8.RuneCountInString(res.Content); n > gutenbergSnippetChars {
			t.Errorf("result %d: content is %d runes, want <= %d", i, n, gutenbergSnippetChars)
		}
		if res.ThumbnailSrc != "" {
			covers++
			if !strings.HasPrefix(res.ThumbnailSrc, "https://www.gutenberg.org/cache/epub/") {
				t.Errorf("result %d: cover %q is not an absolute cover image", i, res.ThumbnailSrc)
			}
		}
		if res.Engine != "gutenberg" {
			t.Errorf("result %d: engine = %q, want gutenberg", i, res.Engine)
		}
	}
	if covers != 25 {
		t.Errorf("gutenberg: %d results kept a cover, want the 25 the page sent", covers)
	}

	first := out.Results[0]
	if first.Title != "Alice's Adventures in Wonderland" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://www.gutenberg.org/ebooks/11" {
		t.Errorf("first url = %q, want ebook 11", first.URL)
	}
	if want := "Lewis Carroll · 127616 downloads"; first.Content != want {
		t.Errorf("first content = %q, want %q", first.Content, want)
	}

	// Two hits of the page carry no author; they keep the download count
	// instead of losing their snippet.
	noAuthor := false
	for _, res := range out.Results {
		if res.Title == "The Junior Classics, Volume 6: Old-Fashioned Tales" {
			noAuthor = true
			if !strings.Contains(res.Content, "downloads") {
				t.Errorf("gutenberg: author-less hit content = %q, want the download count", res.Content)
			}
		}
	}
	if !noAuthor {
		t.Error("gutenberg: the author-less hit of the fixture is missing from the results")
	}
	t.Logf("gutenberg: %d results, %d covers, first=%q", len(out.Results), covers, first.Content)
}

// TestGutenbergSnippet covers the snippet chain with combinations the fixture
// does not contain.
func TestGutenbergSnippet(t *testing.T) {
	cases := []struct {
		author, extra, want string
	}{
		{"Lewis Carroll", "127616 downloads", "Lewis Carroll · 127616 downloads"},
		{"Lewis Carroll", "", "Lewis Carroll"},
		{"", "25 downloads", "25 downloads"},
		{"", "", "Project Gutenberg ebook"},
	}
	for _, tc := range cases {
		if got := gutenbergSnippet(tc.author, tc.extra); got != tc.want {
			t.Errorf("gutenbergSnippet(%q, %q) = %q, want %q", tc.author, tc.extra, got, tc.want)
		}
	}

	long := strings.Repeat("a", gutenbergSnippetChars+50)
	if got := gutenbergSnippet(long, ""); utf8.RuneCountInString(got) != gutenbergSnippetChars {
		t.Errorf("gutenbergSnippet clipped to %d runes, want %d", utf8.RuneCountInString(got), gutenbergSnippetChars)
	}
	if got := gutenbergClip("short", gutenbergSnippetChars); got != "short" {
		t.Errorf("gutenbergClip kept %q, want %q", got, "short")
	}
}

// TestGutenbergResponseLayoutVariants covers the parser against a page whose
// modifier classes and missing fields differ from the live one.
func TestGutenbergResponseLayoutVariants(t *testing.T) {
	body := []byte(`<html><body><ul class="results">
		<li class="booklink last">
			<a class="link" href="/ebooks/1342"><span class="cell content">
				<span class="title">Pride and Prejudice</span>
				<span class="subtitle">Jane Austen</span>
			</span></a>
		</li>
		<li class="booklink">
			<a class="" href="/ebooks/345"><span class="cell content">
				<span class="title">Dracula</span>
			</span></a>
		</li>
		<li class="booklink">
			<a class="link" href="/ebooks/84"><span class="cell content">
				<span class="title">Frankenstein; or, The Modern Prometheus</span>
				<span class="extra">1 download</span>
			</span></a>
		</li>
		<li class="booklink"><a class="link" href="/ebooks/9"><span class="cell content"><span class="title"></span></span></a></li>
	</ul></body></html>`)
	eng := testGutenberg()
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        gutenbergBaseURL + gutenbergSearchPath,
	}, &models.SearchQuery{Query: "austen"})
	if err != nil {
		t.Fatalf("gutenberg: Response: %v", err)
	}
	if len(out.Results) != 3 {
		t.Fatalf("gutenberg: results = %d, want 3 (the untitled link is skipped)", len(out.Results))
	}
	if got, want := out.Results[0].Content, "Jane Austen"; got != want {
		t.Errorf("gutenberg: author-only snippet = %q, want %q", got, want)
	}
	if got, want := out.Results[1].Content, "Project Gutenberg ebook"; got != want {
		t.Errorf("gutenberg: label snippet = %q, want %q", got, want)
	}
	if got, want := out.Results[2].URL, "https://www.gutenberg.org/ebooks/84"; got != want {
		t.Errorf("gutenberg: url = %q, want %q", got, want)
	}
}

// TestGutenbergLive talks to www.gutenberg.org itself; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestGutenbergLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query www.gutenberg.org")
	}

	eng := testGutenberg()
	q := &models.SearchQuery{Query: "alice in wonderland", PageNo: 1}
	req, err := eng.Request(context.Background(), q)
	if err != nil {
		t.Fatalf("gutenberg: Request: %v", err)
	}
	client := netx.NewClient(config.Outgoing{RequestTimeout: 30, MaxRequestTimeout: 30})
	resp, err := client.Do(context.Background(), req)
	if err != nil {
		t.Fatalf("gutenberg: live fetch: %v", err)
	}
	out, err := eng.Response(context.Background(), resp, q)
	if err != nil {
		t.Fatalf("gutenberg: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("gutenberg: live results = %d, want >= 3", len(out.Results))
	}
	t.Logf("gutenberg live: %d results, first=%s %q", len(out.Results), out.Results[0].URL, out.Results[0].Title)
}
