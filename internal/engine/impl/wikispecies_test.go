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

// testWikispecies builds the engine through its own constructor, so the
// assertions cover the metadata the registry serves in production.
func testWikispecies() *wikispecies {
	return newWikispeciesEngine(config.EngineConfig{Name: "wikispecies", Engine: "wikispecies"})
}

// TestWikispeciesInfo pins the contract entry and proves init() registered the
// key.
func TestWikispeciesInfo(t *testing.T) {
	if _, err := engine.New(config.EngineConfig{Name: "wikispecies", Engine: "wikispecies"}); err != nil {
		t.Fatalf("engine.New(wikispecies): %v", err)
	}

	info := testWikispecies().Info()
	if info.Key != "wikispecies" || info.Shortcut != "wsp" {
		t.Fatalf("wikispecies: key/shortcut = %q/%q, want wikispecies/wsp", info.Key, info.Shortcut)
	}
	want := []string{models.CategoryGeneral, models.CategoryScience}
	if len(info.Categories) != len(want) {
		t.Fatalf("wikispecies: categories = %v, want %v", info.Categories, want)
	}
	for i, category := range want {
		if info.Categories[i] != category {
			t.Errorf("wikispecies: categories = %v, want %v", info.Categories, want)
			break
		}
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("wikispecies: paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}
	// species.wikimedia.org is a single wiki: there is no language to offer.
	if info.Language {
		t.Error("wikispecies: language = true, want false (one wiki, no subdomains)")
	}
}

func TestWikispeciesRequest(t *testing.T) {
	eng := testWikispecies()

	// The query language must not change the host: the project has no
	// sublanguage editions.
	for _, language := range []string{"", "en", "de", "auto"} {
		req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "panthera", Language: language, PageNo: 2})
		if err != nil {
			t.Fatalf("wikispecies: Request(%q): %v", language, err)
		}
		if req == nil {
			t.Fatalf("wikispecies: Request(%q) returned nil", language)
		}
		u, err := url.Parse(req.URL)
		if err != nil {
			t.Fatalf("wikispecies: parse request url: %v", err)
		}
		if got, want := u.Host, "species.wikimedia.org"; got != want {
			t.Errorf("wikispecies: host for language %q = %q, want %q", language, got, want)
		}
		if got, want := u.Path, "/w/api.php"; got != want {
			t.Errorf("wikispecies: path = %q, want %q", got, want)
		}
		for key, want := range map[string]string{
			"action":    "query",
			"generator": "search",
			"gsrsearch": "panthera",
			"gsrlimit":  "10",
			"gsroffset": "10", // page 2 starts at the eleventh hit
			"prop":      "extracts|pageimages|info|description",
			"inprop":    "url",
			// The descriptions are what carry the snippet on a taxon page, and
			// prop=description has no other switch.
			"exchars": "300",
		} {
			if got := u.Query().Get(key); got != want {
				t.Errorf("wikispecies: %s = %q, want %q", key, got, want)
			}
		}
		if ua := req.Header.Get("User-Agent"); !strings.Contains(ua, "metasucherengine") {
			t.Errorf("wikispecies: User-Agent = %q, want the identifying agent", ua)
		}
	}
}

// TestWikispeciesResponse runs the saved live answer for "panthera" through the
// parser and asserts the invariants every engine owes the orchestrator.
func TestWikispeciesResponse(t *testing.T) {
	eng := testWikispecies()
	resp := &netx.Response{
		StatusCode: 200,
		URL:        "https://species.wikimedia.org/w/api.php",
		Body:       registryFixture(t, "wikispecies.json"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "panthera", Language: "en"})
	if err != nil {
		t.Fatalf("wikispecies: Response: %v", err)
	}
	if len(out.Results) != 10 {
		t.Fatalf("wikispecies: results = %d, want the 10 taxa of the fixture", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("wikispecies: result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("wikispecies: result %d: url %q is not absolute", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("wikispecies: result %d (%s): empty snippet", i, res.URL)
		}
		if n := utf8.RuneCountInString(res.Content); n > wikispeciesSnippetRunes {
			t.Errorf("wikispecies: result %d snippet is %d runes, cap is %d", i, n, wikispeciesSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("wikispecies: result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	// Every taxon page of the fixture has an empty extract: the snippet is the
	// Wikibase description, which is what makes the engine usable at all.
	first := out.Results[0]
	if first.Title != "Panthera" {
		t.Errorf("wikispecies: first title = %q, want Panthera", first.Title)
	}
	if want := "https://species.wikimedia.org/wiki/Panthera"; first.URL != want {
		t.Errorf("wikispecies: first url = %q, want %q", first.URL, want)
	}
	if got, want := first.Content, "genus of mammals"; got != want {
		t.Errorf("wikispecies: first content = %q, want %q", got, want)
	}
	if first.ThumbnailSrc == "" {
		t.Errorf("wikispecies: pageimages thumbnail missing for %s", first.URL)
	}
	if strings.Contains(first.ThumbnailSrc, "utm_") {
		t.Errorf("wikispecies: thumbnail = %q, want the tracking parameters stripped", first.ThumbnailSrc)
	}
}

// TestWikispeciesResponseFallbacks covers the two paths a taxon page can take:
// a page with prose has its intro used before the description, and a page with
// neither is dropped rather than shown as a bare name.
func TestWikispeciesResponseFallbacks(t *testing.T) {
	body := []byte(`{"query":{"pages":[
		{"pageid":1,"ns":0,"title":"Felis catus","index":1,"extract":"The domestic cat.","description":"species of mammal"},
		{"pageid":2,"ns":0,"title":"Felis silvestris","index":2,"extract":"  ","description":"species of mammal"},
		{"pageid":3,"ns":0,"title":"Felis ignota","index":3},
		{"pageid":4,"ns":0,"title":"","index":4,"description":"nameless"}
	]}}`)
	eng := testWikispecies()
	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body, URL: "https://species.wikimedia.org/w/api.php"}, &models.SearchQuery{Query: "felis"})
	if err != nil {
		t.Fatalf("wikispecies: Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("wikispecies: results = %d, want 2 (a page with no text and an untitled page are skipped)", len(out.Results))
	}
	if got, want := out.Results[0].Content, "The domestic cat."; got != want {
		t.Errorf("wikispecies: extract snippet = %q, want %q", got, want)
	}
	if got, want := out.Results[1].Content, "species of mammal"; got != want {
		t.Errorf("wikispecies: description snippet = %q, want %q", got, want)
	}
	// No fullurl in this payload: the canonical URL is built from the title.
	if got, want := out.Results[1].URL, "https://species.wikimedia.org/wiki/Felis_silvestris"; got != want {
		t.Errorf("wikispecies: fallback url = %q, want %q", got, want)
	}
}

// TestWikispeciesResponseError checks that an API level refusal is reported
// instead of silently producing an empty result list.
func TestWikispeciesResponseError(t *testing.T) {
	body := []byte(`{"error":{"code":"ratelimited","info":"You have exceeded your rate limit."}}`)
	eng := testWikispecies()
	_, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body, URL: "https://species.wikimedia.org/w/api.php"}, &models.SearchQuery{Query: "panthera"})
	if err == nil {
		t.Fatal("wikispecies: expected an error for an API error payload")
	}
	if !strings.Contains(err.Error(), "ratelimited") {
		t.Errorf("wikispecies: error = %v, want the API error code", err)
	}
}

// TestWikispeciesClip pins the rune budget: the ellipsis is inside it.
func TestWikispeciesClip(t *testing.T) {
	if got := wikispeciesClip(strings.Repeat("a", wikispeciesSnippetRunes*2)); utf8.RuneCountInString(got) != wikispeciesSnippetRunes {
		t.Errorf("wikispecies: clipped to %d runes, want %d", utf8.RuneCountInString(got), wikispeciesSnippetRunes)
	}
	if got := wikispeciesClip("  genus of plants "); got != "genus of plants" {
		t.Errorf("wikispecies: clip = %q, want it trimmed", got)
	}
}

// TestWikispeciesLive talks to Wikispecies itself; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestWikispeciesLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query species.wikimedia.org")
	}

	eng := testWikispecies()
	for _, query := range []string{"panthera", "ginkgo"} {
		q := &models.SearchQuery{Query: query, PageNo: 1}
		req, err := eng.Request(context.Background(), q)
		if err != nil {
			t.Fatalf("wikispecies: Request(%q): %v", query, err)
		}
		client := netx.NewClient(config.Outgoing{RequestTimeout: 30, MaxRequestTimeout: 30})
		resp, err := client.Do(context.Background(), req)
		if err != nil {
			t.Fatalf("wikispecies: live fetch %q: %v", query, err)
		}
		out, err := eng.Response(context.Background(), resp, q)
		if err != nil {
			t.Fatalf("wikispecies: Response(%q): %v", query, err)
		}
		if len(out.Results) < 3 {
			t.Fatalf("wikispecies: live results for %q = %d, want >= 3", query, len(out.Results))
		}
		t.Logf("wikispecies live %q: %d results, first=%s %q", query, len(out.Results), out.Results[0].URL, out.Results[0].Title)
	}
}
