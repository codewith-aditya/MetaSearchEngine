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

// techcrunchFixture loads the saved live answer: the real response of
// ?s=climate (page 1) on techcrunch.com.
func techcrunchFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "techcrunch.html"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

// newTechcrunchTestEngine builds the engine through the registry.
func newTechcrunchTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "techcrunch",
		Engine:     "techcrunch",
		Shortcut:   "tc",
		Categories: []string{"news", "it"},
	})
	if err != nil {
		t.Fatalf("engine.New(techcrunch): %v", err)
	}
	return eng
}

func TestTechcrunchInfo(t *testing.T) {
	info := newTechcrunchTestEngine(t).Info()
	if info.Key != "techcrunch" {
		t.Errorf("key = %q, want techcrunch", info.Key)
	}
	if info.Shortcut != "tc" {
		t.Errorf("shortcut = %q, want tc", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	want := map[string]bool{"news": true, "it": true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestTechcrunchRequest(t *testing.T) {
	eng := newTechcrunchTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "climate", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if !strings.HasPrefix(req.URL, techcrunchSearchURL+"/?") {
		t.Errorf("url = %q, want the bare search path for page 1", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("s"); got != "climate" {
		t.Errorf("s = %q, want climate", got)
	}

	// WordPress carries paging in the path, not in the query string.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "climate", PageNo: 3})
	if err != nil {
		t.Fatalf("Request page 3: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 3")
	}
	if !strings.HasPrefix(req.URL, techcrunchSearchURL+"/page/3/?") {
		t.Errorf("url = %q, want the /page/3/ prefix", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "climate", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestTechcrunchResponse(t *testing.T) {
	eng := newTechcrunchTestEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        techcrunchSearchURL + "/?s=climate",
		Body:       techcrunchFixture(t),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "climate"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	// The fixture holds 30 cards; the tc_battlefield company profile carries
	// neither category nor byline and is not a news article.
	if len(out.Results) != 29 {
		t.Errorf("results = %d, want the 29 articles of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://techcrunch.com/") {
			t.Errorf("result %d: url %q is not a techcrunch article", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d: empty snippet", i)
		}
		if got := utf8.RuneCountInString(res.Content); got > techcrunchSnippetRunes {
			t.Errorf("result %d: content is %d runes, want <= %d", i, got, techcrunchSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	first := out.Results[0]
	if first.Title != "The AI boom took over Climate Week and not everyone is happy about it" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://techcrunch.com/2026/09/28/the-ai-boom-took-over-climate-week-and-not-everyone-is-happy-about-it/" {
		t.Errorf("first url = %q", first.URL)
	}
	// No excerpt in a card, so the snippet is the category and the byline.
	if !strings.Contains(first.Content, "Climate") || !strings.Contains(first.Content, "Tim De Chant") {
		t.Errorf("first content = %q, want category and author", first.Content)
	}
	if first.Metadata["section"] != "Climate" {
		t.Errorf("first section = %q, want Climate", first.Metadata["section"])
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from time@datetime")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-09-28" {
		t.Errorf("first published date = %q, want 2026-09-28", got)
	}

	// The page also holds a "Latest" loop; only the first template is results.
	for _, res := range out.Results {
		if res.Title == "Sam Altman proposes a new federal agency, says AI safety 'requires more'" {
			t.Error(`the "Latest" module leaked into the results`)
		}
	}
}
