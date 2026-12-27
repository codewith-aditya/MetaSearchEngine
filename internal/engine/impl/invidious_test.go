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

// newInvidiousEngine builds the engine through the registry, with an optional
// base_url override, so the test covers registration and the settings mapping.
func newInvidiousEngine(t *testing.T, baseURL string) engine.Engine {
	t.Helper()
	cfg := config.EngineConfig{Name: "invidious", Engine: "invidious"}
	if baseURL != "" {
		cfg.Extra = map[string]any{"base_url": baseURL}
	}
	eng, err := engine.New(cfg)
	if err != nil {
		t.Fatalf("engine.New(invidious): %v", err)
	}
	return eng
}

// invidiousResults runs the captured answer through Response and asserts the
// invariants every engine owes the orchestrator.
func invidiousResults(t *testing.T, eng engine.Engine, fixture, endpoint string) *engine.Results {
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

func TestInvidiousInfo(t *testing.T) {
	info := newInvidiousEngine(t, "").Info()
	if info.Key != "invidious" {
		t.Errorf("key = %q, want invidious", info.Key)
	}
	if info.Shortcut != "iv" {
		t.Errorf("shortcut = %q, want iv", info.Shortcut)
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

func TestInvidiousRequest(t *testing.T) {
	eng := newInvidiousEngine(t, "")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, invidiousDefaultBase+"/api/v1/search?") {
		t.Errorf("url = %q, want the default instance", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":    "json parser",
		"type": "video",
		"page": "2",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	// base_url moves the engine to another instance, with or without a scheme.
	for _, base := range []string{"https://inv.example.org", "inv.example.org/"} {
		eng := newInvidiousEngine(t, base)
		req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json"})
		if err != nil {
			t.Fatalf("Request with base_url %q: %v", base, err)
		}
		if !strings.HasPrefix(req.URL, "https://inv.example.org/api/v1/search?") {
			t.Errorf("url = %q, want the configured instance", req.URL)
		}
	}
}

func TestInvidiousResponse(t *testing.T) {
	eng := newInvidiousEngine(t, "")
	out := invidiousResults(t, eng, "invidious.json", invidiousDefaultBase+"/api/v1/search?q=json&type=video&page=1")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 videos of the fixture", len(out.Results))
	}

	// Pinning the top hit catches a renamed JSON field (videoId, title,
	// videoThumbnails, ...).
	first := out.Results[0]
	if first.Title != "What is JSON? (Explained in 5 minutes)" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://www.youtube.com/watch?v=cj3h3Fb10QY" {
		t.Errorf("first url = %q, want the youtube watch page", first.URL)
	}
	for _, want := range []string{"Hostinger Academy", "5:44", "268077 views", "4 years ago"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want %q", first.Content, want)
		}
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from published")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2022-12-27" {
		t.Errorf("first published date = %q, want 2022-12-27", got)
	}
	if !strings.Contains(first.ThumbnailSrc, "/vi/cj3h3Fb10QY/hqdefault.jpg") {
		t.Errorf("first thumbnail = %q, want the high still", first.ThumbnailSrc)
	}
	for key, want := range map[string]string{
		"channel": "Hostinger Academy",
		"length":  "5:44",
		"views":   "268077",
	} {
		if got := first.Metadata[key]; got != want {
			t.Errorf("first metadata %s = %q, want %q", key, got, want)
		}
	}
}

// TestInvidiousResponseRejects covers the shapes the capture does not contain:
// a non-video entry, a hit without a videoId, an instance error object and a
// body that is not JSON at all.
func TestInvidiousResponseRejects(t *testing.T) {
	eng := newInvidiousEngine(t, "")

	body := []byte(`[
	  {"type": "channel", "title": "A channel", "author": "x"},
	  {"type": "video", "title": "No id here"},
	  {"type": "video", "title": "Kept", "videoId": "abc123", "author": "Chan",
	   "lengthSeconds": 0, "description": "  spaced   out  "}
	]`)
	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1 (channel and idless hit dropped)", len(out.Results))
	}
	if out.Results[0].URL != "https://www.youtube.com/watch?v=abc123" {
		t.Errorf("url = %q", out.Results[0].URL)
	}
	if out.Results[0].Content != "Chan · spaced out" {
		t.Errorf("content = %q, want the author and the collapsed description", out.Results[0].Content)
	}

	// A failing instance answers with an object.
	_, err = eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"error": "This account is not allowed to use the API"}`),
	}, &models.SearchQuery{Query: "x"})
	if err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Errorf("error = %v, want the instance message", err)
	}

	if _, err := eng.Response(context.Background(), &netx.Response{Body: []byte(`<html>`)}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("Response accepted a non JSON body, want an error")
	}
}

func TestInvidiousLength(t *testing.T) {
	cases := map[int]string{
		344:  "5:44",
		59:   "0:59",
		3760: "1:02:40",
		0:    "",
		-3:   "",
	}
	for seconds, want := range cases {
		if got := invidiousLength(seconds); got != want {
			t.Errorf("invidiousLength(%d) = %q, want %q", seconds, got, want)
		}
	}
}

func TestInvidiousClip(t *testing.T) {
	if got := invidiousClip("short text", 300); got != "short text" {
		t.Errorf("short text = %q, want it unchanged", got)
	}
	got := invidiousClip("alpha beta gamma delta", 12)
	if got != "alpha beta…" {
		t.Errorf("clipped = %q, want %q", got, "alpha beta…")
	}
	// The cap counts runes, not bytes: a Cyrillic description is not cut in
	// half a character.
	got = invidiousClip(strings.Repeat("я", 400), 300)
	if runes := []rune(got); len(runes) != 301 {
		t.Errorf("clipped runes = %d, want 300 plus the ellipsis", len(runes))
	}
}
