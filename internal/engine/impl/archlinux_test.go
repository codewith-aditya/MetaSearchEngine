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

// archlinuxFixture loads the saved live answer from testdata/.
func archlinuxFixture(t *testing.T, name string) []byte {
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

// testArchLinuxEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func testArchLinuxEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "archlinux",
		Engine:     "archlinux",
		Shortcut:   "arch",
		Categories: []string{"it", "repos"},
	})
	if err != nil {
		t.Fatalf("engine.New(archlinux): %v", err)
	}
	return eng
}

func TestArchLinuxInfo(t *testing.T) {
	info := testArchLinuxEngine(t).Info()
	if info.Key != "archlinux" {
		t.Errorf("key = %q, want %q", info.Key, "archlinux")
	}
	if info.Shortcut != "arch" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "arch")
	}
	// The API has no page parameter: it answers up to its limit at once.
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

func TestArchLinuxRequest(t *testing.T) {
	eng := testArchLinuxEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "yaml"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, archlinuxSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, archlinuxSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("q"); got != "yaml" {
		t.Errorf("q = %q, want %q", got, "yaml")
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

func TestArchLinuxResponse(t *testing.T) {
	eng := testArchLinuxEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        archlinuxSearchURL + "?q=yaml",
		Body:       archlinuxFixture(t, "archlinux.json"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "yaml"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The fixture is the real answer to q=yaml: 50 packages.
	if len(out.Results) != 50 {
		t.Errorf("results = %d, want the 50 packages of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://archlinux.org/packages/") {
			t.Errorf("result %d: url = %q, want an absolute package page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > archlinuxSnippetRunes {
			t.Errorf("result %d: content = %d runes, want <= %d", i, got, archlinuxSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	// Names that carry the query lead; the API's own order starts with the same
	// package here, which is what makes this a fair expectation.
	first := out.Results[0]
	if first.Title != "dhall-yaml" {
		t.Errorf("first title = %q, want dhall-yaml", first.Title)
	}
	if first.URL != "https://archlinux.org/packages/extra/x86_64/dhall-yaml/" {
		t.Errorf("first url = %q", first.URL)
	}
	for _, want := range []string{"Convert between Dhall and YAML", "1.2.12-313", "extra/x86_64", "felixonmars", "GPL3"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want it to contain %q", first.Content, want)
		}
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from last_update")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-12-26" {
		t.Errorf("first published date = %q, want 2026-12-26", got)
	}

	// perl is in the fixture because it has an optional yaml dependency; it
	// must not lead a query about yaml just because it lives in core.
	position := map[string]int{}
	for i, res := range out.Results {
		position[res.Title] = i
	}
	perl, ok := position["perl"]
	if !ok {
		t.Fatal("perl missing from the fixture results")
	}
	if perl < position["haskell-yaml"] {
		t.Errorf("perl ranks at %d, ahead of haskell-yaml at %d", perl, position["haskell-yaml"])
	}
}

func TestArchLinuxRank(t *testing.T) {
	cases := []struct {
		name  string
		query string
		want  int
	}{
		{"yaml", "yaml", 0},
		{"YAML", "yaml", 0},
		{"haskell-yaml", "yaml", 1},
		{"archlinux-keyring", "arch linux", 1},
		{"perl-yaml-tiny", "yaml perl", 1},
		{"perl-yaml-tiny", "yaml json", 2},
		{"perl", "yaml", 3},
		{"perl", "", 3},
	}
	for _, tc := range cases {
		if got := archlinuxRank(archPkg{Name: tc.name}, tc.query); got != tc.want {
			t.Errorf("archlinuxRank(%q, %q) = %d, want %d", tc.name, tc.query, got, tc.want)
		}
	}
	if archlinuxRepoPriority("core") >= archlinuxRepoPriority("extra") {
		t.Error("core does not outrank extra")
	}
	if archlinuxRepoPriority("extra") >= archlinuxRepoPriority("multilib") {
		t.Error("extra does not outrank multilib")
	}
	if archlinuxRepoPriority("community") != 6 {
		t.Errorf("unknown repo priority = %d, want 6", archlinuxRepoPriority("community"))
	}
}

// TestArchLinuxContentEdgeCases pins the snippet builder on a package without a
// description, version or licence, which the fixture does not contain.
func TestArchLinuxContentEdgeCases(t *testing.T) {
	if got := archlinuxContent(archPkg{Name: "bare"}); got != "Arch Linux package" {
		t.Errorf("empty content = %q, want %q", got, "Arch Linux package")
	}
	if got := archlinuxVersion(archPkg{Version: "1.0"}); got != "1.0" {
		t.Errorf("version without release = %q, want 1.0", got)
	}
	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	clipped := archlinuxClip(strings.Repeat("é", 400), archlinuxSnippetRunes)
	if got := len([]rune(clipped)); got != archlinuxSnippetRunes {
		t.Errorf("clipped content = %d runes, want %d", got, archlinuxSnippetRunes)
	}
}
