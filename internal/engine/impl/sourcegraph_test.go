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

// sourcegraphFixture loads the saved live event stream from testdata/.
func sourcegraphFixture(t *testing.T, name string) []byte {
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

// testSourcegraphEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func testSourcegraphEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "sourcegraph",
		Engine:     "sourcegraph",
		Shortcut:   "sg",
		Categories: []string{"it", "repos"},
	})
	if err != nil {
		t.Fatalf("engine.New(sourcegraph): %v", err)
	}
	return eng
}

func TestSourcegraphInfo(t *testing.T) {
	info := testSourcegraphEngine(t).Info()
	if info.Key != "sourcegraph" {
		t.Errorf("key = %q, want %q", info.Key, "sourcegraph")
	}
	if info.Shortcut != "sg" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "sg")
	}
	// display caps the answer; the feed has no page parameter.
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

func TestSourcegraphRequest(t *testing.T) {
	eng := testSourcegraphEngine(t)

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
	if !strings.HasPrefix(req.URL, sourcegraphStreamURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, sourcegraphStreamURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	// Anonymous content search answers matchCount 0, so the query is pinned to
	// repositories.
	if got := u.Query().Get("q"); got != "yaml type:repo" {
		t.Errorf("q = %q, want %q", got, "yaml type:repo")
	}
	for key, want := range map[string]string{
		"v":       "V3",
		"t":       "keyword",
		"display": "20",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if got := req.Header.Get("Accept"); got != "text/event-stream" {
		t.Errorf("Accept = %q, want text/event-stream", got)
	}

	// A caller that already named a result type keeps it.
	if got := sourcegraphQuery("repo:^github\\.com/gorilla/mux$ type:file json"); got != "repo:^github\\.com/gorilla/mux$ type:file json" {
		t.Errorf("sourcegraphQuery kept type = %q", got)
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

func TestSourcegraphResponse(t *testing.T) {
	eng := testSourcegraphEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        sourcegraphStreamURL + "?q=yaml+type:repo",
		Body:       sourcegraphFixture(t, "sourcegraph.txt"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "yaml"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The fixture is the real answer to "yaml type:repo": one matches block
	// with 20 repositories, framed by filters/progress/done events.
	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 repositories of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://sourcegraph.com/r/") {
			t.Errorf("result %d: url = %q, want an absolute repository page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > sourcegraphSnippetRunes {
			t.Errorf("result %d: content = %d runes, want <= %d", i, got, sourcegraphSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	first := out.Results[0]
	if first.Title != "github.com/yaml/yaml" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://sourcegraph.com/r/github.com/yaml/yaml" {
		t.Errorf("first url = %q", first.URL)
	}
	for _, want := range []string{"YAML language and community information", "241 stars", "yaml, resources"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want it to contain %q", first.Content, want)
		}
	}
	if first.Metadata["stars"] != "241" {
		t.Errorf("first metadata stars = %q", first.Metadata["stars"])
	}
	if first.Metadata["external_service"] != "github" {
		t.Errorf("first metadata external_service = %q", first.Metadata["external_service"])
	}
}

// TestSourcegraphMatches pins the stream reader: only matches blocks count, a
// malformed block is skipped without losing the others, and CRLF framing works.
func TestSourcegraphMatches(t *testing.T) {
	stream := strings.Join([]string{
		"event: filters",
		"data: [{\"value\":\"archived:yes\",\"count\":31688}]",
		"",
		"event: matches",
		"data: [{\"type\":\"repo\",\"repository\":\"github.com/a/b\",\"repoStars\":7},{\"type\":\"repo\",\"repository\":\"github.com/c/d\"}]",
		"",
		"event: matches",
		"data: [{\"type\":\"repo\",\"repository\":",
		"",
		"event: matches",
		"data: [{\"type\":\"path\",\"repository\":\"github.com/e/f\",\"path\":\"main.go\"}]",
		"",
		"event: done",
		"data: {}",
	}, "\r\n")

	matches := sourcegraphMatches(stream)
	if len(matches) != 3 {
		t.Fatalf("matches = %d, want 3 (the malformed block is dropped)", len(matches))
	}
	if matches[0].Repository != "github.com/a/b" || matches[0].RepoStars != 7 {
		t.Errorf("first match = %+v", matches[0])
	}

	// A path match is not a repository page and must not be linked as one.
	eng := testSourcegraphEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: []byte(stream)}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "yaml"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Errorf("results = %d, want 2 repositories", len(out.Results))
	}
	for _, res := range out.Results {
		if strings.Contains(res.URL, "github.com/e/f") {
			t.Errorf("path match leaked into the results: %q", res.URL)
		}
	}

	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	clipped := sourcegraphClip(strings.Repeat("é", 400), sourcegraphSnippetRunes)
	if got := len([]rune(clipped)); got != sourcegraphSnippetRunes {
		t.Errorf("clipped content = %d runes, want %d", got, sourcegraphSnippetRunes)
	}
}
