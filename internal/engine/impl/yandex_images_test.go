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

// yandexImagesFixtureEndpoint is the URL the saved fixture was fetched from.
const yandexImagesFixtureEndpoint = "https://yandex.com/images/search?text=castle"

func newYandexImagesTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "yandex images",
		Engine:     "yandex_images",
		Shortcut:   "yxi",
		Categories: []string{"images"},
	})
	if err != nil {
		t.Fatalf("engine.New(yandex_images): %v", err)
	}
	return eng
}

func TestYandexImagesInfo(t *testing.T) {
	info := newYandexImagesTestEngine(t).Info()
	if info.Key != "yandex_images" || info.Shortcut != "yxi" {
		t.Errorf("info = %q/%q, want yandex_images/yxi", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryImages {
		t.Errorf("categories = %v, want [images]", info.Categories)
	}
	// Page 2 answers 302 to /showcaptcha, so paging stays off.
	if info.Paging || info.MaxPage != 1 {
		t.Errorf("paging/maxpage = %v/%d, want false/1", info.Paging, info.MaxPage)
	}
}

func TestYandexImagesRequest(t *testing.T) {
	eng := newYandexImagesTestEngine(t)
	ctx := context.Background()

	cases := []struct {
		name string
		q    string
		want string
	}{
		{name: "one word", q: "castle", want: "castle"},
		{name: "two words", q: "sand castle", want: "sand castle"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := eng.Request(ctx, &models.SearchQuery{Query: tc.q})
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
			if u.Host != "yandex.com" || u.Path != "/images/search" {
				t.Errorf("url = %q, want the yandex image search route", req.URL)
			}
			if got := u.Query().Get("text"); got != tc.want {
				t.Errorf("text = %q, want %q", got, tc.want)
			}
			// No page parameter: paging is unsupported.
			if got := u.Query().Get("p"); got != "" {
				t.Errorf("p = %q, want no page parameter", got)
			}
		})
	}
}

func TestYandexImagesResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/yandex_images.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := newYandexImagesTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: body, URL: yandexImagesFixtureEndpoint}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "castle"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	// The fixture holds 30 images; a parser that only reads the first entry
	// would still pass the assertions above.
	if len(out.Results) < 25 {
		t.Errorf("results = %d, want the whole page (>= 25)", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("results[%d] (%s): empty title", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("results[%d] URL = %q, want an absolute source page", i, res.URL)
		}
		// The result must be the page the image lives on, never Yandex's own
		// /images/search viewer.
		if strings.Contains(res.URL, "yandex.") && strings.Contains(res.URL, "/images/search") {
			t.Errorf("results[%d] URL = %q, want the source page", i, res.URL)
		}
		if !strings.HasPrefix(res.ImgSrc, "http") {
			t.Errorf("results[%d] ImgSrc = %q, want an absolute image URL", i, res.ImgSrc)
		}
		if !strings.HasPrefix(res.ThumbnailSrc, "https://") {
			t.Errorf("results[%d] ThumbnailSrc = %q, want an absolute thumbnail URL", i, res.ThumbnailSrc)
		}
		if res.Content == "" {
			t.Errorf("results[%d] (%s): empty content", i, res.URL)
		}
		if res.Engine != "yandex images" {
			t.Errorf("results[%d] Engine = %q, want %q", i, res.Engine, "yandex images")
		}
		if got := res.Metadata["domain"]; got == "" {
			t.Errorf("results[%d] metadata = %v, want the source domain", i, res.Metadata)
		}
	}

	first := out.Results[0]
	if !strings.Contains(first.Content, "x") {
		t.Errorf("content = %q, want the pixel dimensions", first.Content)
	}

	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	clipped := yandexImagesClip(strings.Repeat("é", 400), yandexImagesSnippetRunes)
	if got := len([]rune(clipped)); got != yandexImagesSnippetRunes {
		t.Errorf("clipped content = %d runes, want %d", got, yandexImagesSnippetRunes)
	}
}

// TestYandexImagesCaptchaPage proves a challenge page (no data-state payload)
// is an empty result set, not an error.
func TestYandexImagesCaptchaPage(t *testing.T) {
	const markup = `<html><body><form id="captcha-form"><input name="rep"/></form></body></html>`
	eng := newYandexImagesTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: []byte(markup)}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "castle"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 0 {
		t.Fatalf("results = %d, want 0", len(out.Results))
	}
}

// TestYandexImagesSkipsBrokenRecords proves a record without a source page or
// an image is dropped instead of producing a half-filled card.
func TestYandexImagesSkipsBrokenRecords(t *testing.T) {
	const markup = `<div data-state="{&quot;initialState&quot;:{&quot;serpList&quot;:{&quot;items&quot;:{` +
		`&quot;keys&quot;:[&quot;a&quot;,&quot;b&quot;,&quot;c&quot;],` +
		`&quot;entities&quot;:{` +
		`&quot;a&quot;:{&quot;id&quot;:&quot;a&quot;,&quot;origUrl&quot;:&quot;https://example.com/a.jpg&quot;,&quot;image&quot;:&quot;//th.example.com/a&quot;,&quot;alt&quot;:&quot;A castle&quot;,&quot;origWidth&quot;:800,&quot;origHeight&quot;:600,&quot;snippet&quot;:{&quot;url&quot;:&quot;https://example.com/a&quot;,&quot;domain&quot;:&quot;example.com&quot;,&quot;title&quot;:&quot;A castle page&quot;}},` +
		`&quot;b&quot;:{&quot;id&quot;:&quot;b&quot;,&quot;origUrl&quot;:&quot;https://example.com/b.jpg&quot;,&quot;alt&quot;:&quot;No source&quot;,&quot;snippet&quot;:{&quot;domain&quot;:&quot;example.com&quot;}},` +
		`&quot;c&quot;:{&quot;id&quot;:&quot;c&quot;,&quot;origUrl&quot;:&quot;&quot;,&quot;alt&quot;:&quot;No image&quot;,&quot;snippet&quot;:{&quot;url&quot;:&quot;https://example.com/c&quot;,&quot;domain&quot;:&quot;example.com&quot;}}` +
		`}}}}}"></div>`

	eng := newYandexImagesTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: []byte(markup)}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "castle"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1 (only the complete record)", len(out.Results))
	}
	res := out.Results[0]
	if res.URL != "https://example.com/a" {
		t.Errorf("URL = %q, want the source page", res.URL)
	}
	if res.ThumbnailSrc != "https://th.example.com/a" {
		t.Errorf("ThumbnailSrc = %q, want the protocol-relative URL resolved", res.ThumbnailSrc)
	}
	if res.Content != "example.com · 800x600" {
		t.Errorf("content = %q", res.Content)
	}
}
