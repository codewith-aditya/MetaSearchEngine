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

// testWikisource builds the engine through its own constructor, so the
// assertions cover the metadata the registry serves in production.
func testWikisource() *wikisource {
	return newWikisourceEngine(config.EngineConfig{Name: "wikisource", Engine: "wikisource"})
}

// TestWikisourceInfo pins the contract entry: key, shortcut, categories,
// paging and the language trait.
func TestWikisourceInfo(t *testing.T) {
	info := testWikisource().Info()
	if info.Key != "wikisource" || info.Shortcut != "ws" {
		t.Fatalf("wikisource: key/shortcut = %q/%q, want wikisource/ws", info.Key, info.Shortcut)
	}
	want := []string{models.CategoryGeneral, models.CategoryFiles}
	if len(info.Categories) != len(want) {
		t.Fatalf("wikisource: categories = %v, want %v", info.Categories, want)
	}
	for i, category := range want {
		if info.Categories[i] != category {
			t.Errorf("wikisource: categories = %v, want %v", info.Categories, want)
			break
		}
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("wikisource: paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}
	if !info.Language {
		t.Error("wikisource: a sublanguage wiki must advertise the language trait")
	}
}

// TestWikisourceHost pins the subdomain rule: region and script variants fall
// back to their base language, and anything that cannot be a subdomain falls
// back to English instead of producing a host that will not resolve.
func TestWikisourceHost(t *testing.T) {
	cases := map[string]string{
		"":          "en",
		"auto":      "en",
		"all":       "en",
		"en":        "en",
		"de":        "de",
		"FR":        "fr",
		"pt-BR":     "pt",
		"zh_hans":   "zh",
		"es-419":    "es",
		"be-tarask": "be",
		"simple":    "en",
		"xx1":       "en",
		"not a tag": "en",
		"de/../..":  "en",
	}
	for in, want := range cases {
		if got := wikisourceHost(in); got != want {
			t.Errorf("wikisourceHost(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestWikisourceRequest checks the action=query parameters and the
// language-aware host.
func TestWikisourceRequest(t *testing.T) {
	eng := testWikisource()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "alice in wonderland", Language: "en", PageNo: 1})
	if err != nil {
		t.Fatalf("wikisource: Request: %v", err)
	}
	if req == nil {
		t.Fatal("wikisource: Request returned nil")
	}
	if !strings.HasPrefix(req.URL, "https://en.wikisource.org/w/api.php?") {
		t.Fatalf("wikisource: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("wikisource: parse request URL: %v", err)
	}
	query := u.Query()
	want := map[string]string{
		"action":        "query",
		"format":        "json",
		"formatversion": "2",
		"generator":     "search",
		"gsrsearch":     "alice in wonderland",
		"gsrlimit":      "10",
		"gsroffset":     "0",
		"prop":          "extracts|pageimages|info|description",
		"inprop":        "url",
		"exintro":       "1",
		"explaintext":   "1",
		"exchars":       "300",
		"piprop":        "thumbnail",
		"pithumbsize":   "300",
		"redirects":     "1",
	}
	for key, expected := range want {
		if got := query.Get(key); got != expected {
			t.Errorf("wikisource: %s = %q, want %q", key, got, expected)
		}
	}
	if ua := req.Header.Get("User-Agent"); !strings.HasPrefix(ua, "metasucherengine/0.1 (metasearch)") {
		t.Errorf("wikisource: user agent = %q, want the descriptive metasucherengine agent", ua)
	}

	// The query language picks the wiki.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "faust", Language: "de"})
	if err != nil {
		t.Fatalf("wikisource: Request :de: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://de.wikisource.org/w/api.php?") {
		t.Errorf("wikisource: :de endpoint = %q, want de.wikisource.org", req.URL)
	}

	// Page 2 asks for the next slice of the same search.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "faust", Language: "de", PageNo: 2})
	if err != nil {
		t.Fatalf("wikisource: Request page 2: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("wikisource: parse page 2 URL: %v", err)
	}
	if got := u.Query().Get("gsroffset"); got != "10" {
		t.Errorf("wikisource: page 2 gsroffset = %q, want 10", got)
	}

	// A pinned language in the settings beats the query language. Both carriers
	// are honoured: the typed field and the Extra map.
	pinned := newWikisourceEngine(config.EngineConfig{Name: "wikisource", Engine: "wikisource", Language: "fr"})
	req, err = pinned.Request(context.Background(), &models.SearchQuery{Query: "faust", Language: "de"})
	if err != nil {
		t.Fatalf("wikisource: Request pinned: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://fr.wikisource.org/w/api.php?") {
		t.Errorf("wikisource: pinned endpoint = %q, want fr.wikisource.org", req.URL)
	}
	pinned = newWikisourceEngine(config.EngineConfig{
		Name:   "wikisource",
		Engine: "wikisource",
		Extra:  map[string]any{"language": "it"},
	})
	req, err = pinned.Request(context.Background(), &models.SearchQuery{Query: "faust", Language: "de"})
	if err != nil {
		t.Fatalf("wikisource: Request pinned via Extra: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://it.wikisource.org/w/api.php?") {
		t.Errorf("wikisource: Extra pinned endpoint = %q, want it.wikisource.org", req.URL)
	}
}

// wikisourceFixture parses the saved answer of
//
//	https://en.wikisource.org/w/api.php?action=query&format=json&formatversion=2
//	  &generator=search&gsrsearch=alice in wonderland&gsrlimit=10
//	  &prop=extracts|pageimages|info|description&inprop=url&exintro=1
//	  &explaintext=1&exchars=300&piprop=thumbnail&pithumbsize=300&redirects=1
//
// (saved 2026-12-27, ten pages: three with an intro, nine with a thumbnail).
func wikisourceFixture(t *testing.T) *engine.Results {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "wikisource.json"))
	if err != nil {
		t.Fatalf("wikisource: read fixture: %v", err)
	}
	eng := testWikisource()
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://en.wikisource.org/w/api.php",
	}, &models.SearchQuery{Query: "alice in wonderland", Language: "en", PageNo: 1})
	if err != nil {
		t.Fatalf("wikisource: Response: %v", err)
	}
	return out
}

// TestWikisourceResponse parses the saved live answer: absolute URLs, a snippet
// on every hit, and the thumbnails the API offered.
func TestWikisourceResponse(t *testing.T) {
	out := wikisourceFixture(t)
	if len(out.Results) < 3 {
		t.Fatalf("wikisource: results = %d, want >= 3", len(out.Results))
	}

	thumbnails := 0
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://en.wikisource.org/wiki/") {
			t.Errorf("result %d: url %q is not an absolute Wikisource page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d: empty content", i)
		}
		if !utf8.ValidString(res.Content) {
			t.Errorf("result %d: content is not valid UTF-8", i)
		}
		if n := utf8.RuneCountInString(res.Content); n > wikisourceSnippetChars+1 {
			t.Errorf("result %d: content is %d runes, want <= %d", i, n, wikisourceSnippetChars+1)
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
		if res.Engine != "wikisource" {
			t.Errorf("result %d: engine = %q, want wikisource", i, res.Engine)
		}
	}
	if thumbnails == 0 {
		t.Error("wikisource: no result kept the thumbnail the API sent")
	}

	first := out.Results[0]
	if first.Title != "Alice in Wonderland" {
		t.Errorf("first result title = %q, want Alice in Wonderland", first.Title)
	}
	if !strings.Contains(first.Content, "Alice's Adventures in Wonderland") {
		t.Errorf("first result content = %q, want the intro extract", first.Content)
	}

	// A page whose intro expansion is empty falls back to the Wikibase
	// description; one with neither falls back to a label.
	byTitle := map[string]models.Result{}
	for _, res := range out.Results {
		byTitle[res.Title] = res
	}
	if got := byTitle["Alice in Wonderland (1903 film)"].Content; got != "1903 film by Cecil Hepworth, Percy Stow" {
		t.Errorf("wikisource: description fallback = %q, want the Wikibase description", got)
	}
	if got := byTitle["Alice in Wonderland in Words of One Syllable"].Content; got != "Wikisource page" {
		t.Errorf("wikisource: label fallback = %q, want \"Wikisource page\"", got)
	}
	t.Logf("wikisource: %d results, %d thumbnails, first content=%q", len(out.Results), thumbnails, first.Content)
}

// TestWikisourceSnippetFallbacks covers the chain with pages that look nothing
// like the fixture: a chapter subpage, a description-only page, a bare page.
func TestWikisourceSnippetFallbacks(t *testing.T) {
	cases := []struct {
		page wikisourcePage
		want string
	}{
		{page: wikisourcePage{Extract: "  An intro.\n", Description: "ignored"}, want: "An intro."},
		{page: wikisourcePage{Title: "Pride and Prejudice (1817)/Chapter 1"}, want: "Chapter 1 of Pride and Prejudice (1817)"},
		{page: wikisourcePage{Title: "Pride and Prejudice (1817)/Chapter 1", Description: "1813 novel by Jane Austen"}, want: "1813 novel by Jane Austen"},
		{page: wikisourcePage{Title: "Some Work"}, want: "Wikisource page"},
		{page: wikisourcePage{Title: "Trailing/", Extract: ""}, want: "Wikisource page"},
		{page: wikisourcePage{Extract: strings.Repeat("a", wikisourceSnippetChars+50)}, want: strings.Repeat("a", wikisourceSnippetChars) + "…"},
	}
	for _, tc := range cases {
		if got := wikisourceSnippet(tc.page); got != tc.want {
			t.Errorf("wikisourceSnippet(%q/%q) = %q, want %q", tc.page.Title, tc.page.Extract, got, tc.want)
		}
	}
}

// TestWikisourceResponseFallbackURL covers a hit the API returned without
// fullurl: the engine must build the canonical URL instead of dropping it. The
// path goes through net/url, which percent-encodes the parentheses of a
// disambiguation suffix; both spellings were fetched from en.wikisource.org on
// 2026-12-27 and answered 200 without a redirect.
func TestWikisourceResponseFallbackURL(t *testing.T) {
	body := []byte(`{"query":{"pages":[
		{"pageid":1,"ns":0,"title":"Pride and Prejudice (1817)/Chapter 1","index":1,"extract":"It is a truth universally acknowledged."},
		{"pageid":2,"ns":0,"title":"","index":2}
	]}}`)
	eng := testWikisource()
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://en.wikisource.org/w/api.php",
	}, &models.SearchQuery{Query: "pride", Language: "en"})
	if err != nil {
		t.Fatalf("wikisource: Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("wikisource: results = %d, want 1 (the untitled page is skipped)", len(out.Results))
	}
	if got, want := out.Results[0].URL, "https://en.wikisource.org/wiki/Pride_and_Prejudice_%281817%29/Chapter_1"; got != want {
		t.Errorf("wikisource: fallback url = %q, want %q", got, want)
	}
}

// TestWikisourceResponseError checks that an API level refusal is reported
// instead of silently producing an empty result list.
func TestWikisourceResponseError(t *testing.T) {
	body := []byte(`{"error":{"code":"cirrussearch-too-busy-error","info":"Search is currently too busy. Please try again later."}}`)
	eng := testWikisource()
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://en.wikisource.org/w/api.php",
	}, &models.SearchQuery{Query: "alice"})
	if err == nil {
		t.Fatal("wikisource: expected an error for an API error payload")
	}
	if !strings.Contains(err.Error(), "cirrussearch-too-busy-error") {
		t.Errorf("wikisource: error = %v, want the API error code", err)
	}
}

// TestWikisourceLive talks to Wikisource itself; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestWikisourceLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query en.wikisource.org")
	}

	eng := testWikisource()
	q := &models.SearchQuery{Query: "alice in wonderland", Language: "en", PageNo: 1}
	req, err := eng.Request(context.Background(), q)
	if err != nil {
		t.Fatalf("wikisource: Request: %v", err)
	}
	client := netx.NewClient(config.Outgoing{RequestTimeout: 30, MaxRequestTimeout: 30})
	resp, err := client.Do(context.Background(), req)
	if err != nil {
		t.Fatalf("wikisource: live fetch: %v", err)
	}
	out, err := eng.Response(context.Background(), resp, q)
	if err != nil {
		t.Fatalf("wikisource: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("wikisource: live results = %d, want >= 3", len(out.Results))
	}
	t.Logf("wikisource live: %d results, first=%s %q", len(out.Results), out.Results[0].URL, out.Results[0].Title)
}
