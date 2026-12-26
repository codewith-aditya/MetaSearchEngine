package impl

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// tildesFixture loads the saved live answer to query=golang (2026-12-26).
func tildesFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "tildes.html"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

func TestTildesInfo(t *testing.T) {
	info := newTildesEngine(config.EngineConfig{Name: "tildes", Engine: "tildes"}).Info()
	if info.Key != "tildes" || info.Shortcut != "ti" {
		t.Fatalf("key/shortcut = %q/%q, want tildes/ti", info.Key, info.Shortcut)
	}
	want := map[string]bool{models.CategorySocialMedia: true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
	// The listing is one page; the site pages with an after=<id> cursor that a
	// numeric page number cannot express.
	if info.Paging {
		t.Error("paging = true, want false (page=2 answers the same listing; the site pages with an after= cursor)")
	}
	if info.MaxPage != 1 {
		t.Errorf("max_page = %d, want 1", info.MaxPage)
	}
	// The site's only date filter is a fixed 1h/12h/24h/3d select, so month and
	// year cannot be expressed and the trait stays off.
	if info.TimeRange {
		t.Error("time range = true, want false (no month/year period exists)")
	}

	if _, err := engine.New(config.EngineConfig{Name: "tildes", Engine: "tildes"}); err != nil {
		t.Fatalf("engine.New(tildes): %v", err)
	}
}

func TestTildesRequest(t *testing.T) {
	eng := newTildesEngine(config.EngineConfig{Name: "tildes", Engine: "tildes"})

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, tildesSearchURL+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, tildesSearchURL+"?")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := parsed.Query().Get("q"); got != "golang" {
		t.Errorf("q = %q, want golang", got)
	}
	// No order override: the site's default ranking is used.
	if order := parsed.Query().Get("order"); order != "" {
		t.Errorf("order = %q, want the site default", order)
	}
	if accept := req.Header.Get("Accept"); !strings.Contains(accept, "text/html") {
		t.Errorf("Accept = %q, want text/html", accept)
	}

	// A second page and an empty query opt out instead of asking for a page the
	// site cannot serve.
	for _, query := range []*models.SearchQuery{
		{Query: "golang", PageNo: 2},
		{Query: "   "},
	} {
		req, err = eng.Request(context.Background(), query)
		if err != nil {
			t.Fatalf("Request(%q, page %d): %v", query.Query, query.PageNo, err)
		}
		if req != nil {
			t.Errorf("Request(%q, page %d) = %q, want nil", query.Query, query.PageNo, req.URL)
		}
	}
}

func TestTildesResponse(t *testing.T) {
	eng := newTildesEngine(config.EngineConfig{Name: "tildes", Engine: "tildes"})
	resp := &netx.Response{
		StatusCode: 200,
		URL:        tildesSearchURL + "?q=golang",
		Body:       tildesFixture(t),
	}

	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	if len(out.Results) != 5 {
		t.Errorf("results = %d, want the 5 topics of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q is not absolute", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if runes := len([]rune(res.Content)); runes > tildesSnippetRunes {
			t.Errorf("result %d: snippet is %d runes, want at most %d", i, runes, tildesSnippetRunes)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d (%s): published date not parsed from <time datetime>", i, res.URL)
		}
		if res.Engine != "tildes" {
			t.Errorf("result %d: engine = %q, want tildes", i, res.Engine)
		}
	}

	// A link topic: the headline points off site, so the snippet is rebuilt from
	// the metadata instead of an excerpt.
	first := out.Results[0]
	if first.URL != "https://research.swtch.com/testing" {
		t.Errorf("first url = %q", first.URL)
	}
	if first.Title != "Russ Cox - Golang testing by example (2023)" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.Content != "swtch.com · ~comp · programming · 5 votes · 0 comments" {
		t.Errorf("first content = %q", first.Content)
	}
	if got := first.PublishedDate.UTC().Format(time.RFC3339); got != "2026-03-28T16:04:35Z" {
		t.Errorf("first published = %q, want 2026-03-28T16:04:35Z", got)
	}
	if first.Metadata["group"] != "~comp" || first.Metadata["type"] != "Link" {
		t.Errorf("first metadata = %v", first.Metadata)
	}
	if first.Metadata["author"] != "xk3" {
		t.Errorf("first author = %q, want xk3", first.Metadata["author"])
	}

	// A text topic keeps its relative thread URL absolute and uses the site's
	// own excerpt as the snippet.
	var text *models.Result
	for i := range out.Results {
		if strings.HasPrefix(out.Results[i].Metadata["type"], "Ask") {
			text = &out.Results[i]
			break
		}
	}
	if text == nil {
		t.Fatal("no text topic in the fixture")
	}
	if !strings.HasPrefix(text.URL, tildesBaseURL+"/~comp/") {
		t.Errorf("text topic url = %q, want an absolute thread link", text.URL)
	}
	if !strings.HasPrefix(text.Content, "I want to learn a new language") {
		t.Errorf("text topic content = %q, want the site excerpt", text.Content)
	}
	if text.Metadata["discussion"] == "" || !strings.HasPrefix(text.Metadata["discussion"], tildesBaseURL+"/~comp/") {
		t.Errorf("text topic discussion = %q", text.Metadata["discussion"])
	}
}

// TestTildesResponseNoHits covers the shape of a query without results: Tildes
// drops the <ol class="topic-listing"> entirely and prints "No topics found"
// under the same search-context header, so this must read as zero results and
// not as a broken engine.
func TestTildesResponseNoHits(t *testing.T) {
	eng := newTildesEngine(config.EngineConfig{Name: "tildes", Engine: "tildes"})
	body, err := os.ReadFile(filepath.Join("testdata", "tildes_empty.html"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        tildesSearchURL + "?q=rust+borrow",
		Body:       body,
	}, &models.SearchQuery{Query: "rust borrow"})
	if err != nil {
		t.Fatalf("Response on a no-hit search: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("results = %d, want 0", len(out.Results))
	}
}

func TestTildesResponseNoListing(t *testing.T) {
	eng := newTildesEngine(config.EngineConfig{Name: "tildes", Engine: "tildes"})

	// A page that is not the search listing is an error, not "no results".
	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        tildesSearchURL,
		Body:       []byte(`<html><body><h1>Service unavailable</h1></body></html>`),
	}, &models.SearchQuery{Query: "golang"}); err == nil {
		t.Error("Response on a foreign page: err = nil, want an error")
	}

	// An empty listing (no hits) is not an error.
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        tildesSearchURL,
		Body:       []byte(`<html><body><ol class="topic-listing"></ol></body></html>`),
	}, &models.SearchQuery{Query: "zqxjvbnmplokij"})
	if err != nil {
		t.Fatalf("Response on empty listing: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("results = %d, want 0", len(out.Results))
	}
}
