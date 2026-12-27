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

// testWikivoyage builds the engine through its own constructor, so the
// assertions cover the metadata the registry serves in production.
func testWikivoyage() *wikivoyage {
	return newWikivoyageEngine(config.EngineConfig{Name: "wikivoyage", Engine: "wikivoyage"})
}

// TestWikivoyageInfo pins the contract entry and proves init() registered the
// key.
func TestWikivoyageInfo(t *testing.T) {
	if _, err := engine.New(config.EngineConfig{Name: "wikivoyage", Engine: "wikivoyage"}); err != nil {
		t.Fatalf("engine.New(wikivoyage): %v", err)
	}

	info := testWikivoyage().Info()
	if info.Key != "wikivoyage" || info.Shortcut != "wvoy" {
		t.Fatalf("wikivoyage: key/shortcut = %q/%q, want wikivoyage/wvoy", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryGeneral {
		t.Errorf("wikivoyage: categories = %v, want [%s]", info.Categories, models.CategoryGeneral)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("wikivoyage: paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}
	if !info.Language {
		t.Error("wikivoyage: a sublanguage wiki must advertise the language trait")
	}
}

// TestWikivoyageHost pins the subdomain rule: region and script variants fall
// back to their base language, and anything that cannot be a subdomain falls
// back to English instead of producing a host that will not resolve.
func TestWikivoyageHost(t *testing.T) {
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
		if got := wikivoyageHost(in); got != want {
			t.Errorf("wikivoyageHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWikivoyageRequest(t *testing.T) {
	eng := testWikivoyage()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "tokyo", Language: "en", PageNo: 1})
	if err != nil {
		t.Fatalf("wikivoyage: Request: %v", err)
	}
	if req == nil {
		t.Fatal("wikivoyage: Request returned nil")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("wikivoyage: parse request url: %v", err)
	}
	if got, want := u.Host, "en.wikivoyage.org"; got != want {
		t.Errorf("wikivoyage: host = %q, want %q", got, want)
	}
	for key, want := range map[string]string{
		"action":        "query",
		"generator":     "search",
		"gsrsearch":     "tokyo",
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
		"formatversion": "2",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("wikivoyage: %s = %q, want %q", key, got, want)
		}
	}
	if ua := req.Header.Get("User-Agent"); !strings.Contains(ua, "metasucherengine") {
		t.Errorf("wikivoyage: User-Agent = %q, want the identifying agent", ua)
	}

	// Page 3 starts at the twenty-first hit.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "tokyo", Language: "en", PageNo: 3})
	if err != nil {
		t.Fatalf("wikivoyage: Request page 3: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("wikivoyage: parse page 3 url: %v", err)
	}
	if got, want := u.Query().Get("gsroffset"), "20"; got != want {
		t.Errorf("wikivoyage: gsroffset = %q, want %q", got, want)
	}
}

// TestWikivoyageResponse runs the saved live answer for "tokyo" through the
// parser and asserts the invariants every engine owes the orchestrator.
func TestWikivoyageResponse(t *testing.T) {
	eng := testWikivoyage()
	resp := &netx.Response{
		StatusCode: 200,
		URL:        "https://en.wikivoyage.org/w/api.php",
		Body:       registryFixture(t, "wikivoyage.json"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "tokyo", Language: "en"})
	if err != nil {
		t.Fatalf("wikivoyage: Response: %v", err)
	}
	if len(out.Results) != 10 {
		t.Fatalf("wikivoyage: results = %d, want the 10 destinations of the fixture", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("wikivoyage: result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("wikivoyage: result %d: url %q is not absolute", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("wikivoyage: result %d (%s): empty snippet", i, res.URL)
		}
		if n := utf8.RuneCountInString(res.Content); n > wikivoyageSnippetRunes {
			t.Errorf("wikivoyage: result %d snippet is %d runes, cap is %d", i, n, wikivoyageSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("wikivoyage: result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	first := out.Results[0]
	if first.Title != "Tokyo" {
		t.Errorf("wikivoyage: first title = %q, want Tokyo", first.Title)
	}
	if want := "https://en.wikivoyage.org/wiki/Tokyo"; first.URL != want {
		t.Errorf("wikivoyage: first url = %q, want %q", first.URL, want)
	}
	if !strings.HasPrefix(first.Content, "Tokyo can be broadly divided into") {
		t.Errorf("wikivoyage: first content = %q, want the guide intro", first.Content)
	}
	// The lead image arrives without the utm_* parameters the API appends.
	if first.ThumbnailSrc == "" || first.ImgSrc == "" {
		t.Errorf("wikivoyage: pageimages thumbnail missing for %s", first.URL)
	}
	if strings.Contains(first.ThumbnailSrc, "utm_") {
		t.Errorf("wikivoyage: thumbnail = %q, want the tracking parameters stripped", first.ThumbnailSrc)
	}
	// A district subpage is a hit of its own, not a duplicate of the city.
	if got, want := out.Results[1].URL, "https://en.wikivoyage.org/wiki/Tokyo/Ueno"; got != want {
		t.Errorf("wikivoyage: second url = %q, want %q", got, want)
	}
}

// TestWikivoyageResponseError checks that an API level refusal is reported
// instead of silently producing an empty result list.
func TestWikivoyageResponseError(t *testing.T) {
	body := []byte(`{"error":{"code":"badvalue","info":"Unrecognized value for parameter \"prop\"."}}`)
	eng := testWikivoyage()
	_, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body, URL: "https://en.wikivoyage.org/w/api.php"}, &models.SearchQuery{Query: "tokyo"})
	if err == nil {
		t.Fatal("wikivoyage: expected an error for an API error payload")
	}
	if !strings.Contains(err.Error(), "badvalue") {
		t.Errorf("wikivoyage: error = %v, want the API error code", err)
	}
}

// TestWikivoyageClip pins the rune budget: the ellipsis is inside it.
func TestWikivoyageClip(t *testing.T) {
	if got := wikivoyageClip(strings.Repeat("é", wikivoyageSnippetRunes*2)); utf8.RuneCountInString(got) != wikivoyageSnippetRunes {
		t.Errorf("wikivoyage: clipped to %d runes, want %d", utf8.RuneCountInString(got), wikivoyageSnippetRunes)
	}
	if got := wikivoyageClip(" short "); got != "short" {
		t.Errorf("wikivoyage: clip = %q, want it trimmed", got)
	}
}

// TestWikivoyageLive talks to Wikivoyage itself; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestWikivoyageLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query en.wikivoyage.org")
	}

	eng := testWikivoyage()
	for _, query := range []string{"tokyo", "iceland"} {
		q := &models.SearchQuery{Query: query, Language: "en", PageNo: 1}
		req, err := eng.Request(context.Background(), q)
		if err != nil {
			t.Fatalf("wikivoyage: Request(%q): %v", query, err)
		}
		client := netx.NewClient(config.Outgoing{RequestTimeout: 30, MaxRequestTimeout: 30})
		resp, err := client.Do(context.Background(), req)
		if err != nil {
			t.Fatalf("wikivoyage: live fetch %q: %v", query, err)
		}
		out, err := eng.Response(context.Background(), resp, q)
		if err != nil {
			t.Fatalf("wikivoyage: Response(%q): %v", query, err)
		}
		if len(out.Results) < 3 {
			t.Fatalf("wikivoyage: live results for %q = %d, want >= 3", query, len(out.Results))
		}
		t.Logf("wikivoyage live %q: %d results, first=%s %q", query, len(out.Results), out.Results[0].URL, out.Results[0].Title)
	}
}
