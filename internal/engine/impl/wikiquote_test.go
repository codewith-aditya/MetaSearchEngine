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

// testWikiquote builds the engine through its own constructor, so the
// assertions cover the metadata the registry serves in production.
func testWikiquote() *wikiquote {
	return newWikiquoteEngine(config.EngineConfig{Name: "wikiquote", Engine: "wikiquote"})
}

// TestWikiquoteInfo pins the contract entry: key, shortcut, category, paging and
// the language trait.
func TestWikiquoteInfo(t *testing.T) {
	info := testWikiquote().Info()
	if info.Key != "wikiquote" || info.Shortcut != "wq" {
		t.Fatalf("wikiquote: key/shortcut = %q/%q, want wikiquote/wq", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryGeneral {
		t.Fatalf("wikiquote: categories = %v, want [general]", info.Categories)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("wikiquote: paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}
	if !info.Language {
		t.Error("wikiquote: a sublanguage wiki must advertise the language trait")
	}
}

// TestWikiquoteHost pins the subdomain rule: region and script variants fall
// back to their base language, and anything that cannot be a subdomain falls
// back to English instead of producing a host that will not resolve.
func TestWikiquoteHost(t *testing.T) {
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
		if got := wikiquoteHost(in); got != want {
			t.Errorf("wikiquoteHost(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestWikiquoteRequest checks the action=query parameters and the
// language-aware host.
func TestWikiquoteRequest(t *testing.T) {
	eng := testWikiquote()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "shakespeare", Language: "en", PageNo: 1})
	if err != nil {
		t.Fatalf("wikiquote: Request: %v", err)
	}
	if req == nil {
		t.Fatal("wikiquote: Request returned nil")
	}
	if !strings.HasPrefix(req.URL, "https://en.wikiquote.org/w/api.php?") {
		t.Fatalf("wikiquote: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("wikiquote: parse request URL: %v", err)
	}
	query := u.Query()
	want := map[string]string{
		"action":        "query",
		"format":        "json",
		"formatversion": "2",
		"generator":     "search",
		"gsrsearch":     "shakespeare",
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
			t.Errorf("wikiquote: %s = %q, want %q", key, got, expected)
		}
	}
	if ua := req.Header.Get("User-Agent"); !strings.HasPrefix(ua, "metasucherengine/0.1 (metasearch)") {
		t.Errorf("wikiquote: user agent = %q, want the descriptive metasucherengine agent", ua)
	}

	// The query language picks the wiki.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "faust", Language: "de"})
	if err != nil {
		t.Fatalf("wikiquote: Request :de: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://de.wikiquote.org/w/api.php?") {
		t.Errorf("wikiquote: :de endpoint = %q, want de.wikiquote.org", req.URL)
	}
	if got := req.Header.Get("User-Agent"); !strings.HasPrefix(got, "metasucherengine/") {
		t.Errorf("wikiquote: user agent = %q, want a descriptive metasucherengine agent", got)
	}

	// Page 2 asks for the next slice of the same search.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "faust", Language: "de", PageNo: 2})
	if err != nil {
		t.Fatalf("wikiquote: Request page 2: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("wikiquote: parse page 2 URL: %v", err)
	}
	if got := u.Query().Get("gsroffset"); got != "10" {
		t.Errorf("wikiquote: page 2 gsroffset = %q, want 10", got)
	}

	// A pinned language in the settings beats the query language.
	pinned := newWikiquoteEngine(config.EngineConfig{Name: "wikiquote", Engine: "wikiquote", Language: "fr"})
	req, err = pinned.Request(context.Background(), &models.SearchQuery{Query: "faust", Language: "de"})
	if err != nil {
		t.Fatalf("wikiquote: Request pinned: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://fr.wikiquote.org/w/api.php?") {
		t.Errorf("wikiquote: pinned endpoint = %q, want fr.wikiquote.org", req.URL)
	}
}

// wikiquoteFixture parses the saved answer of
//
//	https://en.wikiquote.org/w/api.php?action=query&format=json&formatversion=2
//	  &generator=search&gsrsearch=shakespeare&gsrlimit=10
//	  &prop=extracts|pageimages|info|description&inprop=url&exintro=1
//	  &explaintext=1&exchars=300&piprop=thumbnail&pithumbsize=300&redirects=1
//
// (saved 2026-12-27, ten pages: all with an intro, four with a thumbnail).
func wikiquoteFixture(t *testing.T) *engine.Results {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "wikiquote.json"))
	if err != nil {
		t.Fatalf("wikiquote: read fixture: %v", err)
	}
	eng := testWikiquote()
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://en.wikiquote.org/w/api.php",
	}, &models.SearchQuery{Query: "shakespeare", Language: "en", PageNo: 1})
	if err != nil {
		t.Fatalf("wikiquote: Response: %v", err)
	}
	return out
}

// TestWikiquoteResponse parses the saved live answer: absolute URLs, a snippet
// on every hit, the thumbnails the API offered and the order the search ranked.
func TestWikiquoteResponse(t *testing.T) {
	out := wikiquoteFixture(t)
	if len(out.Results) < 3 {
		t.Fatalf("wikiquote: results = %d, want >= 3", len(out.Results))
	}

	thumbnails := 0
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://en.wikiquote.org/wiki/") {
			t.Errorf("result %d: url %q is not an absolute Wikiquote page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d: empty content", i)
		}
		if !utf8.ValidString(res.Content) {
			t.Errorf("result %d: content is not valid UTF-8", i)
		}
		if n := utf8.RuneCountInString(res.Content); n > wikiquoteSnippetChars+1 {
			t.Errorf("result %d: content is %d runes, want <= %d", i, n, wikiquoteSnippetChars+1)
		}
		if res.ThumbnailSrc != "" {
			thumbnails++
			if !strings.HasPrefix(res.ThumbnailSrc, "https://") {
				t.Errorf("result %d: thumbnail_src %q is not absolute", i, res.ThumbnailSrc)
			}
			if strings.Contains(res.ThumbnailSrc, "utm_") {
				t.Errorf("result %d: thumbnail_src still carries utm parameters: %q", i, res.ThumbnailSrc)
			}
			if res.ImgSrc != res.ThumbnailSrc {
				t.Errorf("result %d: img_src %q and thumbnail_src %q differ", i, res.ImgSrc, res.ThumbnailSrc)
			}
		}
		if res.Engine != "wikiquote" {
			t.Errorf("result %d: engine = %q, want wikiquote", i, res.Engine)
		}
	}
	if thumbnails == 0 {
		t.Error("wikiquote: no result kept the thumbnail the API sent")
	}

	first := out.Results[0]
	if first.Title != "William Shakespeare" {
		t.Errorf("first result title = %q, want William Shakespeare", first.Title)
	}
	if !strings.Contains(first.Content, "English poet") {
		t.Errorf("first result content = %q, want the intro extract", first.Content)
	}
	if !strings.HasPrefix(first.ThumbnailSrc, "https://") {
		t.Errorf("first result thumbnail_src = %q, want the API thumbnail", first.ThumbnailSrc)
	}

	// The search ranking survives the generator's unordered pages map: the
	// second hit is the one the API ranked second.
	if got := out.Results[1].Title; got != "Last words in Shakespeare" {
		t.Errorf("second result title = %q, want Last words in Shakespeare", got)
	}
	t.Logf("wikiquote: %d results, %d thumbnails, first content=%q", len(out.Results), thumbnails, first.Content)
}

// TestWikiquoteSnippetFallbacks covers the chain with pages that look nothing
// like the fixture: a subpage, a description-only page, a bare page.
func TestWikiquoteSnippetFallbacks(t *testing.T) {
	cases := []struct {
		page wikiquotePage
		want string
	}{
		{page: wikiquotePage{Extract: "  An intro.\n", Description: "ignored"}, want: "An intro."},
		{page: wikiquotePage{Title: "Hamlet/Act 1"}, want: "Act 1 of Hamlet"},
		{page: wikiquotePage{Title: "Hamlet/Act 1", Description: "play by William Shakespeare"}, want: "play by William Shakespeare"},
		{page: wikiquotePage{Title: "Some Author"}, want: "Wikiquote page"},
		{page: wikiquotePage{Title: "Trailing/", Extract: ""}, want: "Wikiquote page"},
		{page: wikiquotePage{Extract: strings.Repeat("b", wikiquoteSnippetChars+50)}, want: strings.Repeat("b", wikiquoteSnippetChars) + "…"},
	}
	for _, tc := range cases {
		if got := wikiquoteSnippet(tc.page); got != tc.want {
			t.Errorf("wikiquoteSnippet(%q/%q) = %q, want %q", tc.page.Title, tc.page.Extract, got, tc.want)
		}
	}
}

// TestWikiquoteResponseFallbackURL covers a hit the API returned without
// fullurl: the engine must build the canonical URL instead of dropping it.
func TestWikiquoteResponseFallbackURL(t *testing.T) {
	body := []byte(`{"query":{"pages":[
		{"pageid":1,"ns":0,"title":"Tales from Shakespeare","index":1,"extract":"An English children's book."},
		{"pageid":2,"ns":0,"title":"","index":2}
	]}}`)
	eng := testWikiquote()
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://en.wikiquote.org/w/api.php",
	}, &models.SearchQuery{Query: "tales", Language: "en"})
	if err != nil {
		t.Fatalf("wikiquote: Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("wikiquote: results = %d, want 1 (the untitled page is skipped)", len(out.Results))
	}
	if got, want := out.Results[0].URL, "https://en.wikiquote.org/wiki/Tales_from_Shakespeare"; got != want {
		t.Errorf("wikiquote: fallback url = %q, want %q", got, want)
	}
}

// TestWikiquoteResponseError checks that an API level refusal is reported
// instead of silently producing an empty result list.
func TestWikiquoteResponseError(t *testing.T) {
	body := []byte(`{"error":{"code":"cirrussearch-too-busy-error","info":"Search is currently too busy. Please try again later."}}`)
	eng := testWikiquote()
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://en.wikiquote.org/w/api.php",
	}, &models.SearchQuery{Query: "shakespeare"})
	if err == nil {
		t.Fatal("wikiquote: expected an error for an API error payload")
	}
	if !strings.Contains(err.Error(), "cirrussearch-too-busy-error") {
		t.Errorf("wikiquote: error = %v, want the API error code", err)
	}
}

// TestWikiquoteLive talks to Wikiquote itself; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestWikiquoteLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query en.wikiquote.org")
	}

	eng := testWikiquote()
	q := &models.SearchQuery{Query: "shakespeare", Language: "en", PageNo: 1}
	req, err := eng.Request(context.Background(), q)
	if err != nil {
		t.Fatalf("wikiquote: Request: %v", err)
	}
	client := netx.NewClient(config.Outgoing{RequestTimeout: 30, MaxRequestTimeout: 30})
	resp, err := client.Do(context.Background(), req)
	if err != nil {
		t.Fatalf("wikiquote: live fetch: %v", err)
	}
	out, err := eng.Response(context.Background(), resp, q)
	if err != nil {
		t.Fatalf("wikiquote: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("wikiquote: live results = %d, want >= 3", len(out.Results))
	}
	t.Logf("wikiquote live: %d results, first=%s %q", len(out.Results), out.Results[0].URL, out.Results[0].Title)
}
