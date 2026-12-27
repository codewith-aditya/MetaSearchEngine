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

// testWiktionary builds the engine through its own constructor, so the
// assertions cover the metadata the registry serves in production.
func testWiktionary() *wiktionary {
	return newWiktionaryEngine(config.EngineConfig{Name: "wiktionary", Engine: "wiktionary"})
}

// TestWiktionaryInfo pins the contract entry and proves init() registered the
// key.
func TestWiktionaryInfo(t *testing.T) {
	if _, err := engine.New(config.EngineConfig{Name: "wiktionary", Engine: "wiktionary"}); err != nil {
		t.Fatalf("engine.New(wiktionary): %v", err)
	}

	info := testWiktionary().Info()
	if info.Key != "wiktionary" || info.Shortcut != "wikt" {
		t.Fatalf("wiktionary: key/shortcut = %q/%q, want wiktionary/wikt", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryGeneral {
		t.Errorf("wiktionary: categories = %v, want [%s]", info.Categories, models.CategoryGeneral)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("wiktionary: paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}
	if !info.Language {
		t.Error("wiktionary: a sublanguage wiki must advertise the language trait")
	}
}

// TestWiktionaryHost pins the subdomain rule: region and script variants fall
// back to their base language, and anything that cannot be a subdomain falls
// back to English instead of producing a host that will not resolve.
func TestWiktionaryHost(t *testing.T) {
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
		if got := wiktionaryHost(in); got != want {
			t.Errorf("wiktionaryHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWiktionaryRequest(t *testing.T) {
	eng := testWiktionary()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "quantum", Language: "en", PageNo: 2})
	if err != nil {
		t.Fatalf("wiktionary: Request: %v", err)
	}
	if req == nil {
		t.Fatal("wiktionary: Request returned nil")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("wiktionary: parse request url: %v", err)
	}
	if got, want := u.Host, "en.wiktionary.org"; got != want {
		t.Errorf("wiktionary: host = %q, want %q", got, want)
	}
	for key, want := range map[string]string{
		"action":        "query",
		"format":        "json",
		"formatversion": "2",
		"generator":     "search",
		"gsrsearch":     "quantum",
		"gsrlimit":      "10",
		"gsroffset":     "10", // page 2 starts at the eleventh hit
		"prop":          "revisions|info",
		"rvprop":        "content",
		"rvslots":       "main",
		"inprop":        "url",
		"redirects":     "1",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("wiktionary: %s = %q, want %q", key, got, want)
		}
	}
	// extracts are not requested: an entry has no lead paragraph to extract.
	if got := u.Query().Get("prop"); strings.Contains(got, "extracts") {
		t.Errorf("wiktionary: prop = %q, want no extracts (dictionary entries have no intro)", got)
	}
	if ua := req.Header.Get("User-Agent"); !strings.Contains(ua, "metasucherengine") {
		t.Errorf("wiktionary: User-Agent = %q, want the identifying agent", ua)
	}
}

// TestWiktionaryResponse runs the saved live answer for "quantum" through the
// parser and asserts the invariants every engine owes the orchestrator.
func TestWiktionaryResponse(t *testing.T) {
	eng := testWiktionary()
	resp := &netx.Response{
		StatusCode: 200,
		URL:        "https://en.wiktionary.org/w/api.php",
		Body:       registryFixture(t, "wiktionary.json"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "quantum", Language: "en"})
	if err != nil {
		t.Fatalf("wiktionary: Response: %v", err)
	}
	if len(out.Results) != 10 {
		t.Fatalf("wiktionary: results = %d, want the 10 entries of the fixture", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("wiktionary: result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("wiktionary: result %d: url %q is not absolute", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("wiktionary: result %d (%s): empty snippet", i, res.URL)
		}
		if n := utf8.RuneCountInString(res.Content); n > wiktionarySnippetRunes {
			t.Errorf("wiktionary: result %d snippet is %d runes, cap is %d", i, n, wiktionarySnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("wiktionary: result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
		// No wikitext may leak into the snippet.
		for _, markup := range []string{"{{", "}}", "[[", "]]", "<ref", "''"} {
			if strings.Contains(res.Content, markup) {
				t.Errorf("wiktionary: result %d content = %q, want no %q", i, res.Content, markup)
			}
		}
	}

	first := out.Results[0]
	if first.Title != "quantum" {
		t.Errorf("wiktionary: first title = %q, want quantum", first.Title)
	}
	if want := "https://en.wiktionary.org/wiki/quantum"; first.URL != want {
		t.Errorf("wiktionary: first url = %q, want %q", first.URL, want)
	}
	if got, want := first.Content, "noun: The total amount of something; quantity."; got != want {
		t.Errorf("wiktionary: first content = %q, want %q", got, want)
	}
}

// TestWiktionaryResponseTemplates covers the shape a form-of page takes: its
// only sense is a template, and the snippet must read as a sentence.
func TestWiktionaryResponseTemplates(t *testing.T) {
	eng := testWiktionary()
	resp := &netx.Response{StatusCode: 200, URL: "https://en.wiktionary.org/w/api.php", Body: registryFixture(t, "wiktionary.json")}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "quantum", Language: "en"})
	if err != nil {
		t.Fatalf("wiktionary: Response: %v", err)
	}

	var found bool
	for _, res := range out.Results {
		if res.Content != "noun: Rare spelling of quantum" {
			continue
		}
		found = true
		if res.URL == "" {
			t.Errorf("wiktionary: form-of hit %q has no url", res.Title)
		}
	}
	if !found {
		t.Errorf("wiktionary: no snippet rendered the form-of template, results: %v", wiktionaryContents(out))
	}
}

// wiktionaryContents collects the snippets so a failing assertion can print them.
func wiktionaryContents(out *engine.Results) []string {
	texts := make([]string, 0, len(out.Results))
	for _, res := range out.Results {
		texts = append(texts, res.Content)
	}
	return texts
}

// TestWiktionaryPlain pins the wikitext reduction on adversarial lines.
func TestWiktionaryPlain(t *testing.T) {
	cases := map[string]string{
		`The [[amount]] or [[quantity]] observably present.`:                                      "The amount or quantity observably present.",
		`{{lb|en|physics}} A [[branch]] of {{l|en|physics}}.`:                                     "A branch of physics.",
		`{{senseid|en|Q944}}{{lb|en|physics}} The branch of [[physics]].{{defdate|from 17th c.}}`: "The branch of physics.",
		`A greeting {{gloss|indivisible unit}} used on meeting.`:                                  "A greeting (indivisible unit) used on meeting.",
		`{{plural of|en|serendipity}}`:                                                            "Plural of serendipity",
		`{{alt form|es|cuanto||quantum}}`:                                                         "Alternative form of cuanto",
		`The fruit of a vine of {{taxlink|Synsepalum dulcificum|species}}.`:                       "The fruit of a vine of Synsepalum dulcificum.",
		`The cat.<ref name="oed">Oxford.</ref> A pet.<ref name="x"/>`:                             "The cat. A pet.",
		`Text <!-- hidden --> stays.`:                                                             "Text stays.",
		`[[w:Quantum|quantum]] and ''italics'' and '''bold'''.`:                                   "quantum and italics and bold.",
		".":                            "",
		`{{place|en|town|California}}`: "",
		``:                             "",
	}
	for in, want := range cases {
		if got := wiktionaryPlain(in); got != want {
			t.Errorf("wiktionaryPlain(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestWiktionaryFirstSense pins the section rules: the English section wins over
// one that comes first, sub-senses are not definitions, and a page without a
// sense returns nothing.
func TestWiktionaryFirstSense(t *testing.T) {
	cases := []struct {
		name     string
		wikitext string
		want     wiktionarySense
	}{
		{
			name:     "prefers English",
			wikitext: "==Dutch==\n===Noun===\n# [[quantum]]\n==English==\n===Noun===\n# The total amount.\n",
			want:     wiktionarySense{PartOfSpeech: "Noun", Definition: "The total amount."},
		},
		{
			name:     "falls back to the first section",
			wikitext: "==German==\n===Noun===\n# das Quantum\n",
			want:     wiktionarySense{PartOfSpeech: "Noun", Definition: "das Quantum"},
		},
		{
			name:     "skips sub-senses and examples",
			wikitext: "==English==\n===Verb===\n## not a definition\n#: an example\n#* a quotation\n# The real sense.\n",
			want:     wiktionarySense{PartOfSpeech: "Verb", Definition: "The real sense."},
		},
		{
			name:     "ignores deeper headings",
			wikitext: "==English==\n===Noun===\n====Derived terms====\n# not this one\n",
			want:     wiktionarySense{},
		},
		{
			name:     "empty page",
			wikitext: "",
			want:     wiktionarySense{},
		},
	}
	for _, tc := range cases {
		if got := wiktionaryFirstSense(tc.wikitext); got != tc.want {
			t.Errorf("wiktionaryFirstSense(%s) = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// TestWiktionaryResponseError checks that an API level refusal is reported
// instead of silently producing an empty result list.
func TestWiktionaryResponseError(t *testing.T) {
	body := []byte(`{"error":{"code":"cirrussearch-too-busy-error","info":"Search is currently too busy."}}`)
	eng := testWiktionary()
	_, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body, URL: "https://en.wiktionary.org/w/api.php"}, &models.SearchQuery{Query: "quantum"})
	if err == nil {
		t.Fatal("wiktionary: expected an error for an API error payload")
	}
	if !strings.Contains(err.Error(), "cirrussearch-too-busy-error") {
		t.Errorf("wiktionary: error = %v, want the API error code", err)
	}
}

// TestWiktionaryLive talks to Wiktionary itself; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestWiktionaryLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query en.wiktionary.org")
	}

	eng := testWiktionary()
	for _, query := range []string{"quantum", "serendipity"} {
		q := &models.SearchQuery{Query: query, Language: "en", PageNo: 1}
		req, err := eng.Request(context.Background(), q)
		if err != nil {
			t.Fatalf("wiktionary: Request(%q): %v", query, err)
		}
		client := netx.NewClient(config.Outgoing{RequestTimeout: 30, MaxRequestTimeout: 30})
		resp, err := client.Do(context.Background(), req)
		if err != nil {
			t.Fatalf("wiktionary: live fetch %q: %v", query, err)
		}
		out, err := eng.Response(context.Background(), resp, q)
		if err != nil {
			t.Fatalf("wiktionary: Response(%q): %v", query, err)
		}
		if len(out.Results) < 3 {
			t.Fatalf("wiktionary: live results for %q = %d, want >= 3", query, len(out.Results))
		}
		t.Logf("wiktionary live %q: %d results, first=%s %q", query, len(out.Results), out.Results[0].URL, out.Results[0].Title)
	}
}
