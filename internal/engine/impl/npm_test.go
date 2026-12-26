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

// registryFixture loads a saved live response from testdata/. The package
// registry engines (npm, pypi, crates) share the helper.
func registryFixture(t *testing.T, name string) []byte {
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

// newRegistryEngine builds an engine through the registry, so the test also
// covers registration and the settings mapping.
func newRegistryEngine(t *testing.T, key, shortcut string) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       key,
		Engine:     key,
		Shortcut:   shortcut,
		Categories: []string{"it", "repos"},
	})
	if err != nil {
		t.Fatalf("engine.New(%s): %v", key, err)
	}
	return eng
}

// registryResults runs a fixture through Response and asserts the invariants
// every engine owes the orchestrator.
func registryResults(t *testing.T, eng engine.Engine, fixture, endpoint string) *engine.Results {
	t.Helper()
	resp := &netx.Response{
		StatusCode: 200,
		URL:        endpoint,
		Body:       registryFixture(t, fixture),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "json parser", PageNo: 1})
	if err != nil {
		t.Fatalf("%s Response: %v", eng.Info().Key, err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("%s results = %d, want >= 3", eng.Info().Key, len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("%s result %d: empty title", eng.Info().Key, i)
		}
		if res.URL == "" {
			t.Errorf("%s result %d: empty url", eng.Info().Key, i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("%s result %d: url %q does not start with http", eng.Info().Key, i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("%s result %d (%s): empty snippet", eng.Info().Key, i, res.URL)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("%s result %d: engine = %q, want %q", eng.Info().Key, i, res.Engine, eng.Info().Name)
		}
	}
	return out
}

func TestNpmInfo(t *testing.T) {
	info := newRegistryEngine(t, "npm", "npm").Info()
	if info.Key != "npm" {
		t.Errorf("key = %q, want %q", info.Key, "npm")
	}
	if info.Shortcut != "npm" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "npm")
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

func TestNpmRequest(t *testing.T) {
	eng := newRegistryEngine(t, "npm", "npm")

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
	if !strings.HasPrefix(req.URL, npmSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, npmSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"text": "json parser",
		"size": "20",
		// The registry pages with an offset: page 3 starts at hit 40.
		"from": "40",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	// Page 1 has no offset.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json parser"})
	if err != nil {
		t.Fatalf("Request page 1: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("from"); got != "0" {
		t.Errorf("from = %q on page 1, want 0", got)
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestNpmResponse(t *testing.T) {
	eng := newRegistryEngine(t, "npm", "npm")
	out := registryResults(t, eng, "npm.json", npmSearchURL+"?text=json+parser&size=20&from=0")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 hits of the fixture", len(out.Results))
	}

	// The fixture is the real answer to "json parser"; pinning the top hit
	// catches a renamed JSON field (package.name, package.links.npm, ...).
	first := out.Results[0]
	if first.Title != "flatted" {
		t.Errorf("first title = %q, want flatted", first.Title)
	}
	if first.URL != "https://www.npmjs.com/package/flatted" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "circular JSON parser") {
		t.Errorf("first content = %q, want the description", first.Content)
	}
	if !strings.Contains(first.Content, "v3.6.1") {
		t.Errorf("first content = %q, want the version", first.Content)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from package.date")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-12-04" {
		t.Errorf("first published date = %q, want 2026-12-04", got)
	}

	// Scoped names survive untouched in title and URL.
	var scoped *models.Result
	for i := range out.Results {
		if out.Results[i].Title == "@ts-common/json-parser" {
			scoped = &out.Results[i]
			break
		}
	}
	if scoped == nil {
		t.Fatal("scoped package @ts-common/json-parser missing from the results")
	}
	if scoped.URL != "https://www.npmjs.com/package/@ts-common/json-parser" {
		t.Errorf("scoped url = %q", scoped.URL)
	}
}
