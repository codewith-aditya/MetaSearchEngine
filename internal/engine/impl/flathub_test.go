package impl

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// flathubFixture loads the saved live answer from testdata/.
func flathubFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	if len(body) == 0 {
		t.Fatalf("fixture %s is empty", name)
	}
	return body
}

// testFlathubEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func testFlathubEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "flathub",
		Engine:     "flathub",
		Shortcut:   "flathub",
		Categories: []string{"it", "repos"},
	})
	if err != nil {
		t.Fatalf("engine.New(flathub): %v", err)
	}
	return eng
}

func TestFlathubInfo(t *testing.T) {
	info := testFlathubEngine(t).Info()
	if info.Key != "flathub" {
		t.Errorf("key = %q, want %q", info.Key, "flathub")
	}
	if info.Shortcut != "flathub" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "flathub")
	}
	// The API accepts page, but page 2 is already outside the relevance window.
	if info.Paging {
		t.Error("paging = true, want false")
	}
	want := map[string]bool{"it": true, "repos": true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestFlathubRequest(t *testing.T) {
	eng := testFlathubEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "yaml"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	// GET on this endpoint answers 405, so the method matters.
	if req.Method != "POST" {
		t.Errorf("method = %q, want POST", req.Method)
	}
	if req.URL != flathubSearchURL {
		t.Errorf("url = %q, want %q", req.URL, flathubSearchURL)
	}
	if got := req.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	var body map[string]string
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatalf("body is not JSON: %v (%q)", err, string(req.Body))
	}
	if body["query"] != "yaml" {
		t.Errorf("body query = %q, want %q", body["query"], "yaml")
	}

	// Single page: page 2..N is never asked for.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "yaml", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("Request page 2 = %q, want nil", req.URL)
	}
}

func TestFlathubResponse(t *testing.T) {
	eng := testFlathubEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        flathubSearchURL,
		Body:       flathubFixture(t, "flathub.json"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "json"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The fixture is the real answer to "json": 17 applications.
	if len(out.Results) != 17 {
		t.Errorf("results = %d, want the 17 hits of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://flathub.org/apps/") {
			t.Errorf("result %d: url = %q, want an absolute app page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > flathubSnippetRunes {
			t.Errorf("result %d: content = %d runes, want <= %d", i, got, flathubSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	// The API answers in its own relevance order; the first hit is preserved.
	first := out.Results[0]
	if first.Title != "Dev Toolbox" {
		t.Errorf("first title = %q, want Dev Toolbox", first.Title)
	}
	if first.URL != "https://flathub.org/apps/me.iepure.devtoolbox" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "Dev tools at your fingertips") {
		t.Errorf("first content = %q, want the summary", first.Content)
	}
	if !strings.Contains(first.Content, "Alessandro Iepure") {
		t.Errorf("first content = %q, want the developer", first.Content)
	}
	if !strings.Contains(first.Content, "2522 installs") {
		t.Errorf("first content = %q, want the install count", first.Content)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from updated_at")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-12-17" {
		t.Errorf("first published date = %q, want 2026-12-17", got)
	}
	if first.Metadata["app_id"] != "me.iepure.devtoolbox" {
		t.Errorf("first metadata app_id = %q", first.Metadata["app_id"])
	}
}

// TestFlathubSnippetEdgeCases pins the snippet builder on the rows the fixture
// has no example of: an app without a summary and one without anything.
func TestFlathubSnippetEdgeCases(t *testing.T) {
	description := flathubContent(flathubApp{
		Name:        "NoSummary",
		Description: "Compares two files. It is a diff tool with a long tail of features.",
	})
	if !strings.HasPrefix(description, "Compares two files.") {
		t.Errorf("content = %q, want the first sentence of the description", description)
	}
	if got := flathubContent(flathubApp{}); got != "Flatpak application" {
		t.Errorf("empty content = %q, want %q", got, "Flatpak application")
	}
	if firstSentence("") != "" {
		t.Error("firstSentence(\"\") != \"\", want empty")
	}
	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	clipped := flathubClip(strings.Repeat("é", 400), flathubSnippetRunes)
	if got := len([]rune(clipped)); got != flathubSnippetRunes {
		t.Errorf("clipped content = %d runes, want %d", got, flathubSnippetRunes)
	}
}
