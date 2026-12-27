package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// newMediawikiEngine builds the config-driven engine for a wiki.
func newMediawikiEngine(t *testing.T, name, baseURL string) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       name,
		Engine:     "mediawiki",
		Shortcut:   "wk",
		Categories: []string{"general"},
		Extra:      map[string]any{"base_url": baseURL},
	})
	if err != nil {
		t.Fatalf("build mediawiki engine: %v", err)
	}
	return eng
}

func TestMediawikiRequiresBaseURL(t *testing.T) {
	if _, err := engine.New(config.EngineConfig{
		Name:   "wiktionary",
		Engine: "mediawiki",
	}); err == nil {
		t.Fatal("an engine without base_url must be rejected at build time")
	}
}

func TestMediawikiRequest(t *testing.T) {
	eng := newMediawikiEngine(t, "wiktionary", "https://en.wiktionary.org")
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "serendipity", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("nil request")
	}
	if !strings.HasPrefix(req.URL, "https://en.wiktionary.org/w/api.php?") {
		t.Fatalf("URL = %q", req.URL)
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse URL: %v", err)
	}
	q := parsed.Query()
	for key, want := range map[string]string{
		"action":        "query",
		"format":        "json",
		"generator":     "search",
		"gsrsearch":     "serendipity",
		"gsrnamespace":  "0",
		"prop":          "extracts|pageimages|info|description",
		"gsroffset":     "10",
		"formatversion": "2",
	} {
		if got := q.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if ua := req.Header.Get("User-Agent"); !strings.HasPrefix(ua, "metasucherengine/") {
		t.Errorf("User-Agent = %q, want the descriptive engine UA", ua)
	}
}

func TestMediawikiResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/mediawiki.json")
	if err != nil {
		t.Skipf("fixture missing: %v", err)
	}
	eng := newMediawikiEngine(t, "wiktionary", "https://en.wiktionary.org")

	res, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "serendipity", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(res.Results))
	}
	for i, r := range res.Results {
		if r.Title == "" || !strings.HasPrefix(r.URL, "http") {
			t.Errorf("result %d is incomplete: %+v", i, r)
		}
		if len([]rune(r.Content)) > 300 {
			t.Errorf("result %d content is %d runes, want at most 300", i, len([]rune(r.Content)))
		}
		if r.Engine != "wiktionary" {
			t.Errorf("result %d engine = %q, want wiktionary", i, r.Engine)
		}
	}
	if res.Results[0].Title != "serendipity" {
		t.Fatalf("first result = %q, want serendipity", res.Results[0].Title)
	}
}

func TestMediawikiResponseError(t *testing.T) {
	eng := newMediawikiEngine(t, "wiktionary", "https://en.wiktionary.org")
	_, err := eng.Response(context.Background(),
		&netx.Response{StatusCode: 200, Body: []byte(`{"error":{"code":"badvalue","info":"Unrecognized namespace"}}`)},
		&models.SearchQuery{Query: "x", PageNo: 1})
	if err == nil || !strings.Contains(err.Error(), "badvalue") {
		t.Fatalf("API errors must surface, got %v", err)
	}
}

func TestMediawikiClip(t *testing.T) {
	long := strings.Repeat("a", 400)
	got := mediawikiClip(long, 300, "…")
	if len([]rune(got)) != 300 {
		t.Fatalf("clip length = %d, want 300", len([]rune(got)))
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatal("clip must end with the ellipsis")
	}
	if short := mediawikiClip("short", 300, "…"); short != "short" {
		t.Fatalf("short text changed: %q", short)
	}
}
