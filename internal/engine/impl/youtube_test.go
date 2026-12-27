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

// newYoutubeEngine builds the engine through the registry.
func newYoutubeEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "youtube", Engine: "youtube"})
	if err != nil {
		t.Fatalf("engine.New(youtube): %v", err)
	}
	return eng
}

// TestYoutubeResponse runs the captured results page through Response and
// asserts the invariants every engine owes the orchestrator.
func TestYoutubeResponse(t *testing.T) {
	eng := newYoutubeEngine(t)
	body, err := os.ReadFile(filepath.Join("testdata", "youtube.html"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://www.youtube.com/results?search_query=json&hl=en",
		Body:       body,
	}, &models.SearchQuery{Query: "json", PageNo: 1})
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
		if !strings.HasPrefix(res.URL, "https://www.youtube.com/watch?v=") {
			t.Errorf("result %d: url = %q, want an absolute watch link", i, res.URL)
		}
		if strings.Contains(res.Title, "<") {
			t.Errorf("result %d: title %q still carries markup", i, res.Title)
		}
		if n := utf8.RuneCountInString(res.Content); n > 300 {
			t.Errorf("result %d: content is %d runes, want <= 300", i, n)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	// The capture is "json" from youtube.com (English): the first hit is the
	// Hindi tutorial, with the channel, the view count, the relative age and
	// the length taken from the byline nodes.
	first := out.Results[0]
	if first.URL != "https://www.youtube.com/watch?v=whNFPBEI-wM" {
		t.Errorf("first url = %q, want the watch link of the capture", first.URL)
	}
	if first.Title != "JSON Tutorial in Hindi 🔥🔥" {
		t.Errorf("first title = %q, want the runs joined", first.Title)
	}
	if !strings.HasPrefix(first.ThumbnailSrc, "https://i.ytimg.com/vi/whNFPBEI-wM/") {
		t.Errorf("first thumbnail = %q, want the largest still of the capture", first.ThumbnailSrc)
	}
	for key, want := range map[string]string{
		"channel":   "CodeWithHarry",
		"length":    "17:48",
		"views":     "670,380 views",
		"published": "5y ago",
	} {
		if got := first.Metadata[key]; got != want {
			t.Errorf("first metadata %s = %q, want %q", key, got, want)
		}
	}
	if !strings.HasPrefix(first.Content, "CodeWithHarry · 670,380 views · 5y ago · ") {
		t.Errorf("first content = %q, want the prefixed row", first.Content)
	}
	if !strings.Contains(first.Content, "Learn json in one video") {
		t.Errorf("first content = %q, want the snippet runs joined", first.Content)
	}
	// Search results carry no absolute date, and the engine must not invent
	// one from "5y ago".
	if first.PublishedDate != nil {
		t.Errorf("published date = %v, want none for a relative age", first.PublishedDate)
	}
}

// TestYoutubeResponseRejects covers the walls and the layouts the capture does
// not contain: a consent page without ytInitialData, a marker that does not
// start an object, a payload that is not JSON, and a page whose only renderers
// are channels and playlists.
func TestYoutubeResponseRejects(t *testing.T) {
	eng := newYoutubeEngine(t)

	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<!DOCTYPE html><html><head><title>Before you continue to YouTube</title></head><body>consent</body></html>`),
	}, &models.SearchQuery{Query: "x"})
	if err == nil || !strings.Contains(err.Error(), "ytInitialData") {
		t.Errorf("error = %v, want the missing ytInitialData report", err)
	}

	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<script>var ytInitialData = "not an object";</script>`),
	}, &models.SearchQuery{Query: "x"}); err == nil || !strings.Contains(err.Error(), "not a JSON object") {
		t.Errorf("error = %v, want the shape report", err)
	}

	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<script>var ytInitialData = {"contents": [ broken ]};</script>`),
	}, &models.SearchQuery{Query: "x"}); err == nil || !strings.Contains(err.Error(), "parse ytInitialData") {
		t.Errorf("error = %v, want a parse error", err)
	}

	// A page that only holds channels and playlists yields no video, which is
	// reported instead of "0 results".
	onlyChannels := `<script>var ytInitialData = {"contents": [
	  {"channelRenderer": {"channelId": "UC123"}},
	  {"playlistRenderer": {"playlistId": "PL1"}}
	]};</script>`
	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(onlyChannels),
	}, &models.SearchQuery{Query: "x"}); err == nil || !strings.Contains(err.Error(), "no videoRenderer") {
		t.Errorf("error = %v, want the empty-video report", err)
	}
}

// TestYoutubeSkipsIncomplete is the positive side of the guard: a renderer
// without an id or a title is dropped, and the rest still comes through.
func TestYoutubeSkipsIncomplete(t *testing.T) {
	eng := newYoutubeEngine(t)
	body := `<script>var ytInitialData = {"contents": [
	  {"videoRenderer": {"videoId": "abcdefghijk", "title": {"runs": [{"text": "Kept &amp; sound"}]},
	    "thumbnail": {"thumbnails": [{"url": "//i.ytimg.com/vi/abcdefghijk/hq.jpg"}]}}},
	  {"videoRenderer": {"videoId": "", "title": {"simpleText": "No id"}}},
	  {"videoRenderer": {"videoId": "nolink00000", "title": {"simpleText": ""}}}
	]};</script>`
	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: []byte(body)}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1 (the id- and title-less hits are dropped)", len(out.Results))
	}
	if got := out.Results[0]; got.Title != "Kept & sound" || got.ThumbnailSrc != "https://i.ytimg.com/vi/abcdefghijk/hq.jpg" {
		t.Errorf("result = %+v, want the entity decoded and the protocol relative still upgraded", got)
	}
}

func TestYoutubeRequest(t *testing.T) {
	eng := newYoutubeEngine(t)
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if u.Host != "www.youtube.com" || u.Path != "/results" {
		t.Errorf("request url = %q, want the results page", req.URL)
	}
	if got := u.Query().Get("search_query"); got != "json parser" {
		t.Errorf("search_query = %q, want the raw query", got)
	}
	if got := u.Query().Get("hl"); got != "en" {
		t.Errorf("hl = %q, want en for an unknown language", got)
	}
	if req.Header.Get("User-Agent") == "" {
		t.Error("no User-Agent pinned")
	}

	// A two letter language is passed through; anything else falls back.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", Language: "de", PageNo: 1})
	if err != nil {
		t.Fatalf("Request with language: %v", err)
	}
	if u, _ := url.Parse(req.URL); u.Query().Get("hl") != "de" {
		t.Errorf("hl = %q, want de", u.Query().Get("hl"))
	}

	// Page 2 needs a continuation token and is opted out of.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("page 2 request = %+v, want nil", req)
	}
}

func TestYoutubeLanguage(t *testing.T) {
	cases := map[string]string{
		"de":     "de",
		"EN":     "en",
		"":       "en",
		"auto":   "en",
		"zh-CN":  "en",
		"e1":     "en",
		"fr":     "fr",
		"  ja  ": "ja",
	}
	for in, want := range cases {
		if got := youtubeLanguage(in); got != want {
			t.Errorf("youtubeLanguage(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestYoutubeFixtureStillDecodes guards against a truncated capture: the
// fixture has to hold ytInitialData with a whole page of videos.
func TestYoutubeFixtureStillDecodes(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "youtube.html"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if !strings.Contains(string(body), youtubeDataMarker) {
		t.Fatalf("fixture holds no %q marker", youtubeDataMarker)
	}
	videos, err := youtubeRenderers(body)
	if err != nil {
		t.Fatalf("fixture is not the expected page: %v", err)
	}
	if len(videos) < 10 {
		t.Fatalf("fixture holds %d videos, want the captured page of 18", len(videos))
	}
}

// TestYoutubeInfo pins the contract entry: key, shortcut, category and the
// deliberate absence of paging (a second page needs a continuation token).
func TestYoutubeInfo(t *testing.T) {
	info := newYoutubeEngine(t).Info()
	if info.Key != "youtube" || info.Shortcut != "yt" {
		t.Fatalf("youtube: key/shortcut = %q/%q, want youtube/yt", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryVideos {
		t.Fatalf("youtube: categories = %v, want [videos]", info.Categories)
	}
	if info.Paging || info.MaxPage != 1 {
		t.Fatalf("youtube: paging = %v, max page = %d, want off/1", info.Paging, info.MaxPage)
	}
	if info.Timeout != youtubeTimeout {
		t.Fatalf("youtube: timeout = %v, want %v", info.Timeout, youtubeTimeout)
	}
}
