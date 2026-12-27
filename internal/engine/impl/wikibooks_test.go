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

// testWikibooks builds the engine through its own constructor, so the
// assertions cover the metadata the registry serves in production.
func testWikibooks() *wikibooks {
	return newWikibooksEngine(config.EngineConfig{Name: "wikibooks", Engine: "wikibooks"})
}

// TestWikibooksInfo pins the contract entry and proves init() registered the
// key.
func TestWikibooksInfo(t *testing.T) {
	if _, err := engine.New(config.EngineConfig{Name: "wikibooks", Engine: "wikibooks"}); err != nil {
		t.Fatalf("engine.New(wikibooks): %v", err)
	}

	info := testWikibooks().Info()
	if info.Key != "wikibooks" || info.Shortcut != "wb" {
		t.Fatalf("wikibooks: key/shortcut = %q/%q, want wikibooks/wb", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryGeneral {
		t.Errorf("wikibooks: categories = %v, want [%s]", info.Categories, models.CategoryGeneral)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("wikibooks: paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}
	if !info.Language {
		t.Error("wikibooks: a sublanguage wiki must advertise the language trait")
	}
}

// TestWikibooksHost pins the subdomain rule: region and script variants fall
// back to their base language, and anything that cannot be a subdomain falls
// back to English instead of producing a host that will not resolve.
func TestWikibooksHost(t *testing.T) {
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
		if got := wikibooksHost(in); got != want {
			t.Errorf("wikibooksHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWikibooksRequest(t *testing.T) {
	eng := testWikibooks()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "python", Language: "de", PageNo: 2})
	if err != nil {
		t.Fatalf("wikibooks: Request: %v", err)
	}
	if req == nil {
		t.Fatal("wikibooks: Request returned nil")
	}
	if req.Method != "GET" {
		t.Errorf("wikibooks: method = %q, want GET", req.Method)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("wikibooks: parse request url: %v", err)
	}
	if got, want := u.Host, "de.wikibooks.org"; got != want {
		t.Errorf("wikibooks: host = %q, want %q", got, want)
	}
	if got, want := u.Path, "/w/api.php"; got != want {
		t.Errorf("wikibooks: path = %q, want %q", got, want)
	}
	for key, want := range map[string]string{
		"action":        "query",
		"format":        "json",
		"formatversion": "2",
		"generator":     "search",
		"gsrsearch":     "python",
		"gsrlimit":      "10",
		"gsroffset":     "10", // page 2 starts at the eleventh hit
		"prop":          "extracts|pageimages|info|description",
		"inprop":        "url",
		"exintro":       "1",
		"explaintext":   "1",
		"exchars":       "300",
		"piprop":        "thumbnail",
		"pithumbsize":   "300",
		"redirects":     "1",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("wikibooks: %s = %q, want %q", key, got, want)
		}
	}
	// Wikimedia refuses the rotating browser agents with 429, so the engine
	// sends a descriptive one.
	if ua := req.Header.Get("User-Agent"); !strings.Contains(ua, "metasucherengine") {
		t.Errorf("wikibooks: User-Agent = %q, want the identifying agent", ua)
	}

	// A pinned settings language wins over the query language.
	pinned := newWikibooksEngine(config.EngineConfig{Name: "wikibooks", Engine: "wikibooks", Language: "fr"})
	req, err = pinned.Request(context.Background(), &models.SearchQuery{Query: "python", Language: "de"})
	if err != nil {
		t.Fatalf("wikibooks: Request with pinned language: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("wikibooks: parse pinned url: %v", err)
	}
	if got, want := u.Host, "fr.wikibooks.org"; got != want {
		t.Errorf("wikibooks: pinned host = %q, want %q", got, want)
	}
}

// TestWikibooksResponse runs the saved live answer for "python" through the
// parser and asserts the invariants every engine owes the orchestrator.
func TestWikibooksResponse(t *testing.T) {
	eng := testWikibooks()
	resp := &netx.Response{
		StatusCode: 200,
		URL:        "https://en.wikibooks.org/w/api.php",
		Body:       registryFixture(t, "wikibooks.json"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "python", Language: "en"})
	if err != nil {
		t.Fatalf("wikibooks: Response: %v", err)
	}
	// The fixture answered ten hits; four are chapters without an extract and
	// without a description, which the parser drops instead of showing bare.
	if len(out.Results) != 6 {
		t.Fatalf("wikibooks: results = %d, want 6 (4 of the 10 hits have no snippet)", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("wikibooks: result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("wikibooks: result %d: url %q is not absolute", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("wikibooks: result %d (%s): empty snippet", i, res.URL)
		}
		if n := utf8.RuneCountInString(res.Content); n > wikibooksSnippetRunes {
			t.Errorf("wikibooks: result %d snippet is %d runes, cap is %d", i, n, wikibooksSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("wikibooks: result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	// The generator does not promise an order: the parser sorts on index.
	first := out.Results[0]
	if first.Title != "Python Programming" {
		t.Errorf("wikibooks: first title = %q, want Python Programming", first.Title)
	}
	if want := "https://en.wikibooks.org/wiki/Python_Programming"; first.URL != want {
		t.Errorf("wikibooks: first url = %q, want %q", first.URL, want)
	}
	if !strings.HasPrefix(first.Content, "This book describes Python") {
		t.Errorf("wikibooks: first content = %q, want the book intro", first.Content)
	}
}

// TestWikibooksResponseDescription covers the description fallback and the
// thumbnail cleaning: a tutorial page whose intro is a navbox has no extract,
// so its Wikibase one-liner is the snippet, and the lead image keeps its utm_*
// parameters away from the UI.
func TestWikibooksResponseDescription(t *testing.T) {
	eng := testWikibooks()
	resp := &netx.Response{StatusCode: 200, URL: "https://en.wikibooks.org/w/api.php", Body: registryFixture(t, "wikibooks.json")}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "python", Language: "en"})
	if err != nil {
		t.Fatalf("wikibooks: Response: %v", err)
	}

	var found bool
	for _, res := range out.Results {
		if res.Title != "Non-Programmer's Tutorial for Python 3" {
			continue
		}
		found = true
		if got, want := res.Content, "a wikibook tutorial of Python 3"; got != want {
			t.Errorf("wikibooks: description snippet = %q, want %q", got, want)
		}
		if want := "https://en.wikibooks.org/wiki/Non-Programmer%27s_Tutorial_for_Python_3"; res.URL != want {
			t.Errorf("wikibooks: url = %q, want %q", res.URL, want)
		}
		if res.ThumbnailSrc == "" || res.ImgSrc == "" {
			t.Errorf("wikibooks: pageimages thumbnail missing for %s", res.URL)
		}
		if strings.Contains(res.ThumbnailSrc, "utm_") {
			t.Errorf("wikibooks: thumbnail = %q, want the tracking parameters stripped", res.ThumbnailSrc)
		}
	}
	if !found {
		t.Fatal("wikibooks: the description-backed hit is missing")
	}
}

// TestWikibooksResponseFallbackURL covers a hit the API returned without
// fullurl: the engine must build the canonical URL instead of dropping it.
func TestWikibooksResponseFallbackURL(t *testing.T) {
	body := []byte(`{"query":{"pages":[
		{"pageid":1,"ns":0,"title":"Cookbook: Bread","index":1,"extract":"Bread is baked."},
		{"pageid":2,"ns":0,"title":"","index":2,"extract":"No title, no result."}
	]}}`)
	eng := testWikibooks()
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://en.wikibooks.org/w/api.php",
	}, &models.SearchQuery{Query: "bread", Language: "en"})
	if err != nil {
		t.Fatalf("wikibooks: Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("wikibooks: results = %d, want 1 (the untitled page is skipped)", len(out.Results))
	}
	if got, want := out.Results[0].URL, "https://en.wikibooks.org/wiki/Cookbook:_Bread"; got != want {
		t.Errorf("wikibooks: fallback url = %q, want %q", got, want)
	}
}

// TestWikibooksResponseError checks that an API level refusal is reported
// instead of silently producing an empty result list.
func TestWikibooksResponseError(t *testing.T) {
	body := []byte(`{"error":{"code":"cirrussearch-too-busy-error","info":"Search is currently too busy. Please try again later."}}`)
	eng := testWikibooks()
	_, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body, URL: "https://en.wikibooks.org/w/api.php"}, &models.SearchQuery{Query: "python"})
	if err == nil {
		t.Fatal("wikibooks: expected an error for an API error payload")
	}
	if !strings.Contains(err.Error(), "cirrussearch-too-busy-error") {
		t.Errorf("wikibooks: error = %v, want the API error code", err)
	}
}

// TestWikibooksClip pins the rune budget: the ellipsis is inside it.
func TestWikibooksClip(t *testing.T) {
	if got := wikibooksClip(strings.Repeat("a", wikibooksSnippetRunes*2)); utf8.RuneCountInString(got) != wikibooksSnippetRunes {
		t.Errorf("wikibooks: clipped to %d runes, want %d", utf8.RuneCountInString(got), wikibooksSnippetRunes)
	}
	if got := wikibooksClip("  short text  "); got != "short text" {
		t.Errorf("wikibooks: clip = %q, want the whitespace normalised", got)
	}
}

// TestWikibooksLive talks to Wikibooks itself; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestWikibooksLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query en.wikibooks.org")
	}

	eng := testWikibooks()
	for _, query := range []string{"python", "cookbook"} {
		q := &models.SearchQuery{Query: query, Language: "en", PageNo: 1}
		req, err := eng.Request(context.Background(), q)
		if err != nil {
			t.Fatalf("wikibooks: Request(%q): %v", query, err)
		}
		client := netx.NewClient(config.Outgoing{RequestTimeout: 30, MaxRequestTimeout: 30})
		resp, err := client.Do(context.Background(), req)
		if err != nil {
			t.Fatalf("wikibooks: live fetch %q: %v", query, err)
		}
		out, err := eng.Response(context.Background(), resp, q)
		if err != nil {
			t.Fatalf("wikibooks: Response(%q): %v", query, err)
		}
		if len(out.Results) < 3 {
			t.Fatalf("wikibooks: live results for %q = %d, want >= 3", query, len(out.Results))
		}
		t.Logf("wikibooks live %q: %d results, first=%s %q", query, len(out.Results), out.Results[0].URL, out.Results[0].Title)
	}
}
