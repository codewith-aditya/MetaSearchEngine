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

// aurFixture loads the saved live RPC answer from testdata/.
func aurFixture(t *testing.T, name string) []byte {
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

// testAUREngine builds the engine through the registry, so the test also covers
// registration and the settings mapping.
func testAUREngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "aur",
		Engine:     "aur",
		Shortcut:   "aur",
		Categories: []string{"it", "repos"},
	})
	if err != nil {
		t.Fatalf("engine.New(aur): %v", err)
	}
	return eng
}

func TestAURInfo(t *testing.T) {
	info := testAUREngine(t).Info()
	if info.Key != "aur" {
		t.Errorf("key = %q, want %q", info.Key, "aur")
	}
	if info.Shortcut != "aur" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "aur")
	}
	// The RPC has no page parameter: ?v=5&type=search answers every hit at once.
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

func TestAURRequest(t *testing.T) {
	eng := testAUREngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json parser"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, aurRPCURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, aurRPCURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"v":    "5",
		"type": "search",
		"arg":  "json parser",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	// Single page: page 2..N is never asked for.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("Request page 2 = %q, want nil", req.URL)
	}
}

func TestAURResponse(t *testing.T) {
	eng := testAUREngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        aurRPCURL + "?arg=json+parser&type=search&v=5",
		Body:       aurFixture(t, "aur.json"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "json parser"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The fixture is the real answer to "json parser": 26 packages.
	if len(out.Results) != 26 {
		t.Errorf("results = %d, want the 26 hits of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://aur.archlinux.org/packages/") {
			t.Errorf("result %d: url = %q, want an absolute package page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > aurSnippetRunes {
			t.Errorf("result %d: content = %d runes, want <= %d", i, got, aurSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	// The package named after the query leads; the vote count only orders the
	// packages that merely mention it.
	first := out.Results[0]
	if first.Title != "json-parser-git" {
		t.Errorf("first title = %q, want json-parser-git", first.Title)
	}
	if first.URL != "https://aur.archlinux.org/packages/json-parser-git/" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "Very low footprint JSON parser") {
		t.Errorf("first content = %q, want the description", first.Content)
	}
	if !strings.Contains(first.Content, "6 votes") {
		t.Errorf("first content = %q, want the vote count", first.Content)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from LastModified")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2018-09-25" {
		t.Errorf("first published date = %q, want 2018-09-25", got)
	}

	// An exact name match outranks a package that merely mentions the term.
	outExact, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "jsmn"})
	if err != nil {
		t.Fatalf("Response exact: %v", err)
	}
	if len(outExact.Results) == 0 || outExact.Results[0].Title != "jsmn" {
		t.Errorf("first title for %q = %q, want the exact name jsmn", "jsmn", outExact.Results[0].Title)
	}

	// A name match outranks description matches even when the description
	// match has sixteen votes and the name match has none.
	outName, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "yaml"})
	if err != nil {
		t.Fatalf("Response name: %v", err)
	}
	if outName.Results[0].Title != "libfyaml-git" {
		t.Errorf("first title for %q = %q, want the package named after it", "yaml", outName.Results[0].Title)
	}
	if pos := aurPosition(outName.Results, "libjson"); pos < 1 {
		t.Errorf("libjson ranks at %d, want it behind the name match", pos)
	}
}

// TestAURContentEdgeCases pins the snippet builder on the rows the fixture has
// no example of: a package without a description and a flagged package.
func TestAURContentEdgeCases(t *testing.T) {
	if got := aurContent(aurItem{Name: "bare"}); got != "AUR package" {
		t.Errorf("content without fields = %q, want %q", got, "AUR package")
	}
	flagged := int64(1735689600)
	got := aurContent(aurItem{Name: "x", Description: "d", Version: "1-1", NumVotes: 3, OutOfDate: &flagged})
	if !strings.Contains(got, "flagged out of date") {
		t.Errorf("content = %q, want the out-of-date marker", got)
	}
	if aurDate(0) != nil {
		t.Error("aurDate(0) != nil, want nil")
	}
	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	long := strings.Repeat("é", 400)
	clipped := aurClip(long, aurSnippetRunes)
	if got := len([]rune(clipped)); got != aurSnippetRunes {
		t.Errorf("clipped content = %d runes, want %d", got, aurSnippetRunes)
	}
	if !strings.HasSuffix(clipped, "…") {
		t.Error("clipped content does not end with an ellipsis")
	}
}

// aurPosition reports where a package sits in the result list, or -1.
func aurPosition(results []models.Result, title string) int {
	for i, res := range results {
		if res.Title == title {
			return i
		}
	}
	return -1
}

func TestAURRank(t *testing.T) {
	cases := []struct {
		name  string
		query string
		want  int
	}{
		{"yaml", "yaml", 0},
		{"YAML", "yaml", 0},
		{"libfyaml-git", "yaml", 1},
		{"vue-typescript", "vue typescript", 1},
		{"json-parser-git", "json parser", 1},
		{"cjson-git", "json parser", 2},
		{"teamocil", "yaml", 3},
		{"teamocil", "", 3},
	}
	for _, tc := range cases {
		if got := aurRank(aurItem{Name: tc.name}, tc.query); got != tc.want {
			t.Errorf("aurRank(%q, %q) = %d, want %d", tc.name, tc.query, got, tc.want)
		}
	}
}
