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

// mixcloudFixture loads the saved live answer to
// q=jazz&type=cloudcast&limit=20 (captured 2026-12-27).
func mixcloudFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "mixcloud.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

// mixcloudNewEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func mixcloudNewEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "mixcloud",
		Engine:     "mixcloud",
		Shortcut:   "mc",
		Categories: []string{models.CategoryMusic},
	})
	if err != nil {
		t.Fatalf("engine.New(mixcloud): %v", err)
	}
	return eng
}

func TestMixcloudInfo(t *testing.T) {
	info := mixcloudNewEngine(t).Info()
	if info.Key != "mixcloud" {
		t.Errorf("key = %q, want mixcloud", info.Key)
	}
	if info.Shortcut != "mc" {
		t.Errorf("shortcut = %q, want mc", info.Shortcut)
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

func TestMixcloudRequest(t *testing.T) {
	eng := mixcloudNewEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "jazz"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, mixcloudSearchURL+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, mixcloudSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":     "jazz",
		"type":  "cloudcast",
		"limit": "20",
	} {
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
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "jazz", PageNo: 2})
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
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "jazz", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	// A blank query cannot be searched.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "   "})
	if err != nil {
		t.Fatalf("Request on blank query: %v", err)
	}
	if req != nil {
		t.Errorf("Request on blank query = %q, want nil", req.URL)
	}
}

func TestMixcloudResponse(t *testing.T) {
	eng := mixcloudNewEngine(t)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        mixcloudSearchURL + "?q=jazz&type=cloudcast&limit=20",
		Body:       mixcloudFixture(t),
	}, &models.SearchQuery{Query: "jazz"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 cloudcasts of the fixture", len(out.Results))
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
		if res.Engine != "mixcloud" {
			t.Errorf("result %d: engine = %q, want mixcloud", i, res.Engine)
		}
		if runes := len([]rune(res.Content)); runes > mixcloudSnippetRunes {
			t.Errorf("result %d: snippet is %d runes, want <= %d", i, runes, mixcloudSnippetRunes)
		}
		if !strings.HasPrefix(res.ThumbnailSrc, "https://") {
			t.Errorf("result %d: thumbnail = %q, want an absolute URL", i, res.ThumbnailSrc)
		}
	}

	// The fixture is the real answer to "jazz"; the first hit pins the field
	// names, the hour-and-minute length and the tag budget.
	first := out.Results[0]
	if first.Title != "Top Smooth Jazz (90 Mins of New Smooth Jazz Mix) - July 2022" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://www.mixcloud.com/JazzDiscover/top-new-smooth-jazz-90-mins-of-smooth-jazz-mix-july-2022/" {
		t.Errorf("first url = %q, want the canonical page", first.URL)
	}
	if got, want := first.Content, "by Jazz Discover · 1h 36m · 40074 plays · Smooth jazz, Jazz, Acid jazz"; got != want {
		t.Errorf("first content = %q, want %q", got, want)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from created_time")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2022-07-23" {
		t.Errorf("first published date = %q, want 2022-07-23", got)
	}
	if first.Metadata["uploader"] != "Jazz Discover" || first.Metadata["plays"] != "40074" {
		t.Errorf("first metadata = %v, want the uploader and the play count", first.Metadata)
	}
	// The full tag list is kept in metadata, the snippet shows three.
	if tags := first.Metadata["tags"]; !strings.Contains(tags, ",") {
		t.Errorf("metadata tags = %q, want the full list", tags)
	}
}

func TestMixcloudResponseEdgeCases(t *testing.T) {
	eng := mixcloudNewEngine(t)

	// No hits is an empty data array, not an error.
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        mixcloudSearchURL,
		Body:       []byte(`{"data":[]}`),
	}, &models.SearchQuery{Query: "zqxjvbnmplokij"})
	if err != nil {
		t.Fatalf("Response on empty answer: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("results = %d, want 0", len(out.Results))
	}

	// A hit without a canonical url falls back to key; a hit without a name or
	// a link at all is dropped.
	out, err = eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        mixcloudSearchURL,
		Body: []byte(`{"data":[
			{"key":"/someone/key-only/","name":"Key only","audio_length":45},
			{"name":"No link"},
			{"key":"/someone/named/","url":"https://www.mixcloud.com/someone/named/","name":""}
		]}`),
	}, &models.SearchQuery{Query: "shapes"})
	if err != nil {
		t.Fatalf("Response on synthetic body: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want the nameless and link-less rows dropped", len(out.Results))
	}
	kept := out.Results[0]
	if kept.URL != "https://www.mixcloud.com/someone/key-only/" {
		t.Errorf("url = %q, want the key joined onto the site", kept.URL)
	}
	if kept.Content != "45s" {
		t.Errorf("content = %q, want the sub-minute length alone", kept.Content)
	}
	if kept.ThumbnailSrc != "" {
		t.Errorf("thumbnail = %q, want none", kept.ThumbnailSrc)
	}

	// Lengths read as an uploader would say them.
	for seconds, want := range map[int]string{
		45:   "45s",
		60:   "1m",
		5786: "1h 36m",
		0:    "",
		-12:  "",
	} {
		if got := mixcloudLength(seconds); got != want {
			t.Errorf("mixcloudLength(%d) = %q, want %q", seconds, got, want)
		}
	}

	// A title over the budget is cut on a rune boundary and marked.
	long := mixcloudClip(strings.Repeat("ø", 400), mixcloudSnippetRunes)
	if runes := len([]rune(long)); runes != mixcloudSnippetRunes {
		t.Errorf("capped snippet is %d runes, want %d", runes, mixcloudSnippetRunes)
	}
	if !strings.HasSuffix(long, "…") {
		t.Errorf("capped snippet = %q, want a marked cut", long)
	}
}

// TestMixcloudLive queries the real API. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and
// deterministic, and it checks two queries: a style and a band.
func TestMixcloudLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live Mixcloud API")
	}
	eng := mixcloudNewEngine(t)
	for _, query := range []string{"jazz", "daft punk"} {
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
