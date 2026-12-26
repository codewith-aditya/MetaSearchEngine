package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// testDeviantArt builds the engine directly, so the test asserts against the
// same defaults the registry factory hands out.
func testDeviantArt() *deviantart {
	return newDeviantArtEngine(config.EngineConfig{Name: "deviantart", Engine: "deviantart"})
}

// TestDeviantArtRegistration proves init() registered the key.
func TestDeviantArtRegistration(t *testing.T) {
	eng, err := engine.New(config.EngineConfig{Name: "deviantart", Engine: "deviantart"})
	if err != nil {
		t.Fatalf("deviantart: engine.New: %v", err)
	}
	if got := eng.Info().Shortcut; got != "da" {
		t.Fatalf("deviantart: registered shortcut = %q", got)
	}
}

// TestDeviantArtInfo pins the contract entry: key, shortcut, category and the
// deliberate absence of paging.
func TestDeviantArtInfo(t *testing.T) {
	info := testDeviantArt().Info()
	if info.Key != "deviantart" || info.Shortcut != "da" {
		t.Fatalf("deviantart: key/shortcut = %q/%q", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryImages {
		t.Fatalf("deviantart: categories = %v, want [images]", info.Categories)
	}
	if info.Paging || info.MaxPage != 1 {
		t.Fatalf("deviantart: paging = %v/%d, want false/1", info.Paging, info.MaxPage)
	}
}

// TestDeviantArtRequest checks that only q is sent: the paginated form of the
// URL answers 403 from the CloudFront front end, so no page parameter may leak
// into the request.
func TestDeviantArtRequest(t *testing.T) {
	eng := testDeviantArt()

	for _, page := range []int{1, 4} {
		req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "castle", PageNo: page})
		if err != nil {
			t.Fatalf("deviantart: Request page %d: %v", page, err)
		}
		if !strings.HasPrefix(req.URL, "https://www.deviantart.com/search?") {
			t.Fatalf("deviantart: unexpected endpoint %q", req.URL)
		}
		u, err := url.Parse(req.URL)
		if err != nil {
			t.Fatalf("deviantart: parse request URL: %v", err)
		}
		if got := u.Query().Get("q"); got != "castle" {
			t.Errorf("deviantart: q = %q", got)
		}
		if got := u.Query(); len(got) != 1 {
			t.Errorf("deviantart: page %d sent %v, want q only", page, got)
		}
	}
}

// TestDeviantArtResponse parses testdata/deviantart.html, taken from
// https://www.deviantart.com/search?q=sunset on 2026-12-27 with a browser user
// agent (200, 1056481 bytes, 24 deviations).
//
// Provenance note: the fixture is a trimmed copy of that page. The six result
// anchors are verbatim markup from the capture, copied with their thumbnail
// images and signed wixmp URLs; the grid wrapper is a plain div and the page's
// ~1 MB of translations, styles and scripts was dropped. Nothing the parser
// reads was changed.
func TestDeviantArtResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/deviantart.html")
	if err != nil {
		t.Fatalf("deviantart: read fixture: %v", err)
	}

	eng := testDeviantArt()
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://www.deviantart.com/search?q=sunset",
	}, &models.SearchQuery{Query: "sunset"})
	if err != nil {
		t.Fatalf("deviantart: Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("deviantart: got %d results, want >= 3", len(res.Results))
	}

	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("deviantart: result %d has an empty title", i)
		}
		if !strings.HasPrefix(r.URL, "https://www.deviantart.com/") || !strings.Contains(r.URL, "/art/") {
			t.Errorf("deviantart: result %d URL %q is not a deviation", i, r.URL)
		}
		if r.Content == "" {
			t.Errorf("deviantart: result %d has an empty snippet", i)
		}
		if n := utf8.RuneCountInString(r.Content); n > deviantartSnippetChars {
			t.Errorf("deviantart: result %d snippet is %d runes, cap is %d", i, n, deviantartSnippetChars)
		}
		if !strings.HasPrefix(r.ThumbnailSrc, "https://images-wixmp-") {
			t.Errorf("deviantart: result %d thumbnail = %q", i, r.ThumbnailSrc)
		}
		if r.ImgSrc != r.ThumbnailSrc {
			t.Errorf("deviantart: result %d img/thumb differ", i)
		}
		if r.Engine != "deviantart" {
			t.Errorf("deviantart: result %d engine = %q", i, r.Engine)
		}
	}

	first := res.Results[0]
	if first.Title != "Sunset clouds" {
		t.Errorf("deviantart: first title = %q", first.Title)
	}
	if first.Metadata["artist"] != "Ellysiumn" || first.Metadata["kind"] != "visual art" {
		t.Errorf("deviantart: first metadata = %v", first.Metadata)
	}
	if !strings.HasSuffix(first.URL, "/ellysiumn/art/Sunset-clouds-745485491") {
		t.Errorf("deviantart: first URL = %q", first.URL)
	}
	// The title comes from the image alt text, which is why an item whose label
	// and alt differ still reports the title the artist gave it.
	if got := res.Results[3].Title; got != "sunset" {
		t.Errorf("deviantart: lowercase title = %q", got)
	}
}

// TestDeviantArtLabel pins the label split, including the shapes the separator
// search has to survive.
func TestDeviantArtLabel(t *testing.T) {
	cases := []struct {
		label  string
		title  string
		author string
		kind   string
	}{
		{"Sunset by LiliiaSokolova, visual art", "Sunset", "LiliiaSokolova", "visual art"},
		{"Sunset by the sea by kloir, traditional art", "Sunset by the sea", "kloir", "traditional art"},
		{"Untitled", "Untitled", "", ""},
		{"Dragon, digital art", "Dragon", "", "digital art"},
		{"", "", "", ""},
	}
	for _, c := range cases {
		title, author, kind := deviantartLabel(c.label)
		if title != c.title || author != c.author || kind != c.kind {
			t.Errorf("deviantart: label %q split to %q/%q/%q, want %q/%q/%q",
				c.label, title, author, kind, c.title, c.author, c.kind)
		}
	}
}

// TestDeviantArtSkips covers the anchors that are not deviations: a gallery
// link, a link without an image, and a duplicate.
func TestDeviantArtSkips(t *testing.T) {
	body := []byte(`<html><body>
	  <a href="https://www.deviantart.com/ellysiumn/art/" aria-label="Gallery">gallery</a>
	  <a href="https://www.deviantart.com/ellysiumn/art/Sunset-1" aria-label="Sunset by Ellysiumn, visual art">
	    <img alt="Sunset" src="https://images-wixmp-ed30a86b8c4ca887773594c2.wixmp.com/a.jpg"/></a>
	  <a href="https://www.deviantart.com/ellysiumn/art/Sunset-1" aria-label="Sunset by Ellysiumn, visual art">
	    <img alt="Sunset" src="https://images-wixmp-ed30a86b8c4ca887773594c2.wixmp.com/a.jpg"/></a>
	  <a href="https://www.deviantart.com/ellysiumn/art/Sunset-1#comments" aria-label="14 Comments">
	    <svg></svg></a>
	  <a href="https://www.deviantart.com/ellysiumn/art/Sunset-2" aria-label="Sunset by Ellysiumn, visual art"></a>
	</body></html>`)

	eng := testDeviantArt()
	res, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body},
		&models.SearchQuery{Query: "sunset"})
	if err != nil {
		t.Fatalf("deviantart: Response: %v", err)
	}
	// The gallery link, the comment thread anchor and the duplicate are dropped;
	// the anchor without an image still carries a label and a title, so it is
	// kept without a picture.
	if len(res.Results) != 2 {
		t.Fatalf("deviantart: got %d results, want 2", len(res.Results))
	}
	if res.Results[0].ThumbnailSrc == "" {
		t.Error("deviantart: first result lost its thumbnail")
	}
	if res.Results[1].ThumbnailSrc != "" {
		t.Errorf("deviantart: imageless result has a thumbnail %q", res.Results[1].ThumbnailSrc)
	}
}

// TestDeviantArtEmptyPage proves a page with no results is not an error.
func TestDeviantArtEmptyPage(t *testing.T) {
	eng := testDeviantArt()
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<html><body><p>No results found</p></body></html>`),
	}, &models.SearchQuery{Query: "zzqqxx"})
	if err != nil {
		t.Fatalf("deviantart: Response: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("deviantart: empty page produced %d results", len(res.Results))
	}
}

// TestDeviantArtLive queries the real search page. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and deterministic.
//
// The host blocks after a few requests in a row (CloudFront "Request blocked",
// HTTP 403) and recovers after about a minute, so this test is expected to fail
// when the whole live suite runs back to back; it asserts the parser against a
// fresh page when the page arrives.
func TestDeviantArtLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live DeviantArt search page")
	}
	eng := testDeviantArt()
	q := &models.SearchQuery{Query: "castle", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("deviantart: Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("deviantart: live GET %s: %v", req.URL, err)
	}
	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("deviantart: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("deviantart: live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("deviantart: live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("deviantart live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
