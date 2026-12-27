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

// pxhereFixtureEndpoint is the URL the saved fixture was fetched from.
const pxhereFixtureEndpoint = "https://pxhere.com/en/photos?q=castle&page=1"

func newPxhereTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "pxhere",
		Engine:     "pxhere",
		Shortcut:   "pxh",
		Categories: []string{"images"},
	})
	if err != nil {
		t.Fatalf("engine.New(pxhere): %v", err)
	}
	return eng
}

func TestPxhereInfo(t *testing.T) {
	info := newPxhereTestEngine(t).Info()
	if info.Key != "pxhere" || info.Shortcut != "pxh" {
		t.Errorf("info = %q/%q, want pxhere/pxh", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryImages {
		t.Errorf("categories = %v, want [images]", info.Categories)
	}
	if !info.Paging || info.MaxPage != pxhereMaxPage {
		t.Errorf("paging/maxpage = %v/%d, want true/%d", info.Paging, info.MaxPage, pxhereMaxPage)
	}
}

func TestPxhereRequest(t *testing.T) {
	eng := newPxhereTestEngine(t)
	ctx := context.Background()

	cases := []struct {
		name     string
		query    models.SearchQuery
		wantPage string
		wantQ    string
		skip     bool
	}{
		{name: "page 1", query: models.SearchQuery{Query: "castle", PageNo: 1}, wantPage: "1", wantQ: "castle"},
		{name: "page 2", query: models.SearchQuery{Query: "castle", PageNo: 2}, wantPage: "2", wantQ: "castle"},
		{name: "two words", query: models.SearchQuery{Query: "sand castle", PageNo: 1}, wantPage: "1", wantQ: "sand castle"},
		{name: "beyond max page", query: models.SearchQuery{Query: "castle", PageNo: 11}, skip: true},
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
			if !strings.HasPrefix(req.URL, "https://pxhere.com/en/photos?") {
				t.Errorf("url = %q, want the pxhere search route", req.URL)
			}
			u, err := url.Parse(req.URL)
			if err != nil {
				t.Fatalf("url.Parse(%q): %v", req.URL, err)
			}
			if got := u.Query().Get("page"); got != tc.wantPage {
				t.Errorf("page = %q, want %q", got, tc.wantPage)
			}
			if got := u.Query().Get("q"); got != tc.wantQ {
				t.Errorf("q = %q, want %q", got, tc.wantQ)
			}
		})
	}
}

func TestPxhereResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/pxhere.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := newPxhereTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: body, URL: pxhereFixtureEndpoint}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "castle"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	// The fixture holds 24 tiles; a parser that only reads the first one would
	// still pass the assertions above.
	if len(out.Results) < 20 {
		t.Errorf("results = %d, want the whole page (>= 20)", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("results[%d] (%s): empty title", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "https://pxhere.com/en/photo/") {
			t.Errorf("results[%d] URL = %q, want the photo page", i, res.URL)
		}
		if !strings.HasPrefix(res.ImgSrc, "https://c.pxhere.com/photos/") {
			t.Errorf("results[%d] ImgSrc = %q, want the 2x render", i, res.ImgSrc)
		}
		if !strings.HasPrefix(res.ThumbnailSrc, "https://c.pxhere.com/photos/") {
			t.Errorf("results[%d] ThumbnailSrc = %q, want the inline render", i, res.ThumbnailSrc)
		}
		if !strings.HasSuffix(res.ImgSrc, "!s2") {
			t.Errorf("results[%d] ImgSrc = %q, want the !s2 variant", i, res.ImgSrc)
		}
		if !strings.HasSuffix(res.ThumbnailSrc, "!s1") {
			t.Errorf("results[%d] ThumbnailSrc = %q, want the !s1 variant", i, res.ThumbnailSrc)
		}
		if res.Content == "" {
			t.Errorf("results[%d] (%s): empty content", i, res.URL)
		}
		if res.Engine != "pxhere" {
			t.Errorf("results[%d] Engine = %q, want %q", i, res.Engine, "pxhere")
		}
		if got := res.Metadata["license"]; got != "CC0" {
			t.Errorf("results[%d] metadata = %v, want the CC0 license", i, res.Metadata)
		}
	}

	// The title is the uploader's keyword list, joined with ", ".
	if got := out.Results[0].Title; strings.Contains(got, ",") && !strings.Contains(got, ", ") {
		t.Errorf("title = %q, want a readable keyword list", got)
	}

	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	clipped := pxhereClip(strings.Repeat("é", 400), pxhereSnippetRunes)
	if got := len([]rune(clipped)); got != pxhereSnippetRunes {
		t.Errorf("clipped content = %d runes, want %d", got, pxhereSnippetRunes)
	}
}

// TestPxhereTileWithoutAlt proves the file-name fallback: some tiles ship with
// an empty alt and must still get a title.
func TestPxhereTileWithoutAlt(t *testing.T) {
	const markup = `<div class="item"><div class="item-container">` +
		`<a href="/en/photo/42" class="current-item-photo">` +
		`<img alt="" src="https://c.pxhere.com/photos/aa/bb/mont_st_michel_sunset-42.jpg!s1" ` +
		`data-src="https://c.pxhere.com/photos/aa/bb/mont_st_michel_sunset-42.jpg!s2"/></a>` +
		`<div class="item-footer"><span class="item-action">` +
		`<button type="button" data-id="42" class="ajax-collection"><em>7</em></button>` +
		`<a class="ajax-like ml5" href="javascript:" data-id="42"><em>9</em></a>` +
		`</span></div></div></div>`

	eng := newPxhereTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: []byte(markup)}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "castle"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(out.Results))
	}
	res := out.Results[0]
	if got := res.Title; got != "Mont St Michel Sunset" {
		t.Errorf("title = %q, want the file-name fallback", got)
	}
	if got := res.Content; got != "CC0 photo · 9 likes · 7 saves" {
		t.Errorf("content = %q", got)
	}
	if got := res.Metadata["photo_id"]; got != "42" {
		t.Errorf("photo_id = %q, want %q", got, "42")
	}
}
