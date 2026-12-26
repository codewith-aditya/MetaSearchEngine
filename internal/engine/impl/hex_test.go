package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
)

func TestHexInfo(t *testing.T) {
	info := newRegistryEngine(t, "hex", "hex").Info()
	if info.Key != "hex" {
		t.Errorf("key = %q, want %q", info.Key, "hex")
	}
	if info.Shortcut != "hex" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "hex")
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	want := map[string]bool{"it": true, "repos": true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestHexRequest(t *testing.T) {
	eng := newRegistryEngine(t, "hex", "hex")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "jason", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, hexSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, hexSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"search": "jason",
		"sort":   "downloads",
		// Hex is 1-based.
		"page":     "2",
		"per_page": "20",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	// Hex answers 400 without a User-Agent, so one is always sent.
	if ua := req.Header.Get("User-Agent"); !strings.Contains(ua, "metasucherengine") {
		t.Errorf("User-Agent = %q, want the identifying agent", ua)
	}

	// A settings override wins over the built-in agent.
	overridden, err := engine.New(config.EngineConfig{
		Name:       "hex",
		Engine:     "hex",
		Shortcut:   "hex",
		Categories: []string{"it", "repos"},
		Extra:      map[string]any{"user_agent": "custom-agent/9"},
	})
	if err != nil {
		t.Fatalf("engine.New(hex) with override: %v", err)
	}
	req, err = overridden.Request(context.Background(), &models.SearchQuery{Query: "jason"})
	if err != nil {
		t.Fatalf("Request with override: %v", err)
	}
	if got := req.Header.Get("User-Agent"); got != "custom-agent/9" {
		t.Errorf("User-Agent = %q, want the configured override", got)
	}

	// Past the last page the engine opts out.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "jason", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestHexResponse(t *testing.T) {
	eng := newRegistryEngine(t, "hex", "hex")
	out := registryResults(t, eng, "hex.json", hexSearchURL+"?page=1&per_page=20&search=jason&sort=downloads")

	if len(out.Results) != 14 {
		t.Errorf("results = %d, want the 14 packages of the fixture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "jason" {
		t.Errorf("first title = %q, want jason", first.Title)
	}
	if first.URL != "https://hex.pm/packages/jason" {
		t.Errorf("first url = %q, want the html_url", first.URL)
	}
	if !strings.Contains(first.Content, "A blazing fast JSON parser and generator in pure Elixir.") {
		t.Errorf("first content = %q, want the description", first.Content)
	}
	// latest_version is 1.5.0-alpha.2 while 1.4.5 is stable: the stable one is
	// what the snippet must show.
	if !strings.Contains(first.Content, "v1.4.5") {
		t.Errorf("first content = %q, want the latest stable version", first.Content)
	}
	if strings.Contains(first.Content, "alpha") {
		t.Errorf("first content = %q, want no pre-release version", first.Content)
	}
	if !strings.Contains(first.Content, "223249923 downloads") {
		t.Errorf("first content = %q, want the download counter", first.Content)
	}
	if first.Metadata["license"] != "Apache-2.0" {
		t.Errorf("first metadata license = %q, want Apache-2.0", first.Metadata["license"])
	}
	if first.Metadata["source"] != "https://github.com/michalmuskala/jason" {
		t.Errorf("first metadata source = %q, want the GitHub link", first.Metadata["source"])
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from updated_at")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-05-05" {
		t.Errorf("first published date = %q, want 2026-05-05", got)
	}

	// A description with embedded blank lines is collapsed, not emitted with
	// the newlines still in it.
	for i, res := range out.Results {
		if strings.Contains(res.Content, "\n") || strings.Contains(res.Content, "\r") {
			t.Errorf("result %d (%s): content still contains line breaks: %q", i, res.Title, res.Content)
		}
	}
}
