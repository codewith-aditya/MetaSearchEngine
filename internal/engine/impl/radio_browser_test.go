package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// testRadioBrowser builds the engine through its own constructor, so the
// assertions cover the metadata the registry serves in production.
func testRadioBrowser() *radioBrowser {
	return newRadioBrowserEngine(config.EngineConfig{Name: "radio browser", Engine: "radio_browser"})
}

// TestRadioBrowserInfo pins the contract entry: key, display name, shortcut,
// category and paging.
func TestRadioBrowserInfo(t *testing.T) {
	info := testRadioBrowser().Info()
	if info.Key != "radio_browser" || info.Shortcut != "rb" {
		t.Fatalf("radio_browser: key/shortcut = %q/%q, want radio_browser/rb", info.Key, info.Shortcut)
	}
	if info.Name != "radio browser" {
		t.Errorf("radio_browser: name = %q, want %q", info.Name, "radio browser")
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryMusic {
		t.Errorf("radio_browser: categories = %v, want [music]", info.Categories)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("radio_browser: paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}
}

// TestRadioBrowserRequest checks the search parameters: the name match, the
// click-count ordering, the broken-station filter and the offset paging.
func TestRadioBrowserRequest(t *testing.T) {
	eng := testRadioBrowser()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "jazz", PageNo: 1})
	if err != nil {
		t.Fatalf("radio_browser: Request: %v", err)
	}
	if req == nil {
		t.Fatal("radio_browser: Request returned nil")
	}
	if !strings.HasPrefix(req.URL, radioBrowserBaseURL+radioBrowserSearchPath+"?") {
		t.Fatalf("radio_browser: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("radio_browser: parse request URL: %v", err)
	}
	query := u.Query()
	want := map[string]string{
		"name":       "jazz",
		"limit":      "20",
		"hidebroken": "true",
		"order":      "clickcount",
		"reverse":    "true",
	}
	for key, expected := range want {
		if got := query.Get(key); got != expected {
			t.Errorf("radio_browser: %s = %q, want %q", key, got, expected)
		}
	}
	// The first page needs no offset.
	if got := query.Get("offset"); got != "" {
		t.Errorf("radio_browser: offset on page 1 = %q, want none", got)
	}
	if ua := req.Header.Get("User-Agent"); !strings.HasPrefix(ua, "metasucherengine/0.1 (metasearch)") {
		t.Errorf("radio_browser: user agent = %q, want the descriptive metasucherengine agent", ua)
	}

	// Page 3 asks for the third block of stations.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "jazz", PageNo: 3})
	if err != nil {
		t.Fatalf("radio_browser: Request page 3: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("radio_browser: parse page 3 URL: %v", err)
	}
	if got := u.Query().Get("offset"); got != "40" {
		t.Errorf("radio_browser: page 3 offset = %q, want 40", got)
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "jazz", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("radio_browser: Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("radio_browser: Request past MaxPage = %q, want nil", req.URL)
	}

	// A `base_url` setting points the engine at another host of the pool.
	other := newRadioBrowserEngine(config.EngineConfig{
		Name:   "radio browser",
		Engine: "radio_browser",
		Extra:  map[string]any{"base_url": "https://de2.api.radio-browser.info/"},
	})
	req, err = other.Request(context.Background(), &models.SearchQuery{Query: "jazz"})
	if err != nil {
		t.Fatalf("radio_browser: Request other host: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://de2.api.radio-browser.info"+radioBrowserSearchPath+"?") {
		t.Errorf("radio_browser: other host endpoint = %q", req.URL)
	}
}

// radioBrowserFixture parses the saved answer of
//
//	https://de1.api.radio-browser.info/json/stations/search?name=jazz&limit=20
//	  &hidebroken=true&order=clickcount&reverse=true
//
// (saved 2026-12-27, twenty stations, seventeen with an https logo).
func radioBrowserFixture(t *testing.T) *engine.Results {
	t.Helper()
	eng := testRadioBrowser()
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       registryFixture(t, "radio_browser.json"),
		URL:        radioBrowserBaseURL + radioBrowserSearchPath,
	}, &models.SearchQuery{Query: "jazz", PageNo: 1})
	if err != nil {
		t.Fatalf("radio_browser: Response: %v", err)
	}
	return out
}

// TestRadioBrowserResponse parses the saved live answer: absolute station URLs,
// the tags/country/format snippet, and only https logos.
func TestRadioBrowserResponse(t *testing.T) {
	out := radioBrowserFixture(t)
	if len(out.Results) != 20 {
		t.Fatalf("radio_browser: results = %d, want the 20 stations of the fixture", len(out.Results))
	}

	thumbnails := 0
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http://") && !strings.HasPrefix(res.URL, "https://") {
			t.Errorf("result %d: url %q is not absolute", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d: empty content", i)
		}
		if !utf8.ValidString(res.Content) {
			t.Errorf("result %d: content is not valid UTF-8", i)
		}
		if n := utf8.RuneCountInString(res.Content); n > radioBrowserSnippetChars {
			t.Errorf("result %d: content is %d runes, want <= %d", i, n, radioBrowserSnippetChars)
		}
		if res.ThumbnailSrc != "" {
			thumbnails++
			// A secure page must never load a mixed-content logo.
			if !strings.HasPrefix(res.ThumbnailSrc, "https://") {
				t.Errorf("result %d: thumbnail_src %q is not https", i, res.ThumbnailSrc)
			}
		}
		if res.Engine != "radio browser" {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, "radio browser")
		}
	}
	if thumbnails != 17 {
		t.Errorf("radio_browser: %d results kept a logo, want the 17 https favicons of the fixture", thumbnails)
	}

	first := out.Results[0]
	if first.Title != "101 SMOOTH JAZZ" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "http://101smoothjazz.com/" {
		t.Errorf("first url = %q, want the station homepage", first.URL)
	}
	if want := "easy listening, jazz, smooth jazz · The United States Of America · MP3 192 kbps"; first.Content != want {
		t.Errorf("first content = %q, want %q", first.Content, want)
	}
	// The first station publishes an http favicon only, so it is dropped.
	if first.ThumbnailSrc != "" {
		t.Errorf("first result: thumbnail_src = %q, want none for an http favicon", first.ThumbnailSrc)
	}
	t.Logf("radio_browser: %d stations, %d logos, first=%q", len(out.Results), thumbnails, first.Content)
}

// TestRadioBrowserSnippet covers the snippet helpers with combinations the
// fixture does not contain.
func TestRadioBrowserSnippet(t *testing.T) {
	cases := []struct {
		station radioBrowserStation
		want    string
	}{
		{
			station: radioBrowserStation{Tags: "jazz,smooth", Country: "Brazil", Codec: "mp3", Bitrate: 128},
			want:    "jazz, smooth · Brazil · MP3 128 kbps",
		},
		// No codec: the format is dropped rather than rendered as " kbps".
		{station: radioBrowserStation{Tags: "ambient", Country: "Japan"}, want: "ambient · Japan"},
		// No bitrate: the codec stands alone.
		{station: radioBrowserStation{Country: "Italy", Codec: "aac"}, want: "Italy · AAC"},
		// No country name: the state is used instead.
		{station: radioBrowserStation{State: "Bavaria", Codec: "MP3"}, want: "Bavaria · MP3"},
		{station: radioBrowserStation{}, want: "Internet radio station"},
	}
	for _, tc := range cases {
		if got := radioBrowserSnippet(tc.station); got != tc.want {
			t.Errorf("radioBrowserSnippet(%+v) = %q, want %q", tc.station, got, tc.want)
		}
	}

	long := strings.Repeat("a", radioBrowserSnippetChars+50)
	if n := utf8.RuneCountInString(radioBrowserClip(long, radioBrowserSnippetChars)); n != radioBrowserSnippetChars {
		t.Errorf("radioBrowserClip = %d runes, want %d", n, radioBrowserSnippetChars)
	}
}

// TestRadioBrowserLink covers the URL chain: homepage first, then the resolved
// stream, then the playlist the station registered.
func TestRadioBrowserLink(t *testing.T) {
	cases := []struct {
		station radioBrowserStation
		want    string
	}{
		{radioBrowserStation{Homepage: "https://station.example/", URLResolved: "http://stream.example/a"}, "https://station.example/"},
		{radioBrowserStation{URLResolved: "http://stream.example/a", URL: "http://stream.example/a.pls"}, "http://stream.example/a"},
		{radioBrowserStation{URL: "http://stream.example/a.pls"}, "http://stream.example/a.pls"},
		{radioBrowserStation{Homepage: "not a url"}, ""},
		{radioBrowserStation{}, ""},
	}
	for _, tc := range cases {
		if got := radioBrowserLink(tc.station); got != tc.want {
			t.Errorf("radioBrowserLink(%+v) = %q, want %q", tc.station, got, tc.want)
		}
	}
}

// TestRadioBrowserLive talks to the station index itself; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestRadioBrowserLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query de1.api.radio-browser.info")
	}

	eng := testRadioBrowser()
	q := &models.SearchQuery{Query: "jazz", PageNo: 1}
	req, err := eng.Request(context.Background(), q)
	if err != nil {
		t.Fatalf("radio_browser: Request: %v", err)
	}
	client := netx.NewClient(config.Outgoing{RequestTimeout: 30, MaxRequestTimeout: 30})
	resp, err := client.Do(context.Background(), req)
	if err != nil {
		t.Fatalf("radio_browser: live fetch: %v", err)
	}
	out, err := eng.Response(context.Background(), resp, q)
	if err != nil {
		t.Fatalf("radio_browser: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("radio_browser: live results = %d, want >= 3", len(out.Results))
	}
	t.Logf("radio_browser live: %d stations, first=%s %q", len(out.Results), out.Results[0].URL, out.Results[0].Title)
}
