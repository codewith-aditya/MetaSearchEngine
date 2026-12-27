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

// pixivFixtureEndpoint is the URL the saved fixture was fetched from.
const pixivFixtureEndpoint = "https://www.pixiv.net/ajax/search/artworks/castle?word=castle&order=date_d&mode=all&p=1&s_mode=s_tag_full&type=all&lang=en"

func newPixivTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "pixiv",
		Engine:     "pixiv",
		Shortcut:   "px",
		Categories: []string{"images"},
	})
	if err != nil {
		t.Fatalf("engine.New(pixiv): %v", err)
	}
	return eng
}

func TestPixivInfo(t *testing.T) {
	info := newPixivTestEngine(t).Info()
	if info.Key != "pixiv" || info.Shortcut != "px" {
		t.Errorf("info = %q/%q, want pixiv/px", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryImages {
		t.Errorf("categories = %v, want [images]", info.Categories)
	}
	if !info.Paging || info.MaxPage != pixivMaxPage {
		t.Errorf("paging/maxpage = %v/%d, want true/%d", info.Paging, info.MaxPage, pixivMaxPage)
	}
}

func TestPixivRequest(t *testing.T) {
	eng := newPixivTestEngine(t)
	ctx := context.Background()

	cases := []struct {
		name     string
		query    models.SearchQuery
		wantPath string
		wantPage string
		wantWord string
		skip     bool
	}{
		{name: "page 1", query: models.SearchQuery{Query: "castle", PageNo: 1}, wantPath: "/ajax/search/artworks/castle", wantPage: "1", wantWord: "castle"},
		{name: "page 3", query: models.SearchQuery{Query: "castle", PageNo: 3}, wantPath: "/ajax/search/artworks/castle", wantPage: "3", wantWord: "castle"},
		{name: "japanese query", query: models.SearchQuery{Query: "城", PageNo: 1}, wantPath: "/ajax/search/artworks/%E5%9F%8E", wantPage: "1", wantWord: "城"},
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
			u, err := url.Parse(req.URL)
			if err != nil {
				t.Fatalf("url.Parse(%q): %v", req.URL, err)
			}
			if u.Scheme != "https" || u.Host != "www.pixiv.net" {
				t.Errorf("url = %q, want the pixiv host", req.URL)
			}
			if got := u.EscapedPath(); got != tc.wantPath {
				t.Errorf("path = %q, want %q", got, tc.wantPath)
			}
			if got := u.Query().Get("p"); got != tc.wantPage {
				t.Errorf("p = %q, want %q", got, tc.wantPage)
			}
			if got := u.Query().Get("word"); got != tc.wantWord {
				t.Errorf("word = %q, want %q", got, tc.wantWord)
			}
			// The endpoint refuses hotlinked requests, so the Referer is part
			// of the contract.
			if got := req.Header.Get("Referer"); !strings.HasPrefix(got, "https://www.pixiv.net/") {
				t.Errorf("Referer = %q, want a pixiv page", got)
			}
		})
	}
}

func TestPixivResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/pixiv.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := newPixivTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: body, URL: pixivFixtureEndpoint}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "castle"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	// The fixture holds 60 artworks, none of them restricted.
	if len(out.Results) < 50 {
		t.Errorf("results = %d, want the whole page (>= 50)", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("results[%d] (%s): empty title", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "https://www.pixiv.net/artworks/") {
			t.Errorf("results[%d] URL = %q, want the artwork page", i, res.URL)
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
		if res.Engine != "pixiv" {
			t.Errorf("results[%d] Engine = %q, want %q", i, res.Engine, "pixiv")
		}
		if res.Metadata["author"] == "" {
			t.Errorf("results[%d] metadata = %v, want the artist", i, res.Metadata)
		}
	}

	first := out.Results[0]
	if !strings.Contains(first.Content, "by ") {
		t.Errorf("content = %q, want the artist credit", first.Content)
	}

	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	clipped := pixivClip(strings.Repeat("城", 400), pixivSnippetRunes)
	if got := len([]rune(clipped)); got != pixivSnippetRunes {
		t.Errorf("clipped content = %d runes, want %d", got, pixivSnippetRunes)
	}
}

// TestPixivDropsRestricted proves R-18 records are filtered even though the
// endpoint returns them for an unrestricted query.
func TestPixivDropsRestricted(t *testing.T) {
	const payload = `{"error":false,"message":"","body":{"illustManga":{"total":2,"lastPage":1,"data":[` +
		`{"id":"1","title":"Castle at dusk","url":"https://i.pximg.net/1_p0_square1200.jpg","tags":["castle","scenery"],"userName":"aki","userId":"9","illustType":0,"xRestrict":0,"pageCount":1},` +
		`{"id":"2","title":"Not safe","url":"https://i.pximg.net/2_p0_square1200.jpg","tags":[],"userName":"bo","userId":"8","illustType":0,"xRestrict":1,"pageCount":1}` +
		`]}}}`

	eng := newPixivTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: []byte(payload)}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "castle"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1 (the restricted record is dropped)", len(out.Results))
	}
	if got := out.Results[0].URL; got != "https://www.pixiv.net/artworks/1" {
		t.Errorf("URL = %q, want the artwork page", got)
	}
	if got := out.Results[0].Content; got != "castle, scenery · by aki · illustration" {
		t.Errorf("content = %q, want tags, artist and kind", got)
	}
}
