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

// clojarsFixture loads the saved live search page from testdata/.
func clojarsFixture(t *testing.T, name string) []byte {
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

// testClojarsEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func testClojarsEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "clojars",
		Engine:     "clojars",
		Shortcut:   "clj",
		Categories: []string{"it", "repos"},
	})
	if err != nil {
		t.Fatalf("engine.New(clojars): %v", err)
	}
	return eng
}

func TestClojarsInfo(t *testing.T) {
	info := testClojarsEngine(t).Info()
	if info.Key != "clojars" {
		t.Errorf("key = %q, want %q", info.Key, "clojars")
	}
	if info.Shortcut != "clj" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "clj")
	}
	// ?page=2 answers "showing 25 - 48", so paging is real.
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != clojarsMaxPage {
		t.Errorf("MaxPage = %d, want %d", info.MaxPage, clojarsMaxPage)
	}
	want := map[string]bool{"it": true, "repos": true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestClojarsRequest(t *testing.T) {
	eng := testClojarsEngine(t)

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
	if !strings.HasPrefix(req.URL, clojarsSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, clojarsSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("q"); got != "yaml" {
		t.Errorf("q = %q, want %q", got, "yaml")
	}
	if got := u.Query().Get("page"); got != "" {
		t.Errorf("page = %q on page 1, want it omitted", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "yaml", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("page"); got != "2" {
		t.Errorf("page = %q, want 2", got)
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "yaml", PageNo: clojarsMaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestClojarsResponse(t *testing.T) {
	eng := testClojarsEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        clojarsSearchURL + "?q=yaml",
		Body:       clojarsFixture(t, "clojars.html"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "yaml"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The fixture is the real answer to q=yaml: the first 24 of 67 artifacts.
	if len(out.Results) != 24 {
		t.Errorf("results = %d, want the 24 rows of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://clojars.org/") {
			t.Errorf("result %d: url = %q, want an absolute artifact page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > clojarsSnippetRunes {
			t.Errorf("result %d: content = %d runes, want <= %d", i, got, clojarsSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	first := out.Results[0]
	if first.Title != "clj-commons/clj-yaml" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://clojars.org/clj-commons/clj-yaml" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "YAML encoding and decoding for Clojure") {
		t.Errorf("first content = %q, want the description", first.Content)
	}
	// The version is the text node after the anchor, not part of the title.
	if !strings.Contains(first.Content, "1.0.30") {
		t.Errorf("first content = %q, want the version", first.Content)
	}
	if first.Metadata["version"] != "1.0.30" {
		t.Errorf("first metadata version = %q", first.Metadata["version"])
	}

	// A snapshot version keeps its suffix and stays out of the coordinate.
	var snapshot *models.Result
	for i := range out.Results {
		if out.Results[i].Title == "org.pojagi/clj-yaml" {
			snapshot = &out.Results[i]
			break
		}
	}
	if snapshot == nil {
		t.Fatal("org.pojagi/clj-yaml missing from the fixture results")
	}
	if snapshot.Metadata["version"] != "1.1.1-SNAPSHOT" {
		t.Errorf("snapshot version = %q, want 1.1.1-SNAPSHOT", snapshot.Metadata["version"])
	}
}

// TestClojarsSnippetEdgeCases pins the snippet builder on a row without a
// description, which the fixture does not contain.
func TestClojarsSnippetEdgeCases(t *testing.T) {
	doc := engine.ParseHTML([]byte(`<ul class="row">
	<li class="search-results"><div class="result">
	  <div><div><a href="/bare">bare</a> 0.1.0</div></div><br>
	  <span class="desc"></span><span class="details"></span>
	</div></li></ul>`))
	if doc == nil {
		t.Fatal("parse error")
	}
	rows := engine.Find(doc, clojarsRowXPath)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	link := engine.FindOne(rows[0], `.//a[1]`)
	version := clojarsVersion(rows[0], link, engine.Text(link))
	if version != "0.1.0" {
		t.Errorf("version = %q, want 0.1.0", version)
	}
	if got := clojarsContent(rows[0], ""); got != "Clojars artifact" {
		t.Errorf("content without fields = %q, want %q", got, "Clojars artifact")
	}
	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	clipped := clojarsClip(strings.Repeat("é", 400), clojarsSnippetRunes)
	if got := len([]rune(clipped)); got != clojarsSnippetRunes {
		t.Errorf("clipped content = %d runes, want %d", got, clojarsSnippetRunes)
	}
}
