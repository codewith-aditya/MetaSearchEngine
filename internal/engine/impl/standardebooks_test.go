package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// testStandardEbooks builds the engine directly, so the test asserts against
// the same defaults the registry factory hands out. The display name is the one
// the default metadata carries; a settings entry can override it.
func testStandardEbooks() *standardebooks {
	return newStandardEbooksEngine(config.EngineConfig{Name: "standard ebooks", Engine: "standardebooks"})
}

// TestStandardEbooksRegistration proves init() registered the key.
func TestStandardEbooksRegistration(t *testing.T) {
	eng, err := engine.New(config.EngineConfig{Name: "standard ebooks", Engine: "standardebooks"})
	if err != nil {
		t.Fatalf("standardebooks: engine.New: %v", err)
	}
	if got := eng.Info().Key; got != "standardebooks" {
		t.Fatalf("standardebooks: registered key = %q", got)
	}
}

// TestStandardEbooksInfo pins the contract entry: key, shortcut, categories,
// paging.
func TestStandardEbooksInfo(t *testing.T) {
	info := testStandardEbooks().Info()
	if info.Key != "standardebooks" || info.Shortcut != "seb" {
		t.Fatalf("standardebooks: key/shortcut = %q/%q, want standardebooks/seb", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 2 || info.Categories[0] != models.CategoryFiles || info.Categories[1] != models.CategoryGeneral {
		t.Fatalf("standardebooks: categories = %v, want [files general]", info.Categories)
	}
	if !info.Paging || info.MaxPage != standardebooksDefaultMaxPage {
		t.Fatalf("standardebooks: paging = %v/%d", info.Paging, info.MaxPage)
	}
}

// TestStandardEbooksRequest checks the query, the list view and the page
// parameter, including the page cap.
func TestStandardEbooksRequest(t *testing.T) {
	eng := testStandardEbooks()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "sherlock holmes", PageNo: 1})
	if err != nil {
		t.Fatalf("standardebooks: Request: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://standardebooks.org/ebooks?") {
		t.Fatalf("standardebooks: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("standardebooks: parse request URL: %v", err)
	}
	query := u.Query()
	if got := query.Get("query"); got != "sherlock holmes" {
		t.Errorf("standardebooks: query = %q", got)
	}
	if got := query.Get("view"); got != "list" {
		t.Errorf("standardebooks: view = %q, want list", got)
	}
	if got := query.Get("per-page"); got != "24" {
		t.Errorf("standardebooks: per-page = %q, want 24", got)
	}
	if query.Has("page") {
		t.Errorf("standardebooks: page 1 must not send page=, got %q", query.Get("page"))
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "sherlock holmes", PageNo: 3})
	if err != nil {
		t.Fatalf("standardebooks: Request page 3: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("standardebooks: parse page 3 URL: %v", err)
	}
	if got := u.Query().Get("page"); got != "3" {
		t.Errorf("standardebooks: page = %q, want 3", got)
	}

	// Past MaxPage the engine opts out instead of asking for a page the site
	// would answer with an empty list.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "x", PageNo: standardebooksDefaultMaxPage + 1})
	if err != nil {
		t.Fatalf("standardebooks: Request beyond max page: %v", err)
	}
	if req != nil {
		t.Fatalf("standardebooks: page %d returned a request, want nil", standardebooksDefaultMaxPage+1)
	}
}

// TestStandardEbooksResponse parses testdata/standardebooks.html, a live capture
// of https://standardebooks.org/ebooks?query=sherlock+holmes&view=list taken on
// 2026-12-27 with a browser user agent (200, 25772 bytes, 9 ebooks of 9 pages).
// The page is stored verbatim.
func TestStandardEbooksResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/standardebooks.html")
	if err != nil {
		t.Fatalf("standardebooks: read fixture: %v", err)
	}

	eng := testStandardEbooks()
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://standardebooks.org/ebooks?query=sherlock+holmes&view=list&per-page=24",
	}, &models.SearchQuery{Query: "sherlock holmes", PageNo: 1})
	if err != nil {
		t.Fatalf("standardebooks: Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("standardebooks: got %d results, want >= 3", len(res.Results))
	}

	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("standardebooks: result %d has an empty title", i)
		}
		if r.URL == "" {
			t.Errorf("standardebooks: result %d has an empty URL", i)
		}
		if !strings.HasPrefix(r.URL, "https://standardebooks.org/ebooks/") {
			t.Errorf("standardebooks: result %d URL %q is not an ebook page", i, r.URL)
		}
		if r.Content == "" {
			t.Errorf("standardebooks: result %d has an empty snippet", i)
		}
		if !utf8.ValidString(r.Content) {
			t.Errorf("standardebooks: result %d snippet is not valid UTF-8", i)
		}
		if n := utf8.RuneCountInString(r.Content); n > standardebooksSnippetChars {
			t.Errorf("standardebooks: result %d snippet is %d runes, cap is %d", i, n, standardebooksSnippetChars)
		}
		if !strings.HasPrefix(r.ThumbnailSrc, "https://standardebooks.org/images/covers/") {
			t.Errorf("standardebooks: result %d thumbnail = %q", i, r.ThumbnailSrc)
		}
		if r.ImgSrc != r.ThumbnailSrc {
			t.Errorf("standardebooks: result %d img/thumb differ: %q vs %q", i, r.ImgSrc, r.ThumbnailSrc)
		}
		if r.Engine != "standard ebooks" {
			t.Errorf("standardebooks: result %d engine = %q", i, r.Engine)
		}
		if r.Metadata["author"] == "" {
			t.Errorf("standardebooks: result %d metadata = %v, want an author", i, r.Metadata)
		}
	}

	// The relevance order is the site's own; the first hit for this query is
	// the last collection of Holmes stories in the catalogue's ranking.
	if got := res.Results[0].Title; got != "The Casebook of Sherlock Holmes" {
		t.Errorf("standardebooks: first title = %q", got)
	}
	// The list view prints length, reading ease and the subject tags, so the
	// snippet carries more than the author.
	first := res.Results[0]
	if !strings.Contains(first.Content, "words") || strings.Contains(first.Content, "· ·") {
		t.Errorf("standardebooks: first snippet = %q", first.Content)
	}
	if !strings.Contains(first.Content, "Conan Doyle") {
		t.Errorf("standardebooks: first snippet = %q, want the author", first.Content)
	}
}

// TestStandardEbooksGridView covers the grid view, which the engine does not ask
// for but which shares the item markup minus the details block: the snippet must
// still be non-empty and the cover still be found.
func TestStandardEbooksGridView(t *testing.T) {
	body := []byte(`<!DOCTYPE html><html><body>
<ol class="ebooks-list grid">
  <li typeof="schema:Book" about="/ebooks/mary-shelley/frankenstein">
    <div class="thumbnail-container"><a href="/ebooks/mary-shelley/frankenstein" property="schema:url">
      <img src="/images/covers/mary-shelley_frankenstein/x/cover@2x.jpg" property="schema:image"/></a></div>
    <p><a href="/ebooks/mary-shelley/frankenstein" property="schema:url"><span property="schema:name">Frankenstein</span></a></p>
    <p class="author" typeof="schema:Person"><a href="/ebooks/mary-shelley"><span property="schema:name">Mary Shelley</span></a></p>
  </li>
  <li typeof="schema:Book" about="/ebooks/jane-austen/pride-and-prejudice">
    <p><a href="/ebooks/jane-austen/pride-and-prejudice" property="schema:url"><span property="schema:name">Pride and Prejudice</span></a></p>
  </li>
</ol></body></html>`)

	eng := testStandardEbooks()
	res, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body},
		&models.SearchQuery{Query: "shelley"})
	if err != nil {
		t.Fatalf("standardebooks: Response: %v", err)
	}
	if len(res.Results) != 2 {
		t.Fatalf("standardebooks: got %d results, want 2", len(res.Results))
	}
	if got := res.Results[0].Title; got != "Frankenstein" {
		t.Errorf("standardebooks: first title = %q", got)
	}
	if got := res.Results[0].ThumbnailSrc; !strings.HasPrefix(got, "https://standardebooks.org/images/covers/") {
		t.Errorf("standardebooks: first cover = %q", got)
	}
	if got := res.Results[1].Content; got != "Standard Ebooks ebook" {
		t.Errorf("standardebooks: bare hit snippet = %q", got)
	}
}

// TestStandardEbooksEmptyPage proves an empty result page is not an error.
func TestStandardEbooksEmptyPage(t *testing.T) {
	eng := testStandardEbooks()
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<html><body><p>No ebooks matched.</p></body></html>`),
	}, &models.SearchQuery{Query: "zzzz"})
	if err != nil {
		t.Fatalf("standardebooks: Response: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("standardebooks: got %d results from an empty page", len(res.Results))
	}
}

// TestStandardEbooksClip pins the snippet budget, ellipsis included.
func TestStandardEbooksClip(t *testing.T) {
	long := strings.Repeat("a", standardebooksSnippetChars+50)
	if got := standardebooksClip(long, standardebooksSnippetChars); utf8.RuneCountInString(got) != standardebooksSnippetChars {
		t.Errorf("standardebooks: clipped to %d runes, want %d", utf8.RuneCountInString(got), standardebooksSnippetChars)
	}
	if got := standardebooksClip("short", standardebooksSnippetChars); got != "short" {
		t.Errorf("standardebooks: short string = %q", got)
	}
}

// TestStandardEbooksLive queries the real catalogue. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and deterministic.
func TestStandardEbooksLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live Standard Ebooks catalogue")
	}
	eng := testStandardEbooks()
	q := &models.SearchQuery{Query: "sherlock holmes", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("standardebooks: Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("standardebooks: live GET %s: %v", req.URL, err)
	}
	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("standardebooks: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("standardebooks: live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("standardebooks: live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("standardebooks live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
