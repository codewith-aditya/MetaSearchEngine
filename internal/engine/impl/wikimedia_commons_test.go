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

// testCommons builds the engine through its own constructor, so the assertions
// cover the metadata the registry serves in production. The display name is left
// at the engine key; settings.yml overrides it, and results carry whatever
// engine name the entry configured.
func testCommons() *wikimediaCommons {
	return newWikimediaCommonsEngine(config.EngineConfig{Name: "wikimedia_commons", Engine: "wikimedia_commons"})
}

// TestWikimediaCommonsInfo pins the contract entry: key, shortcut, categories,
// paging and the absence of the language trait.
func TestWikimediaCommonsInfo(t *testing.T) {
	info := testCommons().Info()
	if info.Key != "wikimedia_commons" || info.Shortcut != "wc" {
		t.Fatalf("wikimedia_commons: key/shortcut = %q/%q, want wikimedia_commons/wc", info.Key, info.Shortcut)
	}
	want := []string{models.CategoryImages, models.CategoryFiles}
	if len(info.Categories) != len(want) {
		t.Fatalf("wikimedia_commons: categories = %v, want %v", info.Categories, want)
	}
	for i, category := range want {
		if info.Categories[i] != category {
			t.Errorf("wikimedia_commons: categories = %v, want %v", info.Categories, want)
			break
		}
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("wikimedia_commons: paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}
	if info.Language {
		t.Error("wikimedia_commons: Commons has no language subdomains, Language must stay false")
	}
}

// TestWikimediaCommonsRequest checks the action=query parameters the File:
// namespace search needs, and that paging advances the search offset.
func TestWikimediaCommonsRequest(t *testing.T) {
	eng := testCommons()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "cat", PageNo: 1})
	if err != nil {
		t.Fatalf("wikimedia_commons: Request: %v", err)
	}
	if req == nil {
		t.Fatal("wikimedia_commons: Request returned nil")
	}
	if !strings.HasPrefix(req.URL, "https://commons.wikimedia.org/w/api.php?") {
		t.Fatalf("wikimedia_commons: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("wikimedia_commons: parse request URL: %v", err)
	}
	query := u.Query()
	want := map[string]string{
		"action":        "query",
		"format":        "json",
		"formatversion": "2",
		"generator":     "search",
		"gsrsearch":     "cat",
		"gsrnamespace":  "6", // File:
		"gsrlimit":      "10",
		"gsroffset":     "0",
		"prop":          "imageinfo",
		"iiprop":        "url|size|mime|extmetadata",
		"iiurlwidth":    "300",
		"redirects":     "1",
	}
	for key, expected := range want {
		if got := query.Get(key); got != expected {
			t.Errorf("wikimedia_commons: %s = %q, want %q", key, got, expected)
		}
	}
	if ua := req.Header.Get("User-Agent"); !strings.HasPrefix(ua, "metasucherengine/0.1 (metasearch)") {
		t.Errorf("wikimedia_commons: user agent = %q, want the descriptive metasucherengine agent", ua)
	}

	// Page 2 asks for the next slice of the same search.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "cat", PageNo: 2})
	if err != nil {
		t.Fatalf("wikimedia_commons: Request page 2: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("wikimedia_commons: parse page 2 URL: %v", err)
	}
	if got := u.Query().Get("gsroffset"); got != "10" {
		t.Errorf("wikimedia_commons: page 2 gsroffset = %q, want 10", got)
	}

	// A missing page number means page 1, not a negative offset.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "cat"})
	if err != nil {
		t.Fatalf("wikimedia_commons: Request page 0: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("wikimedia_commons: parse page 0 URL: %v", err)
	}
	if got := u.Query().Get("gsroffset"); got != "0" {
		t.Errorf("wikimedia_commons: page 0 gsroffset = %q, want 0", got)
	}
}

// commonsFixture parses the saved answer of
//
//	https://commons.wikimedia.org/w/api.php?action=query&format=json&formatversion=2
//	  &generator=search&gsrsearch=cat&gsrnamespace=6&gsrlimit=10&prop=imageinfo
//	  &iiprop=url|size|mime|extmetadata&iiurlwidth=300
//
// (saved 2026-12-27, ten files, all with imageinfo and extmetadata).
func commonsFixture(t *testing.T) *engine.Results {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "wikimedia_commons.json"))
	if err != nil {
		t.Fatalf("wikimedia_commons: read fixture: %v", err)
	}
	eng := testCommons()
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        commonsAPI,
	}, &models.SearchQuery{Query: "cat", PageNo: 1})
	if err != nil {
		t.Fatalf("wikimedia_commons: Response: %v", err)
	}
	return out
}

// TestWikimediaCommonsResponse parses the saved live answer and checks that
// every hit is a usable image: file description page, image URL, thumbnail and
// a snippet that carries the licence.
func TestWikimediaCommonsResponse(t *testing.T) {
	out := commonsFixture(t)
	if len(out.Results) < 3 {
		t.Fatalf("wikimedia_commons: results = %d, want >= 3", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if strings.HasPrefix(res.Title, "File:") {
			t.Errorf("result %d: title %q still carries the File: prefix", i, res.Title)
		}
		if !strings.HasPrefix(res.URL, "https://commons.wikimedia.org/wiki/File:") {
			t.Errorf("result %d: url %q is not a Commons file description page", i, res.URL)
		}
		if !strings.HasPrefix(res.ImgSrc, "https://") {
			t.Errorf("result %d: img_src %q is not absolute", i, res.ImgSrc)
		}
		if res.ThumbnailSrc == "" {
			t.Errorf("result %d: empty thumbnail_src", i)
		}
		if strings.Contains(res.ImgSrc, "utm_") || strings.Contains(res.ThumbnailSrc, "utm_") {
			t.Errorf("result %d: image URL still carries utm parameters: %q", i, res.ImgSrc)
		}
		if res.Content == "" {
			t.Errorf("result %d: empty content", i)
		}
		if !utf8.ValidString(res.Content) {
			t.Errorf("result %d: content is not valid UTF-8", i)
		}
		if n := utf8.RuneCountInString(res.Content); n > commonsContentChars+1 {
			t.Errorf("result %d: content is %d runes, want <= %d", i, n, commonsContentChars+1)
		}
		if strings.Contains(res.Content, "<") {
			t.Errorf("result %d: content still contains markup: %q", i, res.Content)
		}
		if res.Engine != "wikimedia_commons" {
			t.Errorf("result %d: engine = %q, want wikimedia_commons", i, res.Engine)
		}
	}

	first := out.Results[0]
	if first.Title != "Cat November 2010-1a.jpg" {
		t.Errorf("first result title = %q, want Cat November 2010-1a.jpg", first.Title)
	}
	if !strings.Contains(first.Content, "tabby cat") {
		t.Errorf("first result content = %q, want the file description", first.Content)
	}
	// The facts must survive the clip: they are what makes the licence checkable.
	for _, want := range []string{"1795×2397 px", "image/jpeg", "CC BY-SA 3.0"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first result content = %q, want it to contain %q", first.Content, want)
		}
	}
	if got := first.Metadata["license"]; got != "CC BY-SA 3.0" {
		t.Errorf("first result metadata license = %q, want CC BY-SA 3.0", got)
	}
	if got := first.Metadata["mime"]; got != "image/jpeg" {
		t.Errorf("first result metadata mime = %q, want image/jpeg", got)
	}
	t.Logf("wikimedia_commons: %d results, first=%q content=%q", len(out.Results), first.Title, first.Content)
}

// TestWikimediaCommonsResponseNoMetadata covers a file whose description page
// carries nothing but the facts, and a page without imageinfo (skipped).
func TestWikimediaCommonsResponseNoMetadata(t *testing.T) {
	body := []byte(`{"query":{"pages":[
		{"pageid":1,"ns":6,"title":"File:Bare.svg","index":1,"imageinfo":[
			{"size":2048,"width":120,"height":80,"mime":"image/svg+xml",
			 "url":"https://upload.wikimedia.org/wikipedia/commons/b/bare.svg",
			 "descriptionurl":"https://commons.wikimedia.org/wiki/File:Bare.svg",
			 "thumburl":"https://thumb.wikimedia.org/wikipedia/commons/thumb/b/bare.svg/330px-bare.svg?utm_source=test&utm_campaign=test"}]},
		{"pageid":2,"ns":6,"title":"File:Missing.jpg","index":2}
	]}}`)
	eng := testCommons()
	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body, URL: commonsAPI},
		&models.SearchQuery{Query: "bare", PageNo: 1})
	if err != nil {
		t.Fatalf("wikimedia_commons: Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("wikimedia_commons: results = %d, want 1 (the page without imageinfo is skipped)", len(out.Results))
	}
	res := out.Results[0]
	if res.Content != "120×80 px · image/svg+xml" {
		t.Errorf("wikimedia_commons: content = %q, want the facts without prose", res.Content)
	}
	if strings.Contains(res.ThumbnailSrc, "utm_") {
		t.Errorf("wikimedia_commons: thumbnail_src = %q, want utm parameters stripped", res.ThumbnailSrc)
	}
	if res.ThumbnailSrc != res.ImgSrc {
		t.Errorf("wikimedia_commons: thumbnail_src %q and img_src %q differ", res.ThumbnailSrc, res.ImgSrc)
	}
	if !strings.HasPrefix(res.ThumbnailSrc, "https://thumb.wikimedia.org/wikipedia/commons/thumb/b/bare.svg/330px-bare.svg") {
		t.Errorf("wikimedia_commons: thumbnail_src = %q, want the API thumbnail", res.ThumbnailSrc)
	}
}

// TestWikimediaCommonsResponseError checks that an API level refusal is
// reported instead of silently producing an empty result list.
func TestWikimediaCommonsResponseError(t *testing.T) {
	body := []byte(`{"error":{"code":"cirrussearch-too-busy-error","info":"Search is currently too busy. Please try again later."}}`)
	eng := testCommons()
	_, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body, URL: commonsAPI},
		&models.SearchQuery{Query: "cat"})
	if err == nil {
		t.Fatal("wikimedia_commons: expected an error for an API error payload")
	}
	if !strings.Contains(err.Error(), "cirrussearch-too-busy-error") {
		t.Errorf("wikimedia_commons: error = %v, want the API error code", err)
	}
}

// TestWikimediaCommonsLive talks to Commons itself; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestWikimediaCommonsLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query commons.wikimedia.org")
	}

	eng := testCommons()
	q := &models.SearchQuery{Query: "cat", PageNo: 1}
	req, err := eng.Request(context.Background(), q)
	if err != nil {
		t.Fatalf("wikimedia_commons: Request: %v", err)
	}
	client := netx.NewClient(config.Outgoing{RequestTimeout: 30, MaxRequestTimeout: 30})
	resp, err := client.Do(context.Background(), req)
	if err != nil {
		t.Fatalf("wikimedia_commons: live fetch: %v", err)
	}
	out, err := eng.Response(context.Background(), resp, q)
	if err != nil {
		// Commons answers "cirrussearch-too-busy-error" when its search pool is
		// saturated; that is the backend, not this client, so skip rather than
		// report a red test.
		if strings.Contains(err.Error(), "cirrussearch-too-busy-error") {
			t.Skipf("commons search is busy: %v", err)
		}
		t.Fatalf("wikimedia_commons: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("wikimedia_commons: live results = %d, want >= 3", len(out.Results))
	}
	t.Logf("wikimedia_commons live: %d results, first=%s %q", len(out.Results), out.Results[0].URL, out.Results[0].Title)
}
