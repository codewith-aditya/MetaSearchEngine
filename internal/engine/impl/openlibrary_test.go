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

// testOpenLibrary builds the engine directly, so the test asserts against the
// same defaults the registry factory hands out.
func testOpenLibrary() *openlibrary {
	return newOpenLibraryEngine(config.EngineConfig{Name: "open library", Engine: "openlibrary"})
}

// TestOpenLibraryRegistration proves init() registered the key.
func TestOpenLibraryRegistration(t *testing.T) {
	eng, err := engine.New(config.EngineConfig{Name: "open library", Engine: "openlibrary"})
	if err != nil {
		t.Fatalf("openlibrary: engine.New: %v", err)
	}
	if got := eng.Info().Shortcut; got != "ol" {
		t.Fatalf("openlibrary: registered shortcut = %q", got)
	}
}

// TestOpenLibraryInfo pins the contract entry: key, shortcut, categories,
// paging.
func TestOpenLibraryInfo(t *testing.T) {
	info := testOpenLibrary().Info()
	if info.Key != "openlibrary" || info.Shortcut != "ol" {
		t.Fatalf("openlibrary: key/shortcut = %q/%q", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 2 || info.Categories[0] != models.CategoryFiles || info.Categories[1] != models.CategoryGeneral {
		t.Fatalf("openlibrary: categories = %v, want [files general]", info.Categories)
	}
	if !info.Paging || info.MaxPage != openlibraryDefaultMaxPage {
		t.Fatalf("openlibrary: paging = %v/%d", info.Paging, info.MaxPage)
	}
}

// TestOpenLibraryRequest checks q/limit and the page parameter, including the
// page cap.
func TestOpenLibraryRequest(t *testing.T) {
	eng := testOpenLibrary()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "pride and prejudice", PageNo: 1})
	if err != nil {
		t.Fatalf("openlibrary: Request: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://openlibrary.org/search.json?") {
		t.Fatalf("openlibrary: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("openlibrary: parse request URL: %v", err)
	}
	query := u.Query()
	if got := query.Get("q"); got != "pride and prejudice" {
		t.Errorf("openlibrary: q = %q", got)
	}
	if got := query.Get("limit"); got != "20" {
		t.Errorf("openlibrary: limit = %q, want 20", got)
	}
	if query.Has("page") {
		t.Errorf("openlibrary: page 1 must not send page=, got %q", query.Get("page"))
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "pride", PageNo: 4})
	if err != nil {
		t.Fatalf("openlibrary: Request page 4: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("openlibrary: parse page 4 URL: %v", err)
	}
	if got := u.Query().Get("page"); got != "4" {
		t.Errorf("openlibrary: page = %q, want 4", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "x", PageNo: openlibraryDefaultMaxPage + 1})
	if err != nil {
		t.Fatalf("openlibrary: Request beyond max page: %v", err)
	}
	if req != nil {
		t.Fatalf("openlibrary: page %d returned a request, want nil", openlibraryDefaultMaxPage+1)
	}
}

// TestOpenLibraryResponse parses testdata/openlibrary.json, a live capture of
// https://openlibrary.org/search.json?q=pride+and+prejudice&limit=20 taken on
// 2026-12-27 with no special headers (200, 20933 bytes, 2390 works found, 20
// documents). The body is stored verbatim.
func TestOpenLibraryResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/openlibrary.json")
	if err != nil {
		t.Fatalf("openlibrary: read fixture: %v", err)
	}

	eng := testOpenLibrary()
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://openlibrary.org/search.json?q=pride+and+prejudice&limit=20",
	}, &models.SearchQuery{Query: "pride and prejudice", PageNo: 1})
	if err != nil {
		t.Fatalf("openlibrary: Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("openlibrary: got %d results, want >= 3", len(res.Results))
	}

	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("openlibrary: result %d has an empty title", i)
		}
		if !strings.HasPrefix(r.URL, "https://openlibrary.org/works/") {
			t.Errorf("openlibrary: result %d URL %q is not a work page", i, r.URL)
		}
		if r.Content == "" {
			t.Errorf("openlibrary: result %d has an empty snippet", i)
		}
		if n := utf8.RuneCountInString(r.Content); n > openlibrarySnippetChars {
			t.Errorf("openlibrary: result %d snippet is %d runes, cap is %d", i, n, openlibrarySnippetChars)
		}
		if r.Engine != "open library" {
			t.Errorf("openlibrary: result %d engine = %q", i, r.Engine)
		}
	}

	// The fixture's first document is the canonical work: Austen, 1813, and a
	// cover id the cover service can address.
	first := res.Results[0]
	if got := first.Title; got != "Pride and Prejudice" {
		t.Errorf("openlibrary: first title = %q", got)
	}
	if !strings.Contains(first.Content, "Jane Austen") || !strings.Contains(first.Content, "1813") {
		t.Errorf("openlibrary: first snippet = %q", first.Content)
	}
	if first.PublishedDate == nil || first.PublishedDate.Year() != 1813 {
		t.Errorf("openlibrary: first published date = %v, want 1813", first.PublishedDate)
	}
	if first.Metadata["editions"] == "" || first.Metadata["author"] != "Jane Austen" {
		t.Errorf("openlibrary: first metadata = %v", first.Metadata)
	}
	if !strings.HasPrefix(first.ThumbnailSrc, openlibraryCoverURL) || !strings.HasSuffix(first.ThumbnailSrc, "-M.jpg") {
		t.Errorf("openlibrary: first thumbnail = %q", first.ThumbnailSrc)
	}
	if !strings.HasSuffix(first.ImgSrc, "-L.jpg") {
		t.Errorf("openlibrary: first image = %q", first.ImgSrc)
	}
}

// TestOpenLibraryKinds covers the document shapes that are not a work: an
// author hit (name instead of title, /authors key) and a document with no key at
// all, which cannot be linked and must be skipped.
func TestOpenLibraryKinds(t *testing.T) {
	body := []byte(`{"numFound":3,"start":0,"docs":[
	  {"key":"/authors/OL21594A","name":"Jane Austen","work_count":314},
	  {"key":"/works/OL66554W","title":"Pride and Prejudice","author_name":["Jane Austen"],
	   "first_publish_year":1813,"ebook_access":"borrowable","has_fulltext":true},
	  {"title":"No key at all"}
	]}`)

	eng := testOpenLibrary()
	res, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body},
		&models.SearchQuery{Query: "austen"})
	if err != nil {
		t.Fatalf("openlibrary: Response: %v", err)
	}
	if len(res.Results) != 2 {
		t.Fatalf("openlibrary: got %d results, want 2", len(res.Results))
	}
	if got := res.Results[0].Title; got != "Jane Austen" {
		t.Errorf("openlibrary: author hit title = %q", got)
	}
	if got := res.Results[0].URL; got != "https://openlibrary.org/authors/OL21594A" {
		t.Errorf("openlibrary: author hit URL = %q", got)
	}
	// A borrowable scan is not readable in place, so the snippet stays short.
	if got := res.Results[1].Content; strings.Contains(got, "free to read") {
		t.Errorf("openlibrary: borrowable work claims to be free: %q", got)
	}
	if res.Results[1].ThumbnailSrc != "" {
		t.Errorf("openlibrary: coverless work has a thumbnail: %q", res.Results[1].ThumbnailSrc)
	}
}

// TestOpenLibraryEmptyAndBroken covers the two non-answers: a query with no
// hits, and a body that is not JSON.
func TestOpenLibraryEmptyAndBroken(t *testing.T) {
	eng := testOpenLibrary()

	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"numFound":0,"start":0,"docs":[]}`),
	}, &models.SearchQuery{Query: "zzzz"})
	if err != nil {
		t.Fatalf("openlibrary: Response on empty answer: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("openlibrary: empty answer produced %d results", len(res.Results))
	}

	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<html>not json</html>`),
	}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("openlibrary: a non-JSON body was not reported as an error")
	}
}

// TestOpenLibrarySnippet pins the author join and the snippet budget.
func TestOpenLibrarySnippet(t *testing.T) {
	doc := openlibraryDoc{
		Author:           []string{"A", "B", "C", "D"},
		FirstPublishYear: 1813,
		EditionCount:     4051,
		EbookAccess:      "public",
	}
	got := openlibraryContent(doc)
	if !strings.HasPrefix(got, "A, B, C et al.") {
		t.Errorf("openlibrary: author join = %q", got)
	}
	if !strings.Contains(got, "free to read") {
		t.Errorf("openlibrary: public scan not marked readable: %q", got)
	}

	long := openlibraryDoc{Author: []string{strings.Repeat("a", openlibrarySnippetChars*2)}}
	if n := utf8.RuneCountInString(openlibraryContent(long)); n > openlibrarySnippetChars {
		t.Errorf("openlibrary: snippet is %d runes, cap is %d", n, openlibrarySnippetChars)
	}
}

// TestOpenLibraryLive queries the real API. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and deterministic.
func TestOpenLibraryLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live Open Library API")
	}
	eng := testOpenLibrary()
	q := &models.SearchQuery{Query: "pride and prejudice", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("openlibrary: Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("openlibrary: live GET %s: %v", req.URL, err)
	}
	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("openlibrary: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("openlibrary: live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("openlibrary: live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("openlibrary live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
