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

// testWikiversity builds the engine through its own constructor, so the
// assertions cover the metadata the registry serves in production.
func testWikiversity() *wikiversity {
	return newWikiversityEngine(config.EngineConfig{Name: "wikiversity", Engine: "wikiversity"})
}

// TestWikiversityInfo pins the contract entry: key, shortcut, category, paging.
func TestWikiversityInfo(t *testing.T) {
	info := testWikiversity().Info()
	if info.Key != "wikiversity" || info.Shortcut != "wv" {
		t.Fatalf("wikiversity: key/shortcut = %q/%q, want wikiversity/wv", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryGeneral {
		t.Errorf("wikiversity: categories = %v, want [general]", info.Categories)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("wikiversity: paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}
	if info.Language {
		t.Error("wikiversity: the engine is pinned to one wiki, so it must not advertise the language trait")
	}
}

// TestWikiversityHost pins the subdomain rule for a pinned settings language:
// region and script variants collapse to their base language, and anything that
// cannot be a subdomain falls back to English.
func TestWikiversityHost(t *testing.T) {
	cases := map[string]string{
		"":          "en",
		"en":        "en",
		"de":        "de",
		"FR":        "fr",
		"pt-BR":     "pt",
		"zh_hans":   "zh",
		"xx1":       "en",
		"not a tag": "en",
		"de/../..":  "en",
	}
	for in, want := range cases {
		if got := wikiversityHost(in); got != want {
			t.Errorf("wikiversityHost(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestWikiversityRequest checks the action=query parameters, the paging offset
// and the descriptive user agent.
func TestWikiversityRequest(t *testing.T) {
	eng := testWikiversity()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "machine learning", PageNo: 1})
	if err != nil {
		t.Fatalf("wikiversity: Request: %v", err)
	}
	if req == nil {
		t.Fatal("wikiversity: Request returned nil")
	}
	if !strings.HasPrefix(req.URL, "https://en.wikiversity.org/w/api.php?") {
		t.Fatalf("wikiversity: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("wikiversity: parse request URL: %v", err)
	}
	query := u.Query()
	want := map[string]string{
		"action":        "query",
		"format":        "json",
		"formatversion": "2",
		"generator":     "search",
		"gsrsearch":     "machine learning",
		"gsrlimit":      "10",
		"gsroffset":     "0",
		"prop":          "extracts|pageimages|info|description",
		"inprop":        "url",
		"exintro":       "1",
		"explaintext":   "1",
		"exchars":       "320",
		"piprop":        "thumbnail",
		"pithumbsize":   "300",
		"redirects":     "1",
	}
	for key, expected := range want {
		if got := query.Get(key); got != expected {
			t.Errorf("wikiversity: %s = %q, want %q", key, got, expected)
		}
	}
	if ua := req.Header.Get("User-Agent"); !strings.HasPrefix(ua, "metasucherengine/0.1 (metasearch)") {
		t.Errorf("wikiversity: user agent = %q, want the descriptive metasucherengine agent", ua)
	}

	// Page 3 asks for the third slice of the same search.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "machine learning", PageNo: 3})
	if err != nil {
		t.Fatalf("wikiversity: Request page 3: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("wikiversity: parse page 3 URL: %v", err)
	}
	if got := u.Query().Get("gsroffset"); got != "20" {
		t.Errorf("wikiversity: page 3 gsroffset = %q, want 20", got)
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "machine learning", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("wikiversity: Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("wikiversity: Request past MaxPage = %q, want nil", req.URL)
	}

	// A pinned language in the settings points the engine at that edition.
	pinned := newWikiversityEngine(config.EngineConfig{Name: "wikiversity", Engine: "wikiversity", Language: "de"})
	req, err = pinned.Request(context.Background(), &models.SearchQuery{Query: "lernen"})
	if err != nil {
		t.Fatalf("wikiversity: Request pinned: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://de.wikiversity.org/w/api.php?") {
		t.Errorf("wikiversity: pinned endpoint = %q, want de.wikiversity.org", req.URL)
	}
}

// wikiversityFixture parses the saved answer of
//
//	https://en.wikiversity.org/w/api.php?action=query&format=json&formatversion=2
//	  &generator=search&gsrsearch=machine learning&gsrlimit=10
//	  &prop=extracts|pageimages|info|description&inprop=url&exintro=1
//	  &explaintext=1&exchars=320&piprop=thumbnail&pithumbsize=300&redirects=1
//
// (saved 2026-12-27, ten pages: six with an intro, one with a Wikibase
// description, two with a thumbnail).
func wikiversityFixture(t *testing.T) *engine.Results {
	t.Helper()
	eng := testWikiversity()
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       registryFixture(t, "wikiversity.json"),
		URL:        "https://en.wikiversity.org/w/api.php",
	}, &models.SearchQuery{Query: "machine learning", PageNo: 1})
	if err != nil {
		t.Fatalf("wikiversity: Response: %v", err)
	}
	return out
}

// TestWikiversityResponse parses the saved live answer: absolute URLs, a snippet
// on every hit, and the title-path fallback for pages whose intro is empty.
func TestWikiversityResponse(t *testing.T) {
	out := wikiversityFixture(t)
	if len(out.Results) != 10 {
		t.Fatalf("wikiversity: results = %d, want the 10 hits of the fixture", len(out.Results))
	}

	thumbnails := 0
	byTitle := map[string]models.Result{}
	for i, res := range out.Results {
		byTitle[res.Title] = res
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://en.wikiversity.org/wiki/") {
			t.Errorf("result %d: url %q is not an absolute Wikiversity page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d: empty content", i)
		}
		if !utf8.ValidString(res.Content) {
			t.Errorf("result %d: content is not valid UTF-8", i)
		}
		if n := utf8.RuneCountInString(res.Content); n > wikiversitySnippetChars {
			t.Errorf("result %d: content is %d runes, want <= %d", i, n, wikiversitySnippetChars)
		}
		if res.ThumbnailSrc != "" {
			thumbnails++
			if !strings.HasPrefix(res.ThumbnailSrc, "https://") {
				t.Errorf("result %d: thumbnail_src %q is not absolute", i, res.ThumbnailSrc)
			}
		}
		if res.Engine != "wikiversity" {
			t.Errorf("result %d: engine = %q, want wikiversity", i, res.Engine)
		}
	}
	if thumbnails != 2 {
		t.Errorf("wikiversity: %d results kept a thumbnail, want the 2 the API sent", thumbnails)
	}

	top, ok := byTitle["Machine learning"]
	if !ok {
		t.Fatal("wikiversity: the top hit Machine learning is missing")
	}
	if !strings.Contains(top.Content, "scientific discipline") {
		t.Errorf("wikiversity: top content = %q, want the intro extract", top.Content)
	}

	// A course subpage whose intro and description are empty falls back to a
	// line built from the title path, not to a bare label.
	if got, want := byTitle["Open Machine Learning/Motion Capturing"].Content, "Motion Capturing, part of Open Machine Learning"; got != want {
		t.Errorf("wikiversity: subpage fallback = %q, want %q", got, want)
	}
	// A page that is neither a subpage nor described keeps the label.
	if got, want := byTitle["Open Machine Learning"].Content, "Wikiversity page"; got != want {
		t.Errorf("wikiversity: label fallback = %q, want %q", got, want)
	}
	t.Logf("wikiversity: %d results, %d thumbnails, first=%q", len(out.Results), thumbnails, out.Results[0].Content)
}

// TestWikiversitySnippet covers the fallback chain with pages that look nothing
// like the fixture.
func TestWikiversitySnippet(t *testing.T) {
	long := strings.Repeat("a", wikiversitySnippetChars+50)
	cases := []struct {
		page wikiversityPage
		want string
	}{
		{page: wikiversityPage{Extract: "  An intro.\n", Description: "ignored"}, want: "An intro."},
		{page: wikiversityPage{Title: "Course/Unit", Description: "course unit"}, want: "course unit"},
		{page: wikiversityPage{Title: "Course/Unit"}, want: "Unit, part of Course"},
		// The split is at the first slash, so a deeper path keeps its tail.
		{page: wikiversityPage{Title: "A/B/C"}, want: "B/C, part of A"},
		{page: wikiversityPage{Title: "Course/"}, want: "Wikiversity page"},
		{page: wikiversityPage{Title: "Lone page"}, want: "Wikiversity page"},
		{page: wikiversityPage{Title: "Course/Unit", Extract: long}, want: strings.Repeat("a", wikiversitySnippetChars-1) + "…"},
	}
	for _, tc := range cases {
		if got := wikiversitySnippet(tc.page); got != tc.want {
			t.Errorf("wikiversitySnippet(%q/%q) = %q, want %q", tc.page.Title, tc.page.Extract, got, tc.want)
		}
	}
	if n := utf8.RuneCountInString(wikiversityClip(long, wikiversitySnippetChars)); n != wikiversitySnippetChars {
		t.Errorf("wikiversityClip = %d runes, want %d", n, wikiversitySnippetChars)
	}
}

// TestWikiversityResponseFallbackURL covers a hit the API returned without
// fullurl: the engine must build the canonical URL instead of dropping it.
func TestWikiversityResponseFallbackURL(t *testing.T) {
	body := []byte(`{"query":{"pages":[
		{"pageid":1,"ns":0,"title":"Course/Unit","index":1,"extract":"An intro."},
		{"pageid":2,"ns":0,"title":"","index":2}
	]}}`)
	eng := testWikiversity()
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://en.wikiversity.org/w/api.php",
	}, &models.SearchQuery{Query: "course"})
	if err != nil {
		t.Fatalf("wikiversity: Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("wikiversity: results = %d, want 1 (the untitled page is skipped)", len(out.Results))
	}
	if got, want := out.Results[0].URL, "https://en.wikiversity.org/wiki/Course/Unit"; got != want {
		t.Errorf("wikiversity: fallback url = %q, want %q", got, want)
	}
}

// TestWikiversityResponseError checks that an API level refusal is reported
// instead of silently producing an empty result list.
func TestWikiversityResponseError(t *testing.T) {
	body := []byte(`{"error":{"code":"cirrussearch-too-busy-error","info":"Search is currently too busy. Please try again later."}}`)
	eng := testWikiversity()
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://en.wikiversity.org/w/api.php",
	}, &models.SearchQuery{Query: "machine learning"})
	if err == nil {
		t.Fatal("wikiversity: expected an error for an API error payload")
	}
	if !strings.Contains(err.Error(), "cirrussearch-too-busy-error") {
		t.Errorf("wikiversity: error = %v, want the API error code", err)
	}
}

// TestWikiversityLive talks to en.wikiversity.org itself; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestWikiversityLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query en.wikiversity.org")
	}

	eng := testWikiversity()
	q := &models.SearchQuery{Query: "machine learning", PageNo: 1}
	req, err := eng.Request(context.Background(), q)
	if err != nil {
		t.Fatalf("wikiversity: Request: %v", err)
	}
	client := netx.NewClient(config.Outgoing{RequestTimeout: 30, MaxRequestTimeout: 30})
	resp, err := client.Do(context.Background(), req)
	if err != nil {
		t.Fatalf("wikiversity: live fetch: %v", err)
	}
	out, err := eng.Response(context.Background(), resp, q)
	if err != nil {
		t.Fatalf("wikiversity: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("wikiversity: live results = %d, want >= 3", len(out.Results))
	}
	t.Logf("wikiversity live: %d results, first=%s %q", len(out.Results), out.Results[0].URL, out.Results[0].Title)
}
