package impl

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// spaceflightNewsFixture loads the saved live answer: the real response of the
// API to ?search=climate&limit=20, captured from the v4 endpoint.
func spaceflightNewsFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "spaceflightnews.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

// newSpaceflightNewsTestEngine builds the engine through the registry, so the
// test also covers registration and the settings mapping.
func newSpaceflightNewsTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "spaceflightnews",
		Engine:     "spaceflightnews",
		Shortcut:   "sfn",
		Categories: []string{"news", "science"},
	})
	if err != nil {
		t.Fatalf("engine.New(spaceflightnews): %v", err)
	}
	return eng
}

func TestSpaceflightNewsInfo(t *testing.T) {
	info := newSpaceflightNewsTestEngine(t).Info()
	if info.Key != "spaceflightnews" {
		t.Errorf("key = %q, want spaceflightnews", info.Key)
	}
	if info.Shortcut != "sfn" {
		t.Errorf("shortcut = %q, want sfn", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	want := map[string]bool{"news": true, "science": true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestSpaceflightNewsRequest(t *testing.T) {
	eng := newSpaceflightNewsTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "climate", PageNo: 3})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 3")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, spaceflightSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, spaceflightSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"search": "climate",
		"limit":  "20",
		// The API pages with an offset: page 3 starts at hit 40.
		"offset": "40",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	// Page 1 has no offset.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "climate"})
	if err != nil {
		t.Fatalf("Request page 1: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("offset"); got != "0" {
		t.Errorf("offset = %q on page 1, want 0", got)
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "climate", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	// A blank query would be a "newest articles" feed, not a search.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "   "})
	if err != nil {
		t.Fatalf("Request blank query: %v", err)
	}
	if req != nil {
		t.Errorf("Request blank query = %q, want nil", req.URL)
	}
}

func TestSpaceflightNewsResponse(t *testing.T) {
	eng := newSpaceflightNewsTestEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        spaceflightSearchURL + "?search=climate&limit=20&offset=0",
		Body:       spaceflightNewsFixture(t),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "climate"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 hits of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q is not absolute", i, res.URL)
		}
		if got := utf8.RuneCountInString(res.Content); got > spaceflightSnippetRunes {
			t.Errorf("result %d: content is %d runes, want <= %d", i, got, spaceflightSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	// The fixture is the real answer to "climate"; pinning the top hit catches
	// a renamed JSON field (results[].title, results[].url, …).
	first := out.Results[0]
	if first.Title != "Live coverage: Arianespace to launch Metop-SGB1 following ground system issue" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://spaceflightnow.com/2026/12/20/live-coverage-arianespace-to-launch-metop-sgb1-following-ground-system-issue/" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "polar-orbiting spacecraft") {
		t.Errorf("first content = %q, want the summary", first.Content)
	}
	if !strings.Contains(first.Content, "Spaceflight Now") {
		t.Errorf("first content = %q, want the publisher appended", first.Content)
	}
	if first.Metadata["source"] != "Spaceflight Now" {
		t.Errorf("first metadata source = %q", first.Metadata["source"])
	}
	if !strings.HasPrefix(first.ThumbnailSrc, "http") {
		t.Errorf("first thumbnail = %q, want an absolute image url", first.ThumbnailSrc)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from published_at")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-12-20" {
		t.Errorf("first published date = %q, want 2026-12-20", got)
	}
}
