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

// lobstersFixture loads the saved live answer to query=golang (2026-12-26,
// order=relevance, fetched with the engine's own User-Agent).
func lobstersFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "lobsters.html"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

func TestLobstersInfo(t *testing.T) {
	info := newLobstersEngine(config.EngineConfig{Name: "lobsters", Engine: "lobsters"}).Info()
	if info.Key != "lobsters" || info.Shortcut != "lob" {
		t.Fatalf("key/shortcut = %q/%q, want lobsters/lob", info.Key, info.Shortcut)
	}
	want := map[string]bool{models.CategoryIT: true, models.CategoryNews: true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}
	// The search page has no date filter at all.
	if info.TimeRange {
		t.Error("time range = true, want false (lobste.rs/search has no date filter)")
	}

	if _, err := engine.New(config.EngineConfig{Name: "lobsters", Engine: "lobsters"}); err != nil {
		t.Fatalf("engine.New(lobsters): %v", err)
	}
}

func TestLobstersRequest(t *testing.T) {
	eng := newLobstersEngine(config.EngineConfig{Name: "lobsters", Engine: "lobsters"})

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
	if !strings.HasPrefix(req.URL, lobstersSearchURL+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, lobstersSearchURL+"?")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":     "golang",
		"what":  "stories",
		"order": "relevance",
	} {
		if got := parsed.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if page := parsed.Query().Get("page"); page != "" {
		t.Errorf("page = %q on the first page, want none", page)
	}
	// Anubis challenges browser agents, so the engine names itself.
	if ua := req.Header.Get("User-Agent"); ua != lobstersUA {
		t.Errorf("User-Agent = %q, want %q", ua, lobstersUA)
	}
	if strings.Contains(req.Header.Get("User-Agent"), "Mozilla/") {
		t.Error("User-Agent is browser shaped, which lobste.rs answers with the Anubis wall")
	}

	// Page two is an argument of the same page, one based.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if parsed, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := parsed.Query().Get("page"); got != "2" {
		t.Errorf("page = %q, want 2", got)
	}

	// Past MaxPage and without a query the engine opts out.
	for _, query := range []*models.SearchQuery{
		{Query: "golang", PageNo: lobstersMaxPage + 1},
		{Query: "  "},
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

func TestLobstersResponse(t *testing.T) {
	eng := newLobstersEngine(config.EngineConfig{Name: "lobsters", Engine: "lobsters"})
	resp := &netx.Response{
		StatusCode: 200,
		URL:        lobstersSearchURL + "?q=golang&what=stories&order=relevance",
		Body:       lobstersFixture(t),
	}

	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 stories of the fixture", len(out.Results))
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
		if runes := len([]rune(res.Content)); runes > lobstersSnippetRunes {
			t.Errorf("result %d: snippet is %d runes, want at most %d", i, runes, lobstersSnippetRunes)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d (%s): published date not parsed from <time>", i, res.URL)
		}
		if res.Engine != "lobsters" {
			t.Errorf("result %d: engine = %q, want lobsters", i, res.Engine)
		}
	}

	// Pinning the top hit catches a renamed class or attribute.
	first := out.Results[0]
	if first.URL != "https://github.com/kokizzu/list-of-tech-migrations" {
		t.Errorf("first url = %q", first.URL)
	}
	if first.Title == "" || !strings.Contains(first.Title, "tech migrations") {
		t.Errorf("first title = %q", first.Title)
	}
	for _, want := range []string{"github.com/kokizzu", "culture, practices", "5 votes", "via LucidLynx"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want it to contain %q", first.Content, want)
		}
	}
	if got := first.PublishedDate.UTC().Format(time.RFC3339); got != "2021-08-25T12:44:47Z" {
		t.Errorf("first published = %q, want 2021-08-25T12:44:47Z", got)
	}
	if first.Metadata["author"] != "LucidLynx" || first.Metadata["votes"] != "5" {
		t.Errorf("first metadata = %v", first.Metadata)
	}
	if first.Metadata["discussion"] != "https://lobste.rs/s/i1dhkd/list_public_tech_migrations_with" {
		t.Errorf("first discussion = %q", first.Metadata["discussion"])
	}

	// A story with comments carries the count, both in the snippet and the
	// metadata.
	var commented *models.Result
	for i := range out.Results {
		if out.Results[i].Metadata["comments"] == "5 comments" {
			commented = &out.Results[i]
			break
		}
	}
	if commented == nil {
		t.Fatal("no story with 5 comments in the fixture")
	}
	if !strings.Contains(commented.Content, "5 comments") {
		t.Errorf("commented content = %q, want the comment count", commented.Content)
	}
}

func TestLobstersResponseWall(t *testing.T) {
	eng := newLobstersEngine(config.EngineConfig{Name: "lobsters", Engine: "lobsters"})

	// The Anubis challenge comes back with a 200 status and no result list: that
	// is a broken engine, not an empty result page, so it must be an error.
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        lobstersSearchURL,
		Body:       []byte(`<!doctype html><html><head><title>Making sure you&#39;re not a bot!</title></head><body><h1 id="title">Making sure you&#39;re not a bot!</h1></body></html>`),
	}, &models.SearchQuery{Query: "golang"})
	if err == nil {
		t.Error("Response on the Anubis wall: err = nil, want an error")
	}

	// An empty search renders the list container without stories: no error.
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        lobstersSearchURL,
		Body:       []byte(`<html><body><div class="box searchresults"></div><ol class="stories list"></ol></body></html>`),
	}, &models.SearchQuery{Query: "zqxjvbnmplokij"})
	if err != nil {
		t.Fatalf("Response on empty listing: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("results = %d, want 0", len(out.Results))
	}
}
