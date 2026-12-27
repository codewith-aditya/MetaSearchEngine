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

// testDatamuse builds the engine through its own constructor, so the
// assertions cover the metadata the registry serves in production.
func testDatamuse() *datamuse {
	return newDatamuseEngine(config.EngineConfig{Name: "datamuse", Engine: "datamuse"})
}

// TestDatamuseInfo pins the contract entry and proves init() registered the key.
func TestDatamuseInfo(t *testing.T) {
	if _, err := engine.New(config.EngineConfig{Name: "datamuse", Engine: "datamuse"}); err != nil {
		t.Fatalf("engine.New(datamuse): %v", err)
	}

	info := testDatamuse().Info()
	if info.Key != "datamuse" || info.Shortcut != "dmus" {
		t.Fatalf("datamuse: key/shortcut = %q/%q, want datamuse/dmus", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryGeneral {
		t.Errorf("datamuse: categories = %v, want [%s]", info.Categories, models.CategoryGeneral)
	}
	if info.Paging {
		t.Error("datamuse: paging = true, want false (the API has no offset)")
	}
}

func TestDatamuseRequest(t *testing.T) {
	eng := testDatamuse()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "  bicycle  "})
	if err != nil {
		t.Fatalf("datamuse: Request: %v", err)
	}
	if req == nil {
		t.Fatal("datamuse: Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("datamuse: method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, datamuseSearchURL+"?") {
		t.Errorf("datamuse: url = %q, want prefix %q", req.URL, datamuseSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("datamuse: parse request url: %v", err)
	}
	for key, want := range map[string]string{
		// The query is trimmed: the API treats a stray space as a word break.
		"ml":  "bicycle",
		"max": "20",
		"md":  "d",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("datamuse: %s = %q, want %q", key, got, want)
		}
	}

	// Pages 2..N would repeat page 1: the engine stays out of them.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "bicycle", PageNo: 3})
	if err != nil {
		t.Fatalf("datamuse: Request page 3: %v", err)
	}
	if req != nil {
		t.Errorf("datamuse: Request page 3 = %q, want nil", req.URL)
	}

	// An empty query is skipped instead of asking for associations of nothing.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "   "})
	if err != nil {
		t.Fatalf("datamuse: Request blank: %v", err)
	}
	if req != nil {
		t.Errorf("datamuse: Request blank = %q, want nil", req.URL)
	}
}

// TestDatamuseResponse runs the saved live answer for "bicycle" through the
// parser and asserts the invariants every engine owes the orchestrator.
func TestDatamuseResponse(t *testing.T) {
	eng := testDatamuse()
	resp := &netx.Response{
		StatusCode: 200,
		URL:        datamuseSearchURL + "?max=20&md=d&ml=bicycle",
		Body:       registryFixture(t, "datamuse.json"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "bicycle"})
	if err != nil {
		t.Fatalf("datamuse: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("datamuse: results = %d, want >= 3", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("datamuse: result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("datamuse: result %d: url %q is not absolute", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("datamuse: result %d (%s): empty snippet", i, res.URL)
		}
		if n := utf8.RuneCountInString(res.Content); n > datamuseSnippetRunes {
			t.Errorf("datamuse: result %d snippet is %d runes, cap is %d", i, n, datamuseSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("datamuse: result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	// "bike" is the top association for "bicycle" and carries a definition.
	first := out.Results[0]
	if first.Title != "bike" {
		t.Errorf("datamuse: first title = %q, want bike", first.Title)
	}
	if first.URL != "https://en.wiktionary.org/wiki/bike" {
		t.Errorf("datamuse: first url = %q, want the Wiktionary entry", first.URL)
	}
	if !strings.HasPrefix(first.Content, "noun: ") {
		t.Errorf("datamuse: first content = %q, want the noun definition", first.Content)
	}
}

// TestDatamuseResponseEdges covers an empty association list, a word that came
// back twice and a hit without definitions.
func TestDatamuseResponseEdges(t *testing.T) {
	eng := testDatamuse()

	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: []byte("[]")}, &models.SearchQuery{Query: "q"})
	if err != nil {
		t.Fatalf("datamuse: Response([]): %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("datamuse: results for [] = %d, want 0", len(out.Results))
	}

	body := []byte(`[
		{"word":"tandem","score":51417,"tags":["n","v"]},
		{"word":"Tandem","score":51416,"tags":["n"]},
		{"word":"","score":9,"tags":["n"]},
		{"word":"fixie","score":8,"tags":["n","results_type:primary_rel"],"defs":["n\tA bicycle with no freewheel. "]}
	]`)
	out, err = eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "bicycle"})
	if err != nil {
		t.Fatalf("datamuse: Response(edge): %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("datamuse: results = %d, want 2 (the repeat and the empty word are dropped)", len(out.Results))
	}
	// No definitions: the tags describe the word instead of leaving a blank.
	if got, want := out.Results[0].Content, "noun · verb"; got != want {
		t.Errorf("datamuse: tag fallback = %q, want %q", got, want)
	}
	if got, want := out.Results[1].Content, "noun: A bicycle with no freewheel."; got != want {
		t.Errorf("datamuse: definition = %q, want %q", got, want)
	}
	// A word with a space keeps the wiki title form.
	if got, want := datamuseLink("pedal cycle"), "https://en.wiktionary.org/wiki/pedal_cycle"; got != want {
		t.Errorf("datamuse: link = %q, want %q", got, want)
	}

	if _, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: []byte("<html>")}, &models.SearchQuery{Query: "q"}); err == nil {
		t.Error("datamuse: expected a parse error for a non-JSON body")
	}
}

// TestDatamuseClip pins the rune budget: the ellipsis is inside it.
func TestDatamuseClip(t *testing.T) {
	if got := datamuseClip(strings.Repeat("ä", 400), datamuseSnippetRunes); utf8.RuneCountInString(got) != datamuseSnippetRunes {
		t.Errorf("datamuse: clipped to %d runes, want %d", utf8.RuneCountInString(got), datamuseSnippetRunes)
	}
	if got := datamuseClip("short", datamuseSnippetRunes); got != "short" {
		t.Errorf("datamuse: short text = %q, want it unchanged", got)
	}
}

// TestDatamuseLive talks to the API itself; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestDatamuseLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query api.datamuse.com")
	}

	eng := testDatamuse()
	for _, query := range []string{"bicycle", "happy"} {
		q := &models.SearchQuery{Query: query, PageNo: 1}
		req, err := eng.Request(context.Background(), q)
		if err != nil {
			t.Fatalf("datamuse: Request(%q): %v", query, err)
		}
		client := netx.NewClient(config.Outgoing{RequestTimeout: 30, MaxRequestTimeout: 30})
		resp, err := client.Do(context.Background(), req)
		if err != nil {
			t.Fatalf("datamuse: live fetch %q: %v", query, err)
		}
		out, err := eng.Response(context.Background(), resp, q)
		if err != nil {
			t.Fatalf("datamuse: Response(%q): %v", query, err)
		}
		if len(out.Results) < 3 {
			t.Fatalf("datamuse: live results for %q = %d, want >= 3", query, len(out.Results))
		}
		t.Logf("datamuse live %q: %d results, first=%s %q", query, len(out.Results), out.Results[0].URL, out.Results[0].Title)
	}
}
