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

// stocksnapFixtureEndpoint is the URL the saved fixture was fetched from.
const stocksnapFixtureEndpoint = "https://stocksnap.io/search/castle"

func newStocksnapTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "stocksnap",
		Engine:     "stocksnap",
		Shortcut:   "snp",
		Categories: []string{"images"},
	})
	if err != nil {
		t.Fatalf("engine.New(stocksnap): %v", err)
	}
	return eng
}

func TestStocksnapInfo(t *testing.T) {
	info := newStocksnapTestEngine(t).Info()
	if info.Key != "stocksnap" || info.Shortcut != "snp" {
		t.Errorf("info = %q/%q, want stocksnap/snp", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryImages {
		t.Errorf("categories = %v, want [images]", info.Categories)
	}
	// The search page ignores ?page=2, so paging stays off.
	if info.Paging || info.MaxPage != 1 {
		t.Errorf("paging/maxpage = %v/%d, want false/1", info.Paging, info.MaxPage)
	}
}

func TestStocksnapRequest(t *testing.T) {
	eng := newStocksnapTestEngine(t)
	ctx := context.Background()

	cases := []struct {
		name     string
		query    string
		wantPath string
	}{
		{name: "one word", query: "castle", wantPath: "/search/castle"},
		{name: "two words", query: "sand castle", wantPath: "/search/sand%20castle"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := eng.Request(ctx, &models.SearchQuery{Query: tc.query})
			if err != nil {
				t.Fatalf("Request: %v", err)
			}
			if req == nil {
				t.Fatal("Request = nil")
			}
			u, err := url.Parse(req.URL)
			if err != nil {
				t.Fatalf("url.Parse(%q): %v", req.URL, err)
			}
			if u.Host != "stocksnap.io" {
				t.Errorf("host = %q, want stocksnap.io", u.Host)
			}
			if got := u.EscapedPath(); got != tc.wantPath {
				t.Errorf("path = %q, want %q", got, tc.wantPath)
			}
		})
	}
}

func TestStocksnapResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/stocksnap.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := newStocksnapTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: body, URL: stocksnapFixtureEndpoint}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "castle"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	// The fixture holds 40 editorial cards; a parser that only reads the first
	// one would still pass the assertions above.
	if len(out.Results) < 35 {
		t.Errorf("results = %d, want the whole page (>= 35)", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("results[%d] (%s): empty title", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "https://stocksnap.io/photo/") {
			t.Errorf("results[%d] URL = %q, want the photo page", i, res.URL)
		}
		if !strings.HasPrefix(res.ImgSrc, "https://cdn.stocksnap.io/img-thumbs/960w/") {
			t.Errorf("results[%d] ImgSrc = %q, want the 960px render", i, res.ImgSrc)
		}
		if !strings.HasPrefix(res.ThumbnailSrc, "https://cdn.stocksnap.io/img-thumbs/280h/") {
			t.Errorf("results[%d] ThumbnailSrc = %q, want the card render", i, res.ThumbnailSrc)
		}
		if res.Content == "" {
			t.Errorf("results[%d] (%s): empty content", i, res.URL)
		}
		if res.Engine != "stocksnap" {
			t.Errorf("results[%d] Engine = %q, want %q", i, res.Engine, "stocksnap")
		}
		// The Shutterstock placements are anchors with a tracking redirect;
		// they must never reach the results.
		if strings.Contains(res.URL, "shutterstock") || strings.Contains(res.URL, "7eer.net") {
			t.Errorf("results[%d] URL = %q, want an editorial photo", i, res.URL)
		}
		if got := res.Metadata["license"]; got != "CC0" {
			t.Errorf("results[%d] metadata = %v, want the CC0 license", i, res.Metadata)
		}
	}

	first := out.Results[0]
	if first.Title != "architecture stone" {
		t.Errorf("first title = %q, want the alt text without the boilerplate", first.Title)
	}
	if !strings.Contains(first.Content, "CC0") {
		t.Errorf("content = %q, want the license", first.Content)
	}
	if !strings.Contains(first.Content, "views") {
		t.Errorf("content = %q, want the view counter", first.Content)
	}

	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	clipped := stocksnapClip(strings.Repeat("é", 400), stocksnapSnippetRunes)
	if got := len([]rune(clipped)); got != stocksnapSnippetRunes {
		t.Errorf("clipped content = %d runes, want %d", got, stocksnapSnippetRunes)
	}
}

// TestStocksnapSkipsSponsored proves the sponsored anchor cards (a different
// element with the same class) are not parsed.
func TestStocksnapSkipsSponsored(t *testing.T) {
	const markup = `<div class="photo-grid">` +
		`<a href="http://shutterstock.example/track?id=1" target="_blank" class="photo-grid-item sponsored" rel="nofollow">` +
		`<em>Sponsored</em><img src="https://image.shutterstock.com/a.jpg" alt="Buy a castle"/></a>` +
		`<div class="photo-grid-item"><a href="/photo/castle-hill_ABCDEFGHIJ" class="photo-grid-preview">` +
		`<img src="https://cdn.stocksnap.io/img-thumbs/280h/castle-hill_ABCDEFGHIJ.jpg" alt="Free castle hill stock photo"/></a>` +
		`<div class="photo-grid-details"><span class="related-keywords"><a href="/search/castle">castle</a></span>` +
		`<ul class="stats"><li class="views">12</li><li class="downloads">3</li></ul></div></div>` +
		`</div>`

	eng := newStocksnapTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: []byte(markup)}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "castle"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1 (the sponsored card is skipped)", len(out.Results))
	}
	res := out.Results[0]
	if got := res.Title; got != "castle hill" {
		t.Errorf("title = %q, want %q", got, "castle hill")
	}
	if got := res.ImgSrc; got != "https://cdn.stocksnap.io/img-thumbs/960w/castle-hill_ABCDEFGHIJ.jpg" {
		t.Errorf("ImgSrc = %q, want the 960px render", got)
	}
	if got := res.Content; got != "castle · CC0 · 12 views · 3 downloads" {
		t.Errorf("content = %q", got)
	}
	if got := res.Metadata["photo_id"]; got != "ABCDEFGHIJ" {
		t.Errorf("photo_id = %q, want the CDN id", got)
	}
}
