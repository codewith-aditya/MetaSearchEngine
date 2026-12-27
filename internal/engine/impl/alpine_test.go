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

// alpineFixture loads the saved live search page from testdata/.
func alpineFixture(t *testing.T, name string) []byte {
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

// testAlpineEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func testAlpineEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "alpine",
		Engine:     "alpine",
		Shortcut:   "alp",
		Categories: []string{"it", "repos"},
	})
	if err != nil {
		t.Fatalf("engine.New(alpine): %v", err)
	}
	return eng
}

func TestAlpineInfo(t *testing.T) {
	info := testAlpineEngine(t).Info()
	if info.Key != "alpine" {
		t.Errorf("key = %q, want %q", info.Key, "alpine")
	}
	if info.Shortcut != "alp" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "alp")
	}
	// The site pages 50 rows at a time with ?page=N.
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != alpineMaxPage {
		t.Errorf("MaxPage = %d, want %d", info.MaxPage, alpineMaxPage)
	}
	want := map[string]bool{"it": true, "repos": true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestAlpineRequest(t *testing.T) {
	eng := testAlpineEngine(t)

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
	if !strings.HasPrefix(req.URL, alpineSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, alpineSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	// The name filter is a LIKE pattern: without the wildcards only a package
	// literally named "yaml" would answer.
	if got := u.Query().Get("name"); got != "*yaml*" {
		t.Errorf("name = %q, want %q", got, "*yaml*")
	}
	if got := u.Query().Get("page"); got != "" {
		t.Errorf("page = %q on page 1, want it omitted", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json glib", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("name"); got != "*json*glib*" {
		t.Errorf("name = %q, want the words joined by wildcards", got)
	}
	if got := u.Query().Get("page"); got != "2" {
		t.Errorf("page = %q, want 2", got)
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "yaml", PageNo: alpineMaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestAlpinePattern(t *testing.T) {
	cases := map[string]string{
		"yaml":         "*yaml*",
		" json  glib ": "*json*glib*",
		"*yaml*":       "*yaml*",
		"":             "",
	}
	for query, want := range cases {
		if got := alpinePattern(query); got != want {
			t.Errorf("alpinePattern(%q) = %q, want %q", query, got, want)
		}
	}
}

func TestAlpineResponse(t *testing.T) {
	eng := testAlpineEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        alpineSearchURL + "?name=%2Ayaml%2A",
		Body:       alpineFixture(t, "alpine.html"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "yaml"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The fixture is the real answer to name=*yaml*: 50 rows, which is one page.
	if len(out.Results) != 50 {
		t.Errorf("results = %d, want the 50 rows of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://pkgs.alpinelinux.org/package/") {
			t.Errorf("result %d: url = %q, want an absolute package page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > alpineSnippetRunes {
			t.Errorf("result %d: content = %d runes, want <= %d", i, got, alpineSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	first := out.Results[0]
	if first.Title != "py3-librelingo-yaml-loader" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://pkgs.alpinelinux.org/package/edge/community/x86_64/py3-librelingo-yaml-loader" {
		t.Errorf("first url = %q", first.URL)
	}
	for _, want := range []string{
		"Load YAML-based LibreLingo courses",
		"1.12.0-r3",
		"edge/community/x86_64",
		"AGPL-3.0-only",
		"maintained by Bart Ribbers",
	} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want it to contain %q", first.Content, want)
		}
	}
	// The URL column holds the upstream project, not a package page.
	if upstream := first.Metadata["upstream"]; upstream != "https://github.com/LibreLingo/LibreLingo" {
		t.Errorf("first metadata upstream = %q, want the project URL", upstream)
	}

	// The package the query names is in the same page, under its own path.
	var yaml *models.Result
	for i := range out.Results {
		if out.Results[i].Title == "yaml" {
			yaml = &out.Results[i]
			break
		}
	}
	if yaml == nil {
		t.Fatal("the package yaml is missing from the fixture results")
	}
	if yaml.URL != "https://pkgs.alpinelinux.org/package/edge/main/x86_64/yaml" {
		t.Errorf("yaml url = %q", yaml.URL)
	}
	if !strings.Contains(yaml.Content, "YAML 1.1 parser and emitter written in C") {
		t.Errorf("yaml content = %q, want the synopsis", yaml.Content)
	}
}

// TestAlpineContentEdgeCases pins the snippet builder on a row without the
// optional columns, which the fixture does not contain.
func TestAlpineContentEdgeCases(t *testing.T) {
	doc := engine.ParseHTML([]byte(`<table class="pure-table"><tbody>
	<tr><td class="package"><a href="/package/edge/main/x86_64/bare">bare</a></td>
	<td class="version"></td><td class="license"></td>
	<td class="branch">edge</td><td class="repo">main</td><td class="arch">x86_64</td>
	<td class="maintainer"></td></tr></tbody></table>`))
	if doc == nil {
		t.Fatal("parse error")
	}
	rows := engine.Find(doc, alpineRowXPath)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	link := engine.FindOne(rows[0], `.//td[contains(concat(" ", normalize-space(@class), " "), " package ")]/a`)
	content := alpineContent(rows[0], link)
	if !strings.Contains(content, "edge/main/x86_64") {
		t.Errorf("content = %q, want the branch/repo/arch triple", content)
	}
	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	clipped := alpineClip(strings.Repeat("é", 400), alpineSnippetRunes)
	if got := len([]rune(clipped)); got != alpineSnippetRunes {
		t.Errorf("clipped content = %d runes, want %d", got, alpineSnippetRunes)
	}
}
