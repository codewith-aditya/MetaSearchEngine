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

// audiusFixture loads the saved live answer to query=daft punk&limit=20
// (captured 2026-12-27).
func audiusFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "audius.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

// audiusNewEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func audiusNewEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "audius",
		Engine:     "audius",
		Shortcut:   "aud",
		Categories: []string{models.CategoryMusic},
	})
	if err != nil {
		t.Fatalf("engine.New(audius): %v", err)
	}
	return eng
}

func TestAudiusInfo(t *testing.T) {
	info := audiusNewEngine(t).Info()
	if info.Key != "audius" {
		t.Errorf("key = %q, want audius", info.Key)
	}
	if info.Shortcut != "aud" {
		t.Errorf("shortcut = %q, want aud", info.Shortcut)
	}
	want := map[string]bool{models.CategoryMusic: true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}
	if info.Weight != 1.0 {
		t.Errorf("weight = %v, want 1.0", info.Weight)
	}
}

func TestAudiusRequest(t *testing.T) {
	eng := audiusNewEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "daft punk"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, audiusSearchURL+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, audiusSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{"query": "daft punk", "limit": "20"} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if got := u.Query().Get("offset"); got != "" {
		t.Errorf("offset on page 1 = %q, want none", got)
	}
	if got := req.Header.Get("Accept"); got != "application/json" {
		t.Errorf("Accept = %q, want application/json", got)
	}

	// Page 2 starts at hit 20: the search pages with an offset.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "daft punk", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("offset"); got != "20" {
		t.Errorf("offset on page 2 = %q, want 20", got)
	}

	// Past the last page the engine opts out.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "daft punk", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	// A blank query cannot be searched and must not cost a 130 kB download.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "  "})
	if err != nil {
		t.Fatalf("Request on blank query: %v", err)
	}
	if req != nil {
		t.Errorf("Request on blank query = %q, want nil", req.URL)
	}
}

func TestAudiusResponse(t *testing.T) {
	eng := audiusNewEngine(t)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        audiusSearchURL + "?query=daft+punk&limit=20",
		Body:       audiusFixture(t),
	}, &models.SearchQuery{Query: "daft punk"})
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
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q is not absolute", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if res.Engine != "audius" {
			t.Errorf("result %d: engine = %q, want audius", i, res.Engine)
		}
		if runes := len([]rune(res.Content)); runes > audiusSnippetRunes {
			t.Errorf("result %d: snippet is %d runes, want <= %d", i, runes, audiusSnippetRunes)
		}
	}

	// The fixture is the real answer to "daft punk"; the first hit pins the
	// permalink join and the generated snippet.
	first := out.Results[0]
	if first.Title != "Daft Punk - One More Time (Sury Have Dubz Remix)" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://audius.co/suryhavedubz/daft-punk-one-more-time-sury-have-dubz-remix" {
		t.Errorf("first url = %q, want the audius.co track page", first.URL)
	}
	if got, want := first.Content, "Sury Have Dubz · Dubstep · 5:32 · 7833 plays"; got != want {
		t.Errorf("first content = %q, want %q", got, want)
	}
	if !strings.HasPrefix(first.ThumbnailSrc, "https://") {
		t.Errorf("first thumbnail = %q, want an absolute URL", first.ThumbnailSrc)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from release_date")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2025-06-06" {
		t.Errorf("first published date = %q, want 2025-06-06", got)
	}
	if first.Metadata["genre"] != "Dubstep" || first.Metadata["plays"] != "7833" {
		t.Errorf("first metadata = %v, want the genre and the play count", first.Metadata)
	}
}

func TestAudiusResponseEdgeCases(t *testing.T) {
	eng := audiusNewEngine(t)

	// An empty answer is an empty data array, not an error.
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        audiusSearchURL,
		Body:       []byte(`{"data":[]}`),
	}, &models.SearchQuery{Query: "zqxjvbnmplokij"})
	if err != nil {
		t.Fatalf("Response on empty answer: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("results = %d, want 0", len(out.Results))
	}

	// A deleted upload cannot be played and is dropped; a track without a
	// permalink or a title is dropped too. The keeper falls back to the handle
	// and renders without a duration.
	out, err = eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        audiusSearchURL,
		Body: []byte(`{"data":[
			{"id":"a","title":"Deleted","permalink":"/u/deleted","is_delete":true},
			{"id":"b","title":"","permalink":"/u/untitled"},
			{"id":"c","title":"No permalink"},
			{"id":"d","title":"Keeper","permalink":"/someone/keeper","user":{"handle":"someone"},
			 "is_streamable":false,"artwork":{"150x150":"https://img.example/1.jpg"}}
		]}`),
	}, &models.SearchQuery{Query: "keeper"})
	if err != nil {
		t.Fatalf("Response on synthetic body: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want the unplayable and incomplete rows dropped", len(out.Results))
	}
	kept := out.Results[0]
	if kept.Content != "someone" {
		t.Errorf("content = %q, want the handle alone", kept.Content)
	}
	if kept.URL != "https://audius.co/someone/keeper" {
		t.Errorf("url = %q, want the joined permalink", kept.URL)
	}
	if kept.Metadata["streamable"] != "false" {
		t.Errorf("metadata = %v, want the streamable flag", kept.Metadata)
	}
	if kept.PublishedDate != nil {
		t.Errorf("published = %v, want nil without a release_date", kept.PublishedDate)
	}

	// A title over the budget is cut on a rune boundary and marked.
	long := audiusClip(strings.Repeat("é", 400), audiusSnippetRunes)
	if runes := len([]rune(long)); runes != audiusSnippetRunes {
		t.Errorf("capped snippet is %d runes, want %d", runes, audiusSnippetRunes)
	}
	if !strings.HasSuffix(long, "…") {
		t.Errorf("capped snippet = %q, want a marked cut", long)
	}
}

// TestAudiusLive queries the real API. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and
// deterministic, and it checks two queries: an artist and a style.
func TestAudiusLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live Audius API")
	}
	eng := audiusNewEngine(t)
	for _, query := range []string{"daft punk", "jazz piano"} {
		resp, err := musicLiveFetch(t, eng, query)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: query})
		if err != nil {
			t.Fatalf("%s: Response: %v", query, err)
		}
		if len(out.Results) < 3 {
			t.Fatalf("%s: results = %d, want >= 3", query, len(out.Results))
		}
		for i, res := range out.Results {
			if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
				t.Fatalf("%s: result %d incomplete: %+v", query, i, res)
			}
		}
		t.Logf("%s: %d results, first = %q", query, len(out.Results), out.Results[0].Title)
	}
}
