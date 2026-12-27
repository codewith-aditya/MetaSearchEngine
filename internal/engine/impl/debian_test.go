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

// debianFixture loads the saved live search page from testdata/.
func debianFixture(t *testing.T, name string) []byte {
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

// testDebianEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func testDebianEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "debian",
		Engine:     "debian",
		Shortcut:   "deb",
		Categories: []string{"it", "repos"},
	})
	if err != nil {
		t.Fatalf("engine.New(debian): %v", err)
	}
	return eng
}

func TestDebianInfo(t *testing.T) {
	info := testDebianEngine(t).Info()
	if info.Key != "debian" {
		t.Errorf("key = %q, want %q", info.Key, "debian")
	}
	if info.Shortcut != "deb" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "deb")
	}
	// The page has no page parameter: every matching package arrives at once.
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

func TestDebianRequest(t *testing.T) {
	eng := testDebianEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, debianSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, debianSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"keywords": "json",
		"searchon": "names",
		"suite":    "all",
		"section":  "all",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	// A Mozilla identity is answered with the JS challenge instead of results,
	// so the honest UA is part of the contract, not a detail.
	if got := req.Header.Get("User-Agent"); got != debianDefaultUserAgent {
		t.Errorf("User-Agent = %q, want %q", got, debianDefaultUserAgent)
	}

	// The settings entry can override the identity.
	custom, err := engine.New(config.EngineConfig{
		Name:       "debian",
		Engine:     "debian",
		Shortcut:   "deb",
		Categories: []string{"it", "repos"},
		Extra:      map[string]any{"user_agent": "example/2.0"},
	})
	if err != nil {
		t.Fatalf("engine.New(debian, user_agent): %v", err)
	}
	req, err = custom.Request(context.Background(), &models.SearchQuery{Query: "json"})
	if err != nil {
		t.Fatalf("Request with user_agent: %v", err)
	}
	if got := req.Header.Get("User-Agent"); got != "example/2.0" {
		t.Errorf("User-Agent = %q, want the configured override", got)
	}

	// Single page: page 2..N is never asked for.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("Request page 2 = %q, want nil", req.URL)
	}
}

func TestDebianResponse(t *testing.T) {
	eng := testDebianEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        debianSearchURL + "?keywords=json&searchon=names",
		Body:       debianFixture(t, "debian.html"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "json"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The fixture is the real answer to keywords=json: 11 packages.
	if len(out.Results) != 11 {
		t.Errorf("results = %d, want the 11 packages of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://packages.debian.org/") {
			t.Errorf("result %d: url = %q, want an absolute package page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > debianSnippetRunes {
			t.Errorf("result %d: content = %d runes, want <= %d", i, got, debianSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	// One result per package, and the link points at the suite Debian calls
	// stable rather than at the oldest suite the block lists first.
	first := out.Results[0]
	if first.Title != "json-glib-tools" {
		t.Errorf("first title = %q, want json-glib-tools", first.Title)
	}
	if first.URL != "https://packages.debian.org/trixie/json-glib-tools" {
		t.Errorf("first url = %q", first.URL)
	}
	for _, want := range []string{"trixie (stable)", "devel", "GLib JSON manipulation library (tools)", "1.10.6+ds-2", "5 suites"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want it to contain %q", first.Content, want)
		}
	}
	if first.Metadata["suite"] != "trixie (stable)" {
		t.Errorf("first metadata suite = %q", first.Metadata["suite"])
	}
	if !strings.Contains(first.Metadata["suites"], "bullseye (oldoldstable)") {
		t.Errorf("first metadata suites = %q, want every suite", first.Metadata["suites"])
	}

	// A package that only one suite carries links that suite and does not
	// claim a suite count.
	var single *models.Result
	for i := range out.Results {
		if out.Results[i].Title == "json-glib-tools-dbgsym" {
			single = &out.Results[i]
			break
		}
	}
	if single == nil {
		t.Fatal("json-glib-tools-dbgsym missing from the fixture results")
	}
	if single.URL != "https://packages.debian.org/sid/json-glib-tools-dbgsym" {
		t.Errorf("single-suite url = %q", single.URL)
	}
	if strings.Contains(single.Content, "suites") {
		t.Errorf("single-suite content = %q, want no suite count", single.Content)
	}
	if !strings.Contains(single.Content, "debug symbols for json-glib-tools") {
		t.Errorf("single-suite content = %q, want the synopsis", single.Content)
	}
}

// TestDebianSplit pins the row parser on the shapes the fixture has: a synopsis
// with a version and architecture list, and a row whose tail is a ports note.
func TestDebianSplit(t *testing.T) {
	description, version, arches := debianSplit("GLib JSON manipulation library (tools) 1.10.6+ds-2: amd64 arm64 armel i386")
	if description != "GLib JSON manipulation library (tools)" {
		t.Errorf("description = %q", description)
	}
	if version != "1.10.6+ds-2" {
		t.Errorf("version = %q", version)
	}
	if arches != "amd64 arm64 armel i386" {
		t.Errorf("arches = %q", arches)
	}

	description, version, _ = debianSplit("debug symbols for json-glib-tools 1.10.8+ds-2+b1 [ debports ]: alpha hppa m68k")
	if version != "1.10.8+ds-2+b1" {
		t.Errorf("ports row version = %q", version)
	}
	if !strings.Contains(description, "[ debports ]") {
		t.Errorf("ports row description = %q, want the note kept", description)
	}

	// A synopsis that ends in a year still splits: the tail looks like a version.
	description, version, _ = debianSplit("Common CA certificates 2023")
	if version != "2023" {
		t.Errorf("version = %q, want the trailing year read as a version", version)
	}
	if description != "Common CA certificates" {
		t.Errorf("description = %q", description)
	}
	if debianVersionLike("café") {
		t.Error("debianVersionLike(café) = true, want false for a token without a digit")
	}

	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	clipped := debianClip(strings.Repeat("é", 400), debianSnippetRunes)
	if got := len([]rune(clipped)); got != debianSnippetRunes {
		t.Errorf("clipped content = %d runes, want %d", got, debianSnippetRunes)
	}
}
