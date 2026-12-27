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

// newPipedEngine builds the engine through the registry, with an optional
// base_url override.
func newPipedEngine(t *testing.T, baseURL string) engine.Engine {
	t.Helper()
	cfg := config.EngineConfig{Name: "piped", Engine: "piped"}
	if baseURL != "" {
		cfg.Extra = map[string]any{"base_url": baseURL}
	}
	eng, err := engine.New(cfg)
	if err != nil {
		t.Fatalf("engine.New(piped): %v", err)
	}
	return eng
}

// pipedResults runs the captured answer through Response and asserts the
// invariants every engine owes the orchestrator.
func pipedResults(t *testing.T, eng engine.Engine, fixture, endpoint string) *engine.Results {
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

func TestPipedInfo(t *testing.T) {
	info := newPipedEngine(t, "").Info()
	if info.Key != "piped" {
		t.Errorf("key = %q, want piped", info.Key)
	}
	if info.Shortcut != "pp" {
		t.Errorf("shortcut = %q, want pp", info.Shortcut)
	}
	// Piped pages with an opaque nextpage token, so the engine is honest and
	// advertises a single page.
	if info.Paging {
		t.Error("paging = true, want false (Piped needs a nextpage token)")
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

func TestPipedRequest(t *testing.T) {
	eng := newPipedEngine(t, "")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json tutorial"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, pipedDefaultBase+"/search?") {
		t.Errorf("url = %q, want the default instance", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":      "json tutorial",
		"filter": "videos",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	// There is no page 2 without a nextpage token.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("Request page 2 = %q, want nil", req.URL)
	}

	// base_url moves the engine to another instance, with or without a scheme.
	for _, base := range []string{"https://piped.example.org", "piped.example.org/"} {
		eng := newPipedEngine(t, base)
		req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json"})
		if err != nil {
			t.Fatalf("Request with base_url %q: %v", base, err)
		}
		if !strings.HasPrefix(req.URL, "https://piped.example.org/search?") {
			t.Errorf("url = %q, want the configured instance", req.URL)
		}
	}
}

func TestPipedResponse(t *testing.T) {
	eng := newPipedEngine(t, "")
	out := pipedResults(t, eng, "piped.json", pipedDefaultBase+"/search?q=json&filter=videos")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 streams of the fixture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "JSON tutorial for Beginners | JSON Essential Training" {
		t.Errorf("first title = %q", first.Title)
	}
	// item.url is "/watch?v=ID"; the result must be the absolute watch page.
	if first.URL != "https://www.youtube.com/watch?v=sMUwM4ea01U" {
		t.Errorf("first url = %q, want the youtube watch page", first.URL)
	}
	for _, want := range []string{"miss google", "2:11:55", "17273 views", "4 years ago", "Welcome to my Channel"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want %q", first.Content, want)
		}
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from uploaded")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2022-12-26" {
		t.Errorf("first published date = %q, want 2022-12-26", got)
	}
	for key, want := range map[string]string{
		"channel": "miss google",
		"length":  "2:11:55",
		"views":   "17273",
	} {
		if got := first.Metadata[key]; got != want {
			t.Errorf("first metadata %s = %q, want %q", key, got, want)
		}
	}
}

// TestPipedResponseRejects covers the shapes the capture does not contain: a
// non stream entry, an item without a usable link, an absolute link that must
// stay untouched, an error answer and a body that is not JSON.
func TestPipedResponseRejects(t *testing.T) {
	eng := newPipedEngine(t, "")

	body := []byte(`{"items": [
	  {"type": "channel", "url": "/channel/UC123", "title": "A channel"},
	  {"type": "stream", "url": "/watch?v=", "title": "No id"},
	  {"type": "stream", "url": "https://yewtu.be/watch?v=abc", "title": "Absolute link"},
	  {"type": "stream", "url": "/watch?v=def456", "title": "Plain", "duration": 0,
	   "shortDescription": "  spaced   out  "}
	]}`)
	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("results = %d, want 2 (channel and idless item dropped)", len(out.Results))
	}
	if out.Results[0].URL != "https://yewtu.be/watch?v=abc" {
		t.Errorf("absolute url = %q, want it untouched", out.Results[0].URL)
	}
	if out.Results[1].URL != "https://www.youtube.com/watch?v=def456" {
		t.Errorf("url = %q, want the youtube watch page", out.Results[1].URL)
	}
	if out.Results[1].Content != "spaced out" {
		t.Errorf("content = %q, want just the collapsed description", out.Results[1].Content)
	}

	// A failing instance answers with an error instead of items.
	_, err = eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"error": "Search is temporarily unavailable"}`),
	}, &models.SearchQuery{Query: "x"})
	if err == nil || !strings.Contains(err.Error(), "temporarily unavailable") {
		t.Errorf("error = %v, want the instance message", err)
	}

	if _, err := eng.Response(context.Background(), &netx.Response{Body: []byte(`<html>`)}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("Response accepted a non JSON body, want an error")
	}
}

func TestPipedLength(t *testing.T) {
	cases := map[int]string{
		7915: "2:11:55",
		344:  "5:44",
		59:   "0:59",
		0:    "",
	}
	for seconds, want := range cases {
		if got := pipedLength(seconds); got != want {
			t.Errorf("pipedLength(%d) = %q, want %q", seconds, got, want)
		}
	}
}

func TestPipedURL(t *testing.T) {
	cases := map[string]string{
		"/watch?v=abc123":              "https://www.youtube.com/watch?v=abc123",
		"https://yewtu.be/watch?v=abc": "https://yewtu.be/watch?v=abc",
		"/channel/UC123":               "",
		"":                             "",
	}
	for raw, want := range cases {
		if got := pipedURL(raw); got != want {
			t.Errorf("pipedURL(%q) = %q, want %q", raw, got, want)
		}
	}
}
