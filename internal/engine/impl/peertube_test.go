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

// newPeerTubeEngine builds the engine through the registry, with an optional
// base_url override.
func newPeerTubeEngine(t *testing.T, baseURL string) engine.Engine {
	t.Helper()
	cfg := config.EngineConfig{Name: "peertube", Engine: "peertube"}
	if baseURL != "" {
		cfg.Extra = map[string]any{"base_url": baseURL}
	}
	eng, err := engine.New(cfg)
	if err != nil {
		t.Fatalf("engine.New(peertube): %v", err)
	}
	return eng
}

// peerTubeResults runs the captured answer through Response and asserts the
// invariants every engine owes the orchestrator.
func peerTubeResults(t *testing.T, eng engine.Engine, fixture, endpoint string) *engine.Results {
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

func TestPeerTubeInfo(t *testing.T) {
	info := newPeerTubeEngine(t, "").Info()
	if info.Key != "peertube" {
		t.Errorf("key = %q, want peertube", info.Key)
	}
	if info.Shortcut != "pt" {
		t.Errorf("shortcut = %q, want pt", info.Shortcut)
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

func TestPeerTubeRequest(t *testing.T) {
	eng := newPeerTubeEngine(t, "")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: 3})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 3")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, peerTubeDefaultBase+"/api/v1/search/videos?") {
		t.Errorf("url = %q, want the default instance", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"search": "json parser",
		"count":  "20",
		// The API pages with an offset: page 3 starts at hit 40.
		"start": "40",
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

	// base_url moves the engine to another instance, with or without a scheme.
	for _, base := range []string{"https://tube.example.org", "tube.example.org/"} {
		eng := newPeerTubeEngine(t, base)
		req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json"})
		if err != nil {
			t.Fatalf("Request with base_url %q: %v", base, err)
		}
		if !strings.HasPrefix(req.URL, "https://tube.example.org/api/v1/search/videos?") {
			t.Errorf("url = %q, want the configured instance", req.URL)
		}
	}
}

func TestPeerTubeResponse(t *testing.T) {
	eng := newPeerTubeEngine(t, "")
	out := peerTubeResults(t, eng, "peertube.json", peerTubeDefaultBase+"/api/v1/search/videos?search=json&count=20&start=0")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 videos of the fixture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "JSON comments and trailing commas in PHP? Maybe. #PHP" {
		t.Errorf("first title = %q", first.Title)
	}
	// The video is hosted on phpc.tv, not on the instance that was searched:
	// the link stays the one the API reports.
	if first.URL != "https://phpc.tv/videos/watch/c4fa0160-3b2f-4aee-bfa8-fe2306ad4f06" {
		t.Errorf("first url = %q, want the hosting instance page", first.URL)
	}
	for _, want := range []string{"Artisan Build", "0:40", "1 views", "English", "An RFC by Otar Chekurishvili"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want %q", first.Content, want)
		}
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from publishedAt")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-11-28" {
		t.Errorf("first published date = %q, want 2026-11-28", got)
	}
	// thumbnails[].fileUrl is absolute and resolved by the API, so no host
	// join is needed for a video hosted elsewhere.
	if !strings.Contains(first.ThumbnailSrc, "makertube.net/lazy-static/thumbnails/66c89ccd") {
		t.Errorf("first thumbnail = %q, want the 480 px still", first.ThumbnailSrc)
	}
	for key, want := range map[string]string{
		"channel": "Artisan Build",
		"length":  "0:40",
		"views":   "1",
	} {
		if got := first.Metadata[key]; got != want {
			t.Errorf("first metadata %s = %q, want %q", key, got, want)
		}
	}

	// A remote hit that carries non-ASCII text survives untouched.
	second := out.Results[1]
	if !strings.Contains(second.Title, "Jak v JSONu poslat číslo") {
		t.Errorf("second title = %q, want the Czech title", second.Title)
	}
	if second.URL != "https://vhsky.cz/videos/watch/65b76e60-7b14-40d2-9b74-9463af985984" {
		t.Errorf("second url = %q", second.URL)
	}
}

// TestPeerTubeResponseFallbacks covers the shapes the capture does not contain:
// no thumbnails, a relative link (dropped), a nameless video, a live flag and a
// body that is not JSON.
func TestPeerTubeResponseFallbacks(t *testing.T) {
	eng := newPeerTubeEngine(t, "")
	body := []byte(`{"total": 3, "data": [
	  {"name": "No thumbnail", "url": "https://tube.example.org/w/abc", "duration": 0,
	   "description": "  spaced   out  "},
	  {"name": "Relative link", "url": "/w/def"},
	  {"name": "", "url": "https://tube.example.org/w/ghi"},
	  {"name": "Live now", "url": "https://tube.example.org/w/jkl", "isLive": true,
	   "publishedAt": "", "views": 0, "duration": 3725}
	]}`)
	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("results = %d, want 2 (relative and nameless dropped)", len(out.Results))
	}
	if out.Results[0].ThumbnailSrc != "" {
		t.Errorf("thumbnail = %q, want empty without thumbnails", out.Results[0].ThumbnailSrc)
	}
	if out.Results[0].Content != "spaced out" {
		t.Errorf("content = %q, want just the collapsed description", out.Results[0].Content)
	}
	if out.Results[0].PublishedDate != nil {
		t.Errorf("published date = %v, want nil for an empty publishedAt", out.Results[0].PublishedDate)
	}
	live := out.Results[1]
	if live.Metadata["live"] != "true" {
		t.Errorf("live metadata = %q, want true", live.Metadata["live"])
	}
	if live.Metadata["length"] != "1:02:05" {
		t.Errorf("length = %q, want 1:02:05", live.Metadata["length"])
	}

	if _, err := eng.Response(context.Background(), &netx.Response{Body: []byte(`<html>`)}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("Response accepted a non JSON body, want an error")
	}
}

func TestPeerTubeThumbnail(t *testing.T) {
	var video peerTubeVideo
	video.Thumbnails = []peerTubeStill{
		{Height: 1400, FileURL: "https://tube.example.org/1400.jpg"},
		{Height: 157, FileURL: "https://tube.example.org/157.jpg"},
		{Height: 480, FileURL: "https://tube.example.org/480.jpg"},
	}
	if got := peerTubeThumbnail(video); got != "https://tube.example.org/480.jpg" {
		t.Errorf("thumbnail = %q, want the 480 px still", got)
	}

	// Without a 480 variant the closest one wins, and an empty list stays
	// empty instead of inventing a host.
	video.Thumbnails = video.Thumbnails[:1]
	if got := peerTubeThumbnail(video); got != "https://tube.example.org/1400.jpg" {
		t.Errorf("thumbnail = %q, want the only candidate", got)
	}
	video.Thumbnails = nil
	if got := peerTubeThumbnail(video); got != "" {
		t.Errorf("thumbnail = %q, want empty", got)
	}
}

func TestPeerTubeLength(t *testing.T) {
	cases := map[int]string{
		40:   "0:40",
		3397: "56:37",
		3600: "1:00:00",
		0:    "",
	}
	for seconds, want := range cases {
		if got := peerTubeLength(seconds); got != want {
			t.Errorf("peerTubeLength(%d) = %q, want %q", seconds, got, want)
		}
	}
}
