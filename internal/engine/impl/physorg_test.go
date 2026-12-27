package impl

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// physorgFixture loads the saved live answer: the real response of
// ?search=climate&sort=date (page 1) on phys.org.
func physorgFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "physorg.html"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

// newPhysorgTestEngine builds the engine through the registry.
func newPhysorgTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "physorg",
		Engine:     "physorg",
		Shortcut:   "phys",
		Categories: []string{"news", "science"},
	})
	if err != nil {
		t.Fatalf("engine.New(physorg): %v", err)
	}
	return eng
}

func TestPhysorgInfo(t *testing.T) {
	info := newPhysorgTestEngine(t).Info()
	if info.Key != "physorg" {
		t.Errorf("key = %q, want physorg", info.Key)
	}
	if info.Shortcut != "phys" {
		t.Errorf("shortcut = %q, want phys", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	want := map[string]bool{"news": true, "science": true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestPhysorgRequest(t *testing.T) {
	eng := newPhysorgTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "climate", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if !strings.HasPrefix(req.URL, physorgSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, physorgSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{"search": "climate", "sort": "date"} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	// The site pages in the path: /search/page2.html?search=…
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "climate", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if !strings.HasPrefix(req.URL, physorgSearchURL+"page2.html?") {
		t.Errorf("url = %q, want the page2.html path", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "climate", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestPhysorgResponse(t *testing.T) {
	eng := newPhysorgTestEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        physorgSearchURL + "?search=climate&sort=date",
		Body:       physorgFixture(t),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "climate"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	if len(out.Results) != 10 {
		t.Errorf("results = %d, want the 10 cards of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://phys.org/news/") {
			t.Errorf("result %d: url %q is not a phys.org article", i, res.URL)
		}
		if got := utf8.RuneCountInString(res.Content); got > physorgSnippetRunes {
			t.Errorf("result %d: content is %d runes, want <= %d", i, got, physorgSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	first := out.Results[0]
	if first.Title != "Experts call for proactive action on aging levees" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://phys.org/news/2026-12-experts-proactive-action-aging-levees.html" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "exposed to major floods") {
		t.Errorf("first content = %q, want the standfirst", first.Content)
	}
	if first.Metadata["section"] != "Sustainability" {
		t.Errorf("first section = %q, want Sustainability", first.Metadata["section"])
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from the Dec 24, 2026 label")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-12-24" {
		t.Errorf("first published date = %q, want 2026-12-24", got)
	}
}
