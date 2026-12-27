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

// snapcraftFixture loads the saved live answer from testdata/.
func snapcraftFixture(t *testing.T, name string) []byte {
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

// testSnapcraftEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func testSnapcraftEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "snapcraft",
		Engine:     "snapcraft",
		Shortcut:   "snap",
		Categories: []string{"it", "repos"},
	})
	if err != nil {
		t.Fatalf("engine.New(snapcraft): %v", err)
	}
	return eng
}

func TestSnapcraftInfo(t *testing.T) {
	info := testSnapcraftEngine(t).Info()
	if info.Key != "snapcraft" {
		t.Errorf("key = %q, want %q", info.Key, "snapcraft")
	}
	if info.Shortcut != "snap" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "snap")
	}
	// Page 2 of the v1 answer is already unrelated, so it is never asked for.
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

func TestSnapcraftRequest(t *testing.T) {
	eng := testSnapcraftEngine(t)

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
	if !strings.HasPrefix(req.URL, snapcraftSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, snapcraftSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("q"); got != "yaml" {
		t.Errorf("q = %q, want %q", got, "yaml")
	}
	// Without size the store answers its default page, several times bigger
	// than a result list needs.
	if got := u.Query().Get("size"); got != "20" {
		t.Errorf("size = %q, want 20", got)
	}
	// The store's client announces the series; v1 tolerates its absence, but
	// sending it keeps the request shaped like the real client's.
	if got := req.Header.Get("Snap-Device-Series"); got != snapcraftDeviceSeries {
		t.Errorf("Snap-Device-Series = %q, want %q", got, snapcraftDeviceSeries)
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

func TestSnapcraftResponse(t *testing.T) {
	eng := testSnapcraftEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        snapcraftSearchURL + "?q=yaml",
		Body:       snapcraftFixture(t, "snapcraft.json"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "yaml"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The fixture is the real answer to "yaml": 17 snaps of 87 reported.
	if len(out.Results) != 17 {
		t.Errorf("results = %d, want the 17 snaps of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://snapcraft.io/") {
			t.Errorf("result %d: url = %q, want an absolute snap page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > snapcraftSnippetRunes {
			t.Errorf("result %d: content = %d runes, want <= %d", i, got, snapcraftSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	first := out.Results[0]
	if first.Title != "YAML Language Server" {
		t.Errorf("first title = %q, want YAML Language Server", first.Title)
	}
	// The URL uses package_name, not name (which carries ".publisher").
	if first.URL != "https://snapcraft.io/yaml-language-server" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "YAML Language Server") {
		t.Errorf("first content = %q, want the summary", first.Content)
	}
	if !strings.Contains(first.Content, "v1.24.0") {
		t.Errorf("first content = %q, want the version", first.Content)
	}
	if !strings.Contains(first.Content, "by Alex Murray") {
		t.Errorf("first content = %q, want the publisher", first.Content)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from date_published")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2019-05-21" {
		t.Errorf("first published date = %q, want 2019-05-21", got)
	}

	// A snap whose publisher suffix is in name keeps the slug in the URL.
	var lxd *models.Result
	for i := range out.Results {
		if out.Results[i].Title == "LXD" {
			lxd = &out.Results[i]
			break
		}
	}
	if lxd == nil {
		t.Fatal("LXD missing from the fixture results")
	}
	if lxd.URL != "https://snapcraft.io/lxd" {
		t.Errorf("LXD url = %q", lxd.URL)
	}
}

// TestSnapcraftSnippetEdgeCases pins the snippet builder on the rows the fixture
// has no example of: a snap without a summary and one without any field.
func TestSnapcraftSnippetEdgeCases(t *testing.T) {
	content := snapcraftContent(snapcraftSnap{
		PackageName: "bare-snap",
		Description: "\n\n  First real line\nSecond line",
	})
	if !strings.HasPrefix(content, "First real line") {
		t.Errorf("content = %q, want the first non-empty description line", content)
	}
	if strings.Contains(content, "Second line") {
		t.Errorf("content = %q, want only the first line", content)
	}
	if got := snapcraftContent(snapcraftSnap{PackageName: "x"}); got != "Snap package" {
		t.Errorf("empty content = %q, want %q", got, "Snap package")
	}
	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	clipped := snapcraftClip(strings.Repeat("é", 400), snapcraftSnippetRunes)
	if got := len([]rune(clipped)); got != snapcraftSnippetRunes {
		t.Errorf("clipped content = %d runes, want %d", got, snapcraftSnippetRunes)
	}
}
