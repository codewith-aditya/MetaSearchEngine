package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// openclipartFixtureEndpoint is the URL the saved fixture was fetched from.
const openclipartFixtureEndpoint = "https://openclipart.org/search/?query=castle"

func newOpenclipartTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "openclipart",
		Engine:     "openclipart",
		Shortcut:   "ocl",
		Categories: []string{"images"},
	})
	if err != nil {
		t.Fatalf("engine.New(openclipart): %v", err)
	}
	return eng
}

func TestOpenclipartInfo(t *testing.T) {
	info := newOpenclipartTestEngine(t).Info()
	if info.Key != "openclipart" || info.Shortcut != "ocl" {
		t.Errorf("info = %q/%q, want openclipart/ocl", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryImages {
		t.Errorf("categories = %v, want [images]", info.Categories)
	}
	// The gallery pages through a signed feed URL, not a query parameter.
	if info.Paging || info.MaxPage != 1 {
		t.Errorf("paging/maxpage = %v/%d, want false/1", info.Paging, info.MaxPage)
	}
}

func TestOpenclipartRequest(t *testing.T) {
	eng := newOpenclipartTestEngine(t)
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "castle"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request = nil")
	}
	if !strings.HasPrefix(req.URL, "https://openclipart.org/search/?") {
		t.Errorf("url = %q, want the openclipart search route", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", req.URL, err)
	}
	if got := u.Query().Get("query"); got != "castle" {
		t.Errorf("query = %q, want %q", got, "castle")
	}
}

func TestOpenclipartResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/openclipart.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := newOpenclipartTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: body, URL: openclipartFixtureEndpoint}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "castle"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	// The fixture holds 32 clips; a parser that only reads the first card
	// would still pass the assertions above.
	if len(out.Results) < 30 {
		t.Errorf("results = %d, want the whole page (>= 30)", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("results[%d] (%s): empty title", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "https://openclipart.org/detail/") {
			t.Errorf("results[%d] URL = %q, want the clip detail page", i, res.URL)
		}
		if !strings.HasPrefix(res.ImgSrc, "https://openclipart.org/image/") {
			t.Errorf("results[%d] ImgSrc = %q, want the 800px render", i, res.ImgSrc)
		}
		if !strings.HasPrefix(res.ThumbnailSrc, "https://openclipart.org/image/") {
			t.Errorf("results[%d] ThumbnailSrc = %q, want the card thumbnail", i, res.ThumbnailSrc)
		}
		if res.Content == "" {
			t.Errorf("results[%d] (%s): empty content", i, res.URL)
		}
		if res.Engine != "openclipart" {
			t.Errorf("results[%d] Engine = %q, want %q", i, res.Engine, "openclipart")
		}
		if got := res.Metadata["license"]; got != "CC0" {
			t.Errorf("results[%d] metadata = %v, want the CC0 license", i, res.Metadata)
		}
	}

	first := out.Results[0]
	if first.Title != "Eltz Castle" {
		t.Errorf("first title = %q, want %q", first.Title, "Eltz Castle")
	}
	if first.ImgSrc != "https://openclipart.org/image/800px/265980" {
		t.Errorf("first ImgSrc = %q, want the 800px render of the card id", first.ImgSrc)
	}
	if !strings.Contains(first.Content, "views") || !strings.Contains(first.Content, "downloads") {
		t.Errorf("content = %q, want the view and download counters", first.Content)
	}

	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	clipped := openclipartClip(strings.Repeat("é", 400), openclipartSnippetRunes)
	if got := len([]rune(clipped)); got != openclipartSnippetRunes {
		t.Errorf("clipped content = %d runes, want %d", got, openclipartSnippetRunes)
	}
}

// TestOpenclipartEmptyPage proves a consent or error page yields no results
// instead of a panic or a bogus card.
func TestOpenclipartEmptyPage(t *testing.T) {
	const markup = `<html><body><div class="gallery"><p>Nothing found</p></div></body></html>`
	eng := newOpenclipartTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: []byte(markup)}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "zzzz"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 0 {
		t.Fatalf("results = %d, want 0", len(out.Results))
	}
}
