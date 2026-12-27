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

// wallhavenFixtureEndpoint is the URL the saved fixture was fetched from.
const wallhavenFixtureEndpoint = "https://wallhaven.cc/api/v1/search?q=castle&page=1"

func newWallhavenTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "wallhaven",
		Engine:     "wallhaven",
		Shortcut:   "wh",
		Categories: []string{"images"},
	})
	if err != nil {
		t.Fatalf("engine.New(wallhaven): %v", err)
	}
	return eng
}

func TestWallhavenInfo(t *testing.T) {
	info := newWallhavenTestEngine(t).Info()
	if info.Key != "wallhaven" || info.Shortcut != "wh" {
		t.Errorf("info = %q/%q, want wallhaven/wh", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryImages {
		t.Errorf("categories = %v, want [images]", info.Categories)
	}
	if !info.Paging || info.MaxPage != wallhavenMaxPage {
		t.Errorf("paging/maxpage = %v/%d, want true/%d", info.Paging, info.MaxPage, wallhavenMaxPage)
	}
}

func TestWallhavenRequest(t *testing.T) {
	eng := newWallhavenTestEngine(t)
	ctx := context.Background()

	cases := []struct {
		name  string
		query models.SearchQuery
		page  string
		q     string
		skip  bool
	}{
		{name: "page 1", query: models.SearchQuery{Query: "castle", PageNo: 1}, page: "1", q: "castle"},
		{name: "page 0 defaults to 1", query: models.SearchQuery{Query: "castle", PageNo: 0}, page: "1", q: "castle"},
		{name: "page 4", query: models.SearchQuery{Query: "neon city", PageNo: 4}, page: "4", q: "neon city"},
		{name: "beyond max page", query: models.SearchQuery{Query: "castle", PageNo: 99}, skip: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := eng.Request(ctx, &tc.query)
			if err != nil {
				t.Fatalf("Request: %v", err)
			}
			if tc.skip {
				if req != nil {
					t.Fatalf("Request = %v, want nil beyond MaxPage", req.URL)
				}
				return
			}
			if req == nil {
				t.Fatal("Request = nil")
			}
			if !strings.HasPrefix(req.URL, "https://wallhaven.cc/api/v1/search?") {
				t.Errorf("url = %q, want the wallhaven API endpoint", req.URL)
			}
			u, err := url.Parse(req.URL)
			if err != nil {
				t.Fatalf("url.Parse(%q): %v", req.URL, err)
			}
			if got := u.Query().Get("page"); got != tc.page {
				t.Errorf("page = %q, want %q", got, tc.page)
			}
			if got := u.Query().Get("q"); got != tc.q {
				t.Errorf("q = %q, want %q", got, tc.q)
			}
			if got := u.Query().Get("purity"); got != "" {
				t.Errorf("purity = %q, want the API default (sfw only)", got)
			}
		})
	}
}

func TestWallhavenResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/wallhaven.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := newWallhavenTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: body, URL: wallhavenFixtureEndpoint}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "castle"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	// The fixture holds 24 wallpapers; a parser that only reads the first
	// record would still pass the assertions above.
	if len(out.Results) < 20 {
		t.Errorf("results = %d, want the whole page (>= 20)", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("results[%d] (%s): empty title", i, res.URL)
		}
		if !strings.Contains(res.Title, "wallpaper") {
			t.Errorf("results[%d] title = %q, want the built \"<resolution> <category> wallpaper\"", i, res.Title)
		}
		if !strings.HasPrefix(res.URL, "https://wallhaven.cc/w/") {
			t.Errorf("results[%d] URL = %q, want the wallpaper page", i, res.URL)
		}
		if !strings.HasPrefix(res.ImgSrc, "http") {
			t.Errorf("results[%d] ImgSrc = %q, want an absolute image URL", i, res.ImgSrc)
		}
		if !strings.HasPrefix(res.ThumbnailSrc, "http") {
			t.Errorf("results[%d] ThumbnailSrc = %q, want an absolute thumbnail URL", i, res.ThumbnailSrc)
		}
		if res.Content == "" {
			t.Errorf("results[%d] (%s): empty content", i, res.URL)
		}
		if res.Engine != "wallhaven" {
			t.Errorf("results[%d] Engine = %q, want %q", i, res.Engine, "wallhaven")
		}
	}

	first := out.Results[0]
	if !strings.Contains(first.Content, "views") {
		t.Errorf("content = %q, want the view counter", first.Content)
	}
	if res := first.Metadata["resolution"]; res == "" {
		t.Errorf("metadata = %v, want the resolution", first.Metadata)
	}

	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	clipped := wallhavenClip(strings.Repeat("é", 400), wallhavenSnippetRunes)
	if got := len([]rune(clipped)); got != wallhavenSnippetRunes {
		t.Errorf("clipped content = %d runes, want %d", got, wallhavenSnippetRunes)
	}
}

// TestWallhavenBadPayload proves a non-JSON body (a block page) is reported as
// an error instead of an empty result set.
func TestWallhavenBadPayload(t *testing.T) {
	eng := newWallhavenTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: []byte("<html>nope</html>")}
	if _, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "castle"}); err == nil {
		t.Fatal("Response = nil error, want a decode error")
	}
}
