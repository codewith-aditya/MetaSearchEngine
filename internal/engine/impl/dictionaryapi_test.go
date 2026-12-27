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

// testDictionaryapi builds the engine through its own constructor, so the
// assertions cover the metadata the registry serves in production.
func testDictionaryapi() *dictionaryapi {
	return newDictionaryapiEngine(config.EngineConfig{Name: "dictionaryapi", Engine: "dictionaryapi"})
}

// TestDictionaryapiInfo pins the contract entry and proves init() registered
// the key.
func TestDictionaryapiInfo(t *testing.T) {
	if _, err := engine.New(config.EngineConfig{Name: "dictionaryapi", Engine: "dictionaryapi"}); err != nil {
		t.Fatalf("engine.New(dictionaryapi): %v", err)
	}

	info := testDictionaryapi().Info()
	if info.Key != "dictionaryapi" || info.Shortcut != "dict" {
		t.Fatalf("dictionaryapi: key/shortcut = %q/%q, want dictionaryapi/dict", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryGeneral {
		t.Errorf("dictionaryapi: categories = %v, want [%s]", info.Categories, models.CategoryGeneral)
	}
	if info.Paging {
		t.Error("dictionaryapi: paging = true, want false (the endpoint looks a word up, it does not page)")
	}
	if info.Language {
		t.Error("dictionaryapi: language = true, want false (the endpoint only serves English)")
	}
}

func TestDictionaryapiRequest(t *testing.T) {
	eng := testDictionaryapi()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: " Ice Cream "})
	if err != nil {
		t.Fatalf("dictionaryapi: Request: %v", err)
	}
	if req == nil {
		t.Fatal("dictionaryapi: Request returned nil for a word-shaped query")
	}
	if req.Method != "GET" {
		t.Errorf("dictionaryapi: method = %q, want GET", req.Method)
	}
	// A two word headword stays one path segment, space escaped.
	if want := dictionaryapiEntriesURL + "Ice%20Cream"; req.URL != want {
		t.Errorf("dictionaryapi: url = %q, want %q", req.URL, want)
	}

	// Pages 2..N would repeat the single lookup.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "hello", PageNo: 2})
	if err != nil {
		t.Fatalf("dictionaryapi: Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("dictionaryapi: Request page 2 = %q, want nil", req.URL)
	}

	// Queries that are not a headword are skipped: the API answers 404 for them
	// and netx turns that into an engine error.
	for _, query := range []string{
		"",
		"   ",
		"golang 1.27 release notes",
		"what is the capital of France",
		"rust async runtime comparison",
		"c++",
		"日本語",
		"привет",
		strings.Repeat("long", 20),
	} {
		req, err = eng.Request(context.Background(), &models.SearchQuery{Query: query})
		if err != nil {
			t.Fatalf("dictionaryapi: Request(%q): %v", query, err)
		}
		if req != nil {
			t.Errorf("dictionaryapi: Request(%q) = %q, want nil", query, req.URL)
		}
	}

	// Apostrophes, hyphens and accented Latin letters are part of words, so
	// those still go out.
	for _, query := range []string{"don't", "mother-in-law", "café"} {
		if req, err = eng.Request(context.Background(), &models.SearchQuery{Query: query}); err != nil || req == nil {
			t.Errorf("dictionaryapi: Request(%q) = %v, %v; want a request", query, req, err)
		}
	}
}

// TestDictionaryapiResponse runs the saved live answer for "hello" through the
// parser: three parts of speech, three results, each anchored at its section.
func TestDictionaryapiResponse(t *testing.T) {
	eng := testDictionaryapi()
	resp := &netx.Response{
		StatusCode: 200,
		URL:        dictionaryapiEntriesURL + "hello",
		Body:       registryFixture(t, "dictionaryapi.json"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "hello"})
	if err != nil {
		t.Fatalf("dictionaryapi: Response: %v", err)
	}
	if len(out.Results) != 3 {
		t.Fatalf("dictionaryapi: results = %d, want the 3 parts of speech of the fixture", len(out.Results))
	}

	want := []struct{ title, link string }{
		{"hello (noun)", "https://en.wiktionary.org/wiki/hello#Noun"},
		{"hello (verb)", "https://en.wiktionary.org/wiki/hello#Verb"},
		{"hello (interjection)", "https://en.wiktionary.org/wiki/hello#Interjection"},
	}
	for i, res := range out.Results {
		if res.Title != want[i].title {
			t.Errorf("dictionaryapi: result %d title = %q, want %q", i, res.Title, want[i].title)
		}
		if res.URL != want[i].link {
			t.Errorf("dictionaryapi: result %d url = %q, want %q", i, res.URL, want[i].link)
		}
		if res.Content == "" {
			t.Errorf("dictionaryapi: result %d (%s): empty snippet", i, res.URL)
		}
		if n := utf8.RuneCountInString(res.Content); n > dictionaryapiSnippetRunes {
			t.Errorf("dictionaryapi: result %d snippet is %d runes, cap is %d", i, n, dictionaryapiSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("dictionaryapi: result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}
	if !strings.HasPrefix(out.Results[0].Content, `"Hello!" or an equivalent greeting.`) {
		t.Errorf("dictionaryapi: noun snippet = %q, want the first sense", out.Results[0].Content)
	}
}

// TestDictionaryapiResponseMerges covers the payload shape a homograph with two
// etymologies returns: "run" lists the verb twice and the senses must not turn
// into two results pointing at the same section.
func TestDictionaryapiResponseMerges(t *testing.T) {
	body := []byte(`[{"word":"run","sourceUrls":["https://en.wiktionary.org/wiki/run"],"meanings":[
		{"partOfSpeech":"verb","definitions":[{"definition":"To move swiftly."}]},
		{"partOfSpeech":"noun","definitions":[{"definition":"Act or instance of running."}]},
		{"partOfSpeech":"verb","definitions":[{"definition":"To flow."}]},
		{"partOfSpeech":"","definitions":[{"definition":""}]}
	]}]`)
	eng := testDictionaryapi()
	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "run"})
	if err != nil {
		t.Fatalf("dictionaryapi: Response(merge): %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("dictionaryapi: results = %d, want 2 (verb merged, noun, empty skipped)", len(out.Results))
	}
	if got, want := out.Results[0].Content, "To move swiftly. · To flow."; got != want {
		t.Errorf("dictionaryapi: merged verb snippet = %q, want %q", got, want)
	}
	if got, want := out.Results[1].URL, "https://en.wiktionary.org/wiki/run#Noun"; got != want {
		t.Errorf("dictionaryapi: noun url = %q, want %q", got, want)
	}
}

// TestDictionaryapiResponseFallback covers a payload without sourceUrls: the
// entry URL has to be built instead of linking nowhere.
func TestDictionaryapiResponseFallback(t *testing.T) {
	body := []byte(`[{"word":"ice cream","meanings":[{"partOfSpeech":"noun","definitions":[{"definition":"A dessert."}]}]}]`)
	eng := testDictionaryapi()
	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "ice cream"})
	if err != nil {
		t.Fatalf("dictionaryapi: Response(fallback): %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("dictionaryapi: results = %d, want 1", len(out.Results))
	}
	if got, want := out.Results[0].URL, "https://en.wiktionary.org/wiki/ice_cream#Noun"; got != want {
		t.Errorf("dictionaryapi: url = %q, want %q", got, want)
	}

	// An unknown word is a 404 from the API, which netx reports before the
	// parser runs; an empty list must still parse without inventing a result.
	out, err = eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: []byte("[]")}, &models.SearchQuery{Query: "zzzqx"})
	if err != nil {
		t.Fatalf("dictionaryapi: Response([]): %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("dictionaryapi: results for [] = %d, want 0", len(out.Results))
	}

	if _, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: []byte(`{"title":"No Definitions Found"}`)}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Error("dictionaryapi: expected a parse error for the object shaped error body")
	}
}

// TestDictionaryapiAnchor pins the section ids the links rely on.
func TestDictionaryapiAnchor(t *testing.T) {
	cases := map[string]string{
		"noun":        "Noun",
		"proper noun": "Proper_noun",
		"":            "",
	}
	for in, want := range cases {
		if got := dictionaryapiAnchor(in); got != want {
			t.Errorf("dictionaryapiAnchor(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestDictionaryapiLive talks to the API itself; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestDictionaryapiLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query api.dictionaryapi.dev")
	}

	eng := testDictionaryapi()
	for _, query := range []string{"hello", "run"} {
		q := &models.SearchQuery{Query: query, PageNo: 1}
		req, err := eng.Request(context.Background(), q)
		if err != nil {
			t.Fatalf("dictionaryapi: Request(%q): %v", query, err)
		}
		if req == nil {
			t.Fatalf("dictionaryapi: Request(%q) returned nil", query)
		}
		if _, err := url.Parse(req.URL); err != nil {
			t.Fatalf("dictionaryapi: parse url for %q: %v", query, err)
		}
		client := netx.NewClient(config.Outgoing{RequestTimeout: 30, MaxRequestTimeout: 30})
		resp, err := client.Do(context.Background(), req)
		if err != nil {
			t.Fatalf("dictionaryapi: live fetch %q: %v", query, err)
		}
		out, err := eng.Response(context.Background(), resp, q)
		if err != nil {
			t.Fatalf("dictionaryapi: Response(%q): %v", query, err)
		}
		if len(out.Results) < 3 {
			t.Fatalf("dictionaryapi: live results for %q = %d, want >= 3", query, len(out.Results))
		}
		t.Logf("dictionaryapi live %q: %d results, first=%s %q", query, len(out.Results), out.Results[0].URL, out.Results[0].Title)
	}
}

// TestDictionaryapiEntryURL covers the payload whose sourceUrls lead with a page
// that is not the headword: the senses of "run" cite /wiki/rin first.
func TestDictionaryapiEntryURL(t *testing.T) {
	entry := dictionaryapiEntry{Word: "run", SourceURLs: []string{"https://en.wiktionary.org/wiki/rin", "https://en.wiktionary.org/wiki/run"}}
	if got, want := dictionaryapiEntryURL(entry, "run"), "https://en.wiktionary.org/wiki/run"; got != want {
		t.Errorf("dictionaryapiEntryURL = %q, want the headword page %q", got, want)
	}

	// No source names the headword: the first absolute source is the fallback.
	entry = dictionaryapiEntry{Word: "ice cream", SourceURLs: []string{"https://example.org/ice", "not-a-url"}}
	if got, want := dictionaryapiEntryURL(entry, "ice cream"), "https://example.org/ice"; got != want {
		t.Errorf("dictionaryapiEntryURL = %q, want the first source %q", got, want)
	}

	// No usable source at all: the URL is derived from the word.
	entry = dictionaryapiEntry{Word: "ice cream"}
	if got, want := dictionaryapiEntryURL(entry, "ice cream"), "https://en.wiktionary.org/wiki/ice_cream"; got != want {
		t.Errorf("dictionaryapiEntryURL = %q, want the derived url %q", got, want)
	}
}
