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

// testWikinews builds the engine through its own constructor, so the assertions
// cover the metadata the registry serves in production.
func testWikinews() *wikinews {
	return newWikinewsEngine(config.EngineConfig{Name: "wikinews", Engine: "wikinews"})
}

// TestWikinewsInfo pins the contract entry: key, shortcut, category, paging.
func TestWikinewsInfo(t *testing.T) {
	info := testWikinews().Info()
	if info.Key != "wikinews" || info.Shortcut != "wk" {
		t.Fatalf("wikinews: key/shortcut = %q/%q, want wikinews/wk", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryNews {
		t.Errorf("wikinews: categories = %v, want [news]", info.Categories)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("wikinews: paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}
	if info.Language {
		t.Error("wikinews: the engine is pinned to one wiki, so it must not advertise the language trait")
	}
}

// TestWikinewsHost pins the subdomain rule for a pinned settings language:
// region and script variants collapse to their base language, and anything that
// cannot be a subdomain falls back to English.
func TestWikinewsHost(t *testing.T) {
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
		if got := wikinewsHost(in); got != want {
			t.Errorf("wikinewsHost(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestWikinewsRequest checks the action=query parameters, the paging offset and
// the descriptive user agent.
func TestWikinewsRequest(t *testing.T) {
	eng := testWikinews()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "climate change", PageNo: 1})
	if err != nil {
		t.Fatalf("wikinews: Request: %v", err)
	}
	if req == nil {
		t.Fatal("wikinews: Request returned nil")
	}
	if !strings.HasPrefix(req.URL, "https://en.wikinews.org/w/api.php?") {
		t.Fatalf("wikinews: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("wikinews: parse request URL: %v", err)
	}
	query := u.Query()
	want := map[string]string{
		"action":        "query",
		"format":        "json",
		"formatversion": "2",
		"generator":     "search",
		"gsrsearch":     "climate change",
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
			t.Errorf("wikinews: %s = %q, want %q", key, got, expected)
		}
	}
	if ua := req.Header.Get("User-Agent"); !strings.HasPrefix(ua, "metasucherengine/0.1 (metasearch)") {
		t.Errorf("wikinews: user agent = %q, want the descriptive metasucherengine agent", ua)
	}

	// Page 2 asks for the next slice of the same search.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "climate change", PageNo: 2})
	if err != nil {
		t.Fatalf("wikinews: Request page 2: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("wikinews: parse page 2 URL: %v", err)
	}
	if got := u.Query().Get("gsroffset"); got != "10" {
		t.Errorf("wikinews: page 2 gsroffset = %q, want 10", got)
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "climate change", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("wikinews: Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("wikinews: Request past MaxPage = %q, want nil", req.URL)
	}

	// A pinned language in the settings points the engine at that edition.
	// Both carriers are honoured: the typed field and the Extra map.
	pinned := newWikinewsEngine(config.EngineConfig{Name: "wikinews", Engine: "wikinews", Language: "de"})
	req, err = pinned.Request(context.Background(), &models.SearchQuery{Query: "klima"})
	if err != nil {
		t.Fatalf("wikinews: Request pinned: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://de.wikinews.org/w/api.php?") {
		t.Errorf("wikinews: pinned endpoint = %q, want de.wikinews.org", req.URL)
	}
	pinned = newWikinewsEngine(config.EngineConfig{
		Name:   "wikinews",
		Engine: "wikinews",
		Extra:  map[string]any{"language": "fr"},
	})
	req, err = pinned.Request(context.Background(), &models.SearchQuery{Query: "climat"})
	if err != nil {
		t.Fatalf("wikinews: Request pinned via Extra: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://fr.wikinews.org/w/api.php?") {
		t.Errorf("wikinews: Extra pinned endpoint = %q, want fr.wikinews.org", req.URL)
	}
}

// wikinewsFixture parses the saved answer of
//
//	https://en.wikinews.org/w/api.php?action=query&format=json&formatversion=2
//	  &generator=search&gsrsearch=climate change&gsrlimit=10
//	  &prop=extracts|pageimages|info|description&inprop=url&exintro=1
//	  &explaintext=1&exchars=320&piprop=thumbnail&pithumbsize=300&redirects=1
//
// (saved 2026-12-27, ten articles, all with an intro, seven with a lead image).
func wikinewsFixture(t *testing.T) *engine.Results {
	t.Helper()
	eng := testWikinews()
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       registryFixture(t, "wikinews.json"),
		URL:        "https://en.wikinews.org/w/api.php",
	}, &models.SearchQuery{Query: "climate change", PageNo: 1})
	if err != nil {
		t.Fatalf("wikinews: Response: %v", err)
	}
	return out
}

// TestWikinewsResponse parses the saved live answer: absolute URLs, a snippet on
// every hit, the dateline lifted into PublishedDate and the lead images.
func TestWikinewsResponse(t *testing.T) {
	out := wikinewsFixture(t)
	if len(out.Results) != 10 {
		t.Fatalf("wikinews: results = %d, want the 10 hits of the fixture", len(out.Results))
	}

	thumbnails := 0
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://en.wikinews.org/wiki/") {
			t.Errorf("result %d: url %q is not an absolute Wikinews page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d: empty content", i)
		}
		if !utf8.ValidString(res.Content) {
			t.Errorf("result %d: content is not valid UTF-8", i)
		}
		if n := utf8.RuneCountInString(res.Content); n > wikinewsSnippetChars {
			t.Errorf("result %d: content is %d runes, want <= %d", i, n, wikinewsSnippetChars)
		}
		if res.Content == "Wikinews article" {
			t.Errorf("result %d: the intro was dropped for the bare label", i)
		}
		if wikinewsWeekdayPrefix(res.Content) {
			t.Errorf("result %d: content still starts with the dateline: %q", i, res.Content)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d (%s): the dateline was not parsed into PublishedDate", i, res.Title)
		}
		if res.ThumbnailSrc != "" {
			thumbnails++
			if !strings.HasPrefix(res.ThumbnailSrc, "https://") {
				t.Errorf("result %d: thumbnail_src %q is not absolute", i, res.ThumbnailSrc)
			}
			if strings.Contains(res.ThumbnailSrc, "utm_") {
				t.Errorf("result %d: thumbnail_src still carries utm parameters: %q", i, res.ThumbnailSrc)
			}
		}
		if res.Engine != "wikinews" {
			t.Errorf("result %d: engine = %q, want wikinews", i, res.Engine)
		}
	}
	if thumbnails != 7 {
		t.Errorf("wikinews: %d results kept a lead image, want the 7 the API sent", thumbnails)
	}

	first := out.Results[0]
	if first.Title != "Climate change threatens world's poorest says Oxfam" {
		t.Errorf("first title = %q", first.Title)
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2007-12-04" {
		t.Errorf("first published date = %q, want 2007-12-04", got)
	}
	if !strings.Contains(first.Content, "Oxfam") {
		t.Errorf("first content = %q, want the article intro", first.Content)
	}
	t.Logf("wikinews: %d results, %d images, first=%q (%s)", len(out.Results), thumbnails, first.Content, first.PublishedDate.Format("2006-01-02"))
}

// TestWikinewsIntro covers the dateline split with the shapes the API returns.
func TestWikinewsIntro(t *testing.T) {
	cases := []struct {
		extract  string
		wantBody string
		wantDate string
	}{
		{"Thursday, July 28, 2005\n \nThe United States, China.", "The United States, China.", "2005-07-28"},
		{"Monday, December 3, 2007\n \n\nRepresentatives gathered.", "Representatives gathered.", "2007-12-03"},
		{"Saturday, November 4, 2006\n \nThe Stern Review.", "The Stern Review.", "2006-11-04"},
		// A short dateline, as imported stories carry it.
		{"July 28, 2005\nBody text.", "Body text.", "2005-07-28"},
		// Not a dateline: the intro is returned unchanged, with no date.
		{"The city council voted on Tuesday.", "The city council voted on Tuesday.", ""},
		{"Thursday, July 28, 2005", "", "2005-07-28"},
		{"", "", ""},
	}
	for _, tc := range cases {
		body, date := wikinewsIntro(tc.extract)
		if body != tc.wantBody {
			t.Errorf("wikinewsIntro(%q) body = %q, want %q", tc.extract, body, tc.wantBody)
		}
		switch {
		case tc.wantDate == "" && date != nil:
			t.Errorf("wikinewsIntro(%q) date = %s, want nil", tc.extract, date)
		case tc.wantDate != "" && date == nil:
			t.Errorf("wikinewsIntro(%q) date = nil, want %s", tc.extract, tc.wantDate)
		case tc.wantDate != "":
			if got := date.Format("2006-01-02"); got != tc.wantDate {
				t.Errorf("wikinewsIntro(%q) date = %s, want %s", tc.extract, got, tc.wantDate)
			}
		}
	}
}

// TestWikinewsSnippetFallbacks covers the chain with pages that look nothing
// like the fixture: a description-only page, a bare page and a long intro.
func TestWikinewsSnippetFallbacks(t *testing.T) {
	long := strings.Repeat("a", wikinewsSnippetChars+50)
	cases := []struct {
		page     wikinewsPage
		want     string
		wantDate bool
	}{
		{page: wikinewsPage{Extract: "Saturday, November 4, 2006\n \nThe Stern Review."}, want: "The Stern Review.", wantDate: true},
		{page: wikinewsPage{Description: "Wikinews article"}, want: "Wikinews article"},
		{page: wikinewsPage{Title: "Some story"}, want: "Wikinews article"},
		{page: wikinewsPage{Extract: "Saturday, November 4, 2006\n \n" + long}, want: strings.Repeat("a", wikinewsSnippetChars-1) + "…", wantDate: true},
	}
	for _, tc := range cases {
		content, date := wikinewsSnippet(tc.page)
		if content != tc.want {
			t.Errorf("wikinewsSnippet(%q/%q) = %q, want %q", tc.page.Title, tc.page.Extract, content, tc.want)
		}
		if (date != nil) != tc.wantDate {
			t.Errorf("wikinewsSnippet(%q) date = %v, want presence %v", tc.page.Title, date, tc.wantDate)
		}
	}
	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	if n := utf8.RuneCountInString(wikinewsClip(long, wikinewsSnippetChars)); n != wikinewsSnippetChars {
		t.Errorf("wikinewsClip = %d runes, want %d", n, wikinewsSnippetChars)
	}
	if got := wikinewsClip("short", wikinewsSnippetChars); got != "short" {
		t.Errorf("wikinewsClip kept %q, want %q", got, "short")
	}
}

// TestWikinewsResponseFallbackURL covers a hit the API returned without
// fullurl: the engine must build the canonical URL instead of dropping it.
func TestWikinewsResponseFallbackURL(t *testing.T) {
	body := []byte(`{"query":{"pages":[
		{"pageid":1,"ns":0,"title":"Some story","index":1,"extract":"Saturday, November 4, 2006\n \nThe Stern Review."},
		{"pageid":2,"ns":0,"title":"","index":2}
	]}}`)
	eng := testWikinews()
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://en.wikinews.org/w/api.php",
	}, &models.SearchQuery{Query: "stern"})
	if err != nil {
		t.Fatalf("wikinews: Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("wikinews: results = %d, want 1 (the untitled page is skipped)", len(out.Results))
	}
	if got, want := out.Results[0].URL, "https://en.wikinews.org/wiki/Some_story"; got != want {
		t.Errorf("wikinews: fallback url = %q, want %q", got, want)
	}
}

// TestWikinewsResponseError checks that an API level refusal is reported instead
// of silently producing an empty result list.
func TestWikinewsResponseError(t *testing.T) {
	body := []byte(`{"error":{"code":"cirrussearch-too-busy-error","info":"Search is currently too busy. Please try again later."}}`)
	eng := testWikinews()
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://en.wikinews.org/w/api.php",
	}, &models.SearchQuery{Query: "climate"})
	if err == nil {
		t.Fatal("wikinews: expected an error for an API error payload")
	}
	if !strings.Contains(err.Error(), "cirrussearch-too-busy-error") {
		t.Errorf("wikinews: error = %v, want the API error code", err)
	}
}

// wikinewsWeekdayPrefix reports whether a snippet still starts with a dateline,
// which would mean the split failed.
func wikinewsWeekdayPrefix(s string) bool {
	for _, day := range []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"} {
		if strings.HasPrefix(s, day+", ") {
			return true
		}
	}
	return false
}

// TestWikinewsLive talks to en.wikinews.org itself; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestWikinewsLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query en.wikinews.org")
	}

	eng := testWikinews()
	q := &models.SearchQuery{Query: "climate change", PageNo: 1}
	req, err := eng.Request(context.Background(), q)
	if err != nil {
		t.Fatalf("wikinews: Request: %v", err)
	}
	client := netx.NewClient(config.Outgoing{RequestTimeout: 30, MaxRequestTimeout: 30})
	resp, err := client.Do(context.Background(), req)
	if err != nil {
		t.Fatalf("wikinews: live fetch: %v", err)
	}
	out, err := eng.Response(context.Background(), resp, q)
	if err != nil {
		t.Fatalf("wikinews: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("wikinews: live results = %d, want >= 3", len(out.Results))
	}
	t.Logf("wikinews live: %d results, first=%s %q", len(out.Results), out.Results[0].URL, out.Results[0].Title)
}
