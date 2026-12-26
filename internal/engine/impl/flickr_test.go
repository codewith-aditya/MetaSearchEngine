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

// testFlickr builds the engine directly, so the test asserts against the same
// defaults the registry factory hands out.
func testFlickr() *flickr {
	return newFlickrEngine(config.EngineConfig{Name: "flickr", Engine: "flickr"})
}

// TestFlickrRegistration proves init() registered the key.
func TestFlickrRegistration(t *testing.T) {
	eng, err := engine.New(config.EngineConfig{Name: "flickr", Engine: "flickr"})
	if err != nil {
		t.Fatalf("flickr: engine.New: %v", err)
	}
	if got := eng.Info().Key; got != "flickr" {
		t.Fatalf("flickr: registered key = %q", got)
	}
}

// TestFlickrInfo pins the contract entry: key, shortcut, category, paging.
func TestFlickrInfo(t *testing.T) {
	info := testFlickr().Info()
	if info.Key != "flickr" || info.Shortcut != "fl" {
		t.Fatalf("flickr: key/shortcut = %q/%q", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryImages {
		t.Fatalf("flickr: categories = %v, want [images]", info.Categories)
	}
	if !info.Paging || info.MaxPage != flickrDefaultMaxPage {
		t.Fatalf("flickr: paging = %v/%d", info.Paging, info.MaxPage)
	}
}

// TestFlickrRequest checks text/page and the page cap.
func TestFlickrRequest(t *testing.T) {
	eng := testFlickr()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "sunset", PageNo: 1})
	if err != nil {
		t.Fatalf("flickr: Request: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://www.flickr.com/search/?") {
		t.Fatalf("flickr: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("flickr: parse request URL: %v", err)
	}
	if got := u.Query().Get("text"); got != "sunset" {
		t.Errorf("flickr: text = %q", got)
	}
	if u.Query().Has("page") {
		t.Errorf("flickr: page 1 must not send page=, got %q", u.Query().Get("page"))
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "sunset", PageNo: 2})
	if err != nil {
		t.Fatalf("flickr: Request page 2: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("flickr: parse page 2 URL: %v", err)
	}
	if got := u.Query().Get("page"); got != "2" {
		t.Errorf("flickr: page = %q, want 2", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "x", PageNo: flickrDefaultMaxPage + 1})
	if err != nil {
		t.Fatalf("flickr: Request beyond max page: %v", err)
	}
	if req != nil {
		t.Fatalf("flickr: page %d returned a request, want nil", flickrDefaultMaxPage+1)
	}
}

// TestFlickrResponse parses testdata/flickr.html, taken from
// https://www.flickr.com/search/?text=sunset on 2026-12-27 (200, 835474 bytes,
// 25 photos in the model export).
//
// Provenance note: the fixture is a trimmed copy of that page. The five photo
// objects of the model export are verbatim JSON from the capture, the legend was
// rewritten for their five indices, two grid cells are copied as they appeared,
// and the ~800 KB of application script, stylesheet and tracking markup around
// them was dropped. Nothing the parser reads was changed.
func TestFlickrResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/flickr.html")
	if err != nil {
		t.Fatalf("flickr: read fixture: %v", err)
	}

	eng := testFlickr()
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://www.flickr.com/search/?text=sunset",
	}, &models.SearchQuery{Query: "sunset", PageNo: 1})
	if err != nil {
		t.Fatalf("flickr: Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("flickr: got %d results, want >= 3", len(res.Results))
	}

	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("flickr: result %d has an empty title", i)
		}
		if !strings.HasPrefix(r.URL, "https://www.flickr.com/photos/") {
			t.Errorf("flickr: result %d URL %q is not a photo page", i, r.URL)
		}
		if r.Content == "" {
			t.Errorf("flickr: result %d has an empty snippet", i)
		}
		if n := utf8.RuneCountInString(r.Content); n > flickrSnippetChars {
			t.Errorf("flickr: result %d snippet is %d runes, cap is %d", i, n, flickrSnippetChars)
		}
		if !strings.HasPrefix(r.ThumbnailSrc, "https://live.staticflickr.com/") {
			t.Errorf("flickr: result %d thumbnail = %q", i, r.ThumbnailSrc)
		}
		if !strings.HasPrefix(r.ImgSrc, "https://live.staticflickr.com/") {
			t.Errorf("flickr: result %d image = %q", i, r.ImgSrc)
		}
		if r.Engine != "flickr" {
			t.Errorf("flickr: result %d engine = %q", i, r.Engine)
		}
		if r.Metadata["owner"] == "" {
			t.Errorf("flickr: result %d metadata = %v, want an owner", i, r.Metadata)
		}
		// The photo id is the last path segment; a hit with the wrong id would
		// point at somebody else's photo.
		if id := pathTail(r.URL); len(id) < 8 || strings.ContainsAny(id, "@/") {
			t.Errorf("flickr: result %d id %q looks wrong", i, id)
		}
	}

	first := res.Results[0]
	if first.Title != "sunset" || first.Metadata["owner"] != "_ PokemonaDeChroma _" {
		t.Errorf("flickr: first result = %q / %v", first.Title, first.Metadata)
	}
	if !strings.HasSuffix(first.URL, "/photos/pokemonadechroma/38748906441") {
		t.Errorf("flickr: first URL = %q", first.URL)
	}
	if !strings.Contains(first.ThumbnailSrc, "38748906441_2a4baf2c47_n.jpg") {
		t.Errorf("flickr: first thumbnail = %q, want the n size", first.ThumbnailSrc)
	}
	// The alias of the fifth photo is an NSID, which must survive escaping.
	if got := res.Results[4].URL; !strings.Contains(got, "22215438@N05") {
		t.Errorf("flickr: NSID alias URL = %q", got)
	}
}

// pathTail is the last segment of a URL path.
func pathTail(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.TrimSuffix(u.Path, "/"), "/")
	return parts[len(parts)-1]
}

// TestFlickrModelObject covers the brace scan that cuts the JavaScript literal
// out of the page: strings may contain braces, quotes may be escaped, and an
// unterminated object must not run to the end of the document.
func TestFlickrModelObject(t *testing.T) {
	page := []byte(`<html><script>var a = {"nope": 1}, modelExport: {"main":{"x":[{"data":"a } b \" c"}]}}, tail = 2;</script></html>`)
	got := string(flickrModelObject(page))
	if got != `{"main":{"x":[{"data":"a } b \" c"}]}}` {
		t.Fatalf("flickr: model object = %q", got)
	}

	if flickrModelObject([]byte(`<html>no model here</html>`)) != nil {
		t.Fatal("flickr: found a model object in a page without one")
	}
	if flickrModelObject([]byte(`<script>modelExport: {"unterminated": true`)) != nil {
		t.Fatal("flickr: an unterminated object was returned")
	}
}

// TestFlickrAlternateModelName proves the parser still finds photos when the
// grid registers itself under a different model name.
func TestFlickrAlternateModelName(t *testing.T) {
	body := []byte(`<html><script>modelExport: {"main":{"photo-grid-v2":[{"data":{"photos":{"data":{"_data":[
	  {"data":{"id":"1","pathAlias":"someone","username":"Someone","title":"A river","sizes":{"data":{"n":{"data":{"displayUrl":"//live.staticflickr.com/1/1_abc_n.jpg"}}}}}},
	  {"data":{"id":"2","pathAlias":"","username":"Nobody","title":"","sizes":{"data":{"m":{"data":{"displayUrl":"//live.staticflickr.com/2/2_def_m.jpg"}}}}}}
	]}}}}]}}}</script></html>`)

	eng := testFlickr()
	res, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body},
		&models.SearchQuery{Query: "river"})
	if err != nil {
		t.Fatalf("flickr: Response: %v", err)
	}
	if len(res.Results) != 2 {
		t.Fatalf("flickr: got %d results, want 2", len(res.Results))
	}
	if got := res.Results[0].URL; got != "https://www.flickr.com/photos/someone/1" {
		t.Errorf("flickr: alias photo URL = %q", got)
	}
	// No alias: the id-only resolver is the fallback, and an untitled photo is
	// labelled with its account.
	if got := res.Results[1].URL; got != "https://www.flickr.com/photo.gne?id=2" {
		t.Errorf("flickr: id-only photo URL = %q", got)
	}
	if got := res.Results[1].Title; got != "Photo by Nobody" {
		t.Errorf("flickr: untitled photo title = %q", got)
	}
	if got := res.Results[1].ThumbnailSrc; got != "https://live.staticflickr.com/2/2_def_m.jpg" {
		t.Errorf("flickr: thumbnail fallback = %q", got)
	}
}

// TestFlickrMixedModels covers the shape the live page has: main holds the photo
// grid, one string reference per photo under photo-lite-models, and the Getty
// advert strip, all with different shapes. Decoding the export with a single Go
// type used to fail on the references and lose the whole page.
func TestFlickrMixedModels(t *testing.T) {
	body := []byte(`<html><script>modelExport: {"main":{
	  "search-photos-lite-models":[{"data":{"_flickrModelRegistry":"search-photos-lite-models","photos":{"data":{"_data":[
	    {"data":{"id":"111","pathAlias":"someone","username":"Someone","title":"A river","sizes":{"data":{"n":{"data":{"displayUrl":"//live.staticflickr.com/1/111_n.jpg"}}}}}},
	    {"data":{"id":"222","pathAlias":"other","username":"Other","title":"A hill","sizes":{"data":{"m":{"data":{"displayUrl":"//live.staticflickr.com/2/222_m.jpg"}}}}}},
	    {"data":{"id":"333","pathAlias":"third","username":"Third","title":"A wood","sizes":{"data":{"z":{"data":{"displayUrl":"//live.staticflickr.com/3/333_z.jpg"}}}}}}
	  ]}}}}],
	  "photo-lite-models":[{"data":"~0"},{"data":"~1"},{"data":"~2"}],
	  "getty-search-models":[{"data":{"_flickrModelRegistry":"getty-search-models","images":[{"id":"x"}]}}]
	}}</script></html>`)

	eng := testFlickr()
	res, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body},
		&models.SearchQuery{Query: "river"})
	if err != nil {
		t.Fatalf("flickr: Response: %v", err)
	}
	if len(res.Results) != 3 {
		t.Fatalf("flickr: got %d results, want 3", len(res.Results))
	}
	if got := res.Results[2].URL; got != "https://www.flickr.com/photos/third/333" {
		t.Errorf("flickr: third result URL = %q", got)
	}
}

// TestFlickrMissingModel proves a page without the export is an error, not an
// empty result set: that page is a markup change, not an empty search.
func TestFlickrMissingModel(t *testing.T) {
	eng := testFlickr()
	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<html><body><div class="photo-list"></div></body></html>`),
	}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("flickr: a page without the model was not reported as an error")
	}
}

// TestFlickrEmptyModel proves a search with no hits is an empty result set.
func TestFlickrEmptyModel(t *testing.T) {
	eng := testFlickr()
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<html><script>modelExport: {"main":{"search-photos-lite-models":[{"data":{"photos":{"data":{"_data":[]}}}}]}}</script></html>`),
	}, &models.SearchQuery{Query: "zzqqxx"})
	if err != nil {
		t.Fatalf("flickr: Response: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("flickr: empty model produced %d results", len(res.Results))
	}
}

// TestFlickrLive queries the real search page. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and deterministic.
func TestFlickrLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live Flickr search page")
	}
	eng := testFlickr()
	q := &models.SearchQuery{Query: "sunset", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("flickr: Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("flickr: live GET %s: %v", req.URL, err)
	}
	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("flickr: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("flickr: live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("flickr: live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("flickr live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
