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

// newRutubeEngine builds the engine through the registry.
func newRutubeEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "rutube", Engine: "rutube"})
	if err != nil {
		t.Fatalf("engine.New(rutube): %v", err)
	}
	return eng
}

// rutubeResults runs the captured answer through Response and asserts the
// invariants every engine owes the orchestrator.
func rutubeResults(t *testing.T, eng engine.Engine, fixture, endpoint string) *engine.Results {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatalf("read fixture %s: %v", fixture, err)
	}
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        endpoint,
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
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q does not start with http", i, res.URL)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}
	return out
}

func TestRutubeInfo(t *testing.T) {
	info := newRutubeEngine(t).Info()
	if info.Key != "rutube" {
		t.Errorf("key = %q, want rutube", info.Key)
	}
	if info.Shortcut != "rt" {
		t.Errorf("shortcut = %q, want rt", info.Shortcut)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("paging = %v, maxPage = %d, want paging with room for page 2", info.Paging, info.MaxPage)
	}
	found := false
	for _, c := range info.Categories {
		if c == models.CategoryVideos {
			found = true
		}
	}
	if !found {
		t.Errorf("categories = %v, want %s", info.Categories, models.CategoryVideos)
	}
}

func TestRutubeRequest(t *testing.T) {
	eng := newRutubeEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json гайд", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, rutubeSearchURL+"?") {
		t.Errorf("url = %q, want the search API", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"query": "json гайд",
		"limit": "20",
		"page":  "2",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestRutubeResponse(t *testing.T) {
	eng := newRutubeEngine(t)
	out := rutubeResults(t, eng, "rutube.json", rutubeSearchURL+"?query=json&limit=20&page=1")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 videos of the fixture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "Что такое JSON и как он работает? Подробное объяснение на примере!" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://rutube.ru/video/d8bf5fa4b988c3d666599ee3eb8c93e7/" {
		t.Errorf("first url = %q, want the video page", first.URL)
	}
	for _, want := range []string{"Академия top", "11:38", "927 views", "JSON (JavaScript Object Notation)"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want %q", first.Content, want)
		}
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from created_ts")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2025-05-27" {
		t.Errorf("first published date = %q, want 2025-05-27", got)
	}
	if !strings.Contains(first.ThumbnailSrc, "pic.rtbcdn.ru/video/2025-05-27/") {
		t.Errorf("first thumbnail = %q, want the poster", first.ThumbnailSrc)
	}
	for key, want := range map[string]string{
		"channel": "Академия top",
		"length":  "11:38",
		"views":   "927",
	} {
		if got := first.Metadata[key]; got != want {
			t.Errorf("first metadata %s = %q, want %q", key, got, want)
		}
	}

	// The third hit is a long talk: the snippet stays bounded.
	if runes := []rune(out.Results[2].Content); len(runes) > 300 {
		t.Errorf("third content = %d runes, want <= 300", len(runes))
	}
}

// TestRutubeResponseFallbacks covers the shapes the capture does not contain: a
// hit without video_url (id fallback), a hit without any id, a live marker, a
// missing thumbnail and a body that is not JSON.
func TestRutubeResponseFallbacks(t *testing.T) {
	eng := newRutubeEngine(t)
	body := []byte(`{"count": 4, "results": [
	  {"id": "abc123", "title": "Only an id", "author": {"name": "Chan"},
	   "duration": 0, "description": "  spaced   out  "},
	  {"title": "Nothing usable"},
	  {"id": "live1", "title": "Live stream", "is_livestream": true,
	   "thumbnail_url": "//pic.rtbcdn.ru/x.jpg", "duration": 3725},
	  {"id": "nourl", "title": "Broken thumbnail",
	   "thumbnail_url": "pic.rtbcdn.ru/y.jpg", "created_ts": "not a date"}
	]}`)
	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 3 {
		t.Fatalf("results = %d, want 3 (the idless hit is dropped)", len(out.Results))
	}
	if out.Results[0].URL != "https://rutube.ru/video/abc123/" {
		t.Errorf("url = %q, want the id fallback", out.Results[0].URL)
	}
	if out.Results[0].Content != "Chan · spaced out" {
		t.Errorf("content = %q, want the author and the collapsed description", out.Results[0].Content)
	}
	live := out.Results[1]
	if live.Metadata["live"] != "true" {
		t.Errorf("live metadata = %q, want true", live.Metadata["live"])
	}
	if live.Metadata["length"] != "1:02:05" {
		t.Errorf("length = %q, want 1:02:05", live.Metadata["length"])
	}
	// A protocol relative or relative thumbnail is dropped, not guessed.
	if live.ThumbnailSrc != "" || out.Results[2].ThumbnailSrc != "" {
		t.Errorf("thumbnails = %q / %q, want empty", live.ThumbnailSrc, out.Results[2].ThumbnailSrc)
	}
	if out.Results[2].PublishedDate != nil {
		t.Errorf("published date = %v, want nil for an unparsable timestamp", out.Results[2].PublishedDate)
	}

	if _, err := eng.Response(context.Background(), &netx.Response{Body: []byte(`{"results": "nope"}`)}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("Response accepted a malformed body, want an error")
	}
}

func TestRutubeLength(t *testing.T) {
	cases := map[int]string{
		698:  "11:38",
		59:   "0:59",
		3725: "1:02:05",
		0:    "",
	}
	for seconds, want := range cases {
		if got := rutubeLength(seconds); got != want {
			t.Errorf("rutubeLength(%d) = %q, want %q", seconds, got, want)
		}
	}
}
