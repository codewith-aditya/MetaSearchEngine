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

// testOpenmeteo builds the engine through its own constructor, so the
// assertions cover the metadata the registry serves in production.
func testOpenmeteo() *openmeteo {
	return newOpenmeteoEngine(config.EngineConfig{Name: "openmeteo", Engine: "openmeteo"})
}

// TestOpenmeteoInfo pins the contract entry and proves init() registered the
// key.
func TestOpenmeteoInfo(t *testing.T) {
	if _, err := engine.New(config.EngineConfig{Name: "openmeteo", Engine: "openmeteo"}); err != nil {
		t.Fatalf("engine.New(openmeteo): %v", err)
	}

	info := testOpenmeteo().Info()
	if info.Key != "openmeteo" || info.Shortcut != "meteo" {
		t.Fatalf("openmeteo: key/shortcut = %q/%q, want openmeteo/meteo", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryMap {
		t.Errorf("openmeteo: categories = %v, want [%s]", info.Categories, models.CategoryMap)
	}
	if info.Paging {
		t.Error("openmeteo: paging = true, want false (the API returns one candidate list)")
	}
}

func TestOpenmeteoRequest(t *testing.T) {
	eng := testOpenmeteo()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "  berlin "})
	if err != nil {
		t.Fatalf("openmeteo: Request: %v", err)
	}
	if req == nil {
		t.Fatal("openmeteo: Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("openmeteo: method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, openmeteoSearchURL+"?") {
		t.Errorf("openmeteo: url = %q, want prefix %q", req.URL, openmeteoSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("openmeteo: parse request url: %v", err)
	}
	for key, want := range map[string]string{"name": "berlin", "count": "10"} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("openmeteo: %s = %q, want %q", key, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "berlin", PageNo: 2})
	if err != nil {
		t.Fatalf("openmeteo: Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("openmeteo: Request page 2 = %q, want nil", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "   "})
	if err != nil {
		t.Fatalf("openmeteo: Request blank: %v", err)
	}
	if req != nil {
		t.Errorf("openmeteo: Request blank = %q, want nil", req.URL)
	}
}

// TestOpenmeteoResponse runs the saved live answer for "berlin" through the
// parser and asserts the invariants every engine owes the orchestrator.
func TestOpenmeteoResponse(t *testing.T) {
	eng := testOpenmeteo()
	resp := &netx.Response{
		StatusCode: 200,
		URL:        openmeteoSearchURL + "?count=10&name=berlin",
		Body:       registryFixture(t, "openmeteo.json"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "berlin"})
	if err != nil {
		t.Fatalf("openmeteo: Response: %v", err)
	}
	if len(out.Results) != 10 {
		t.Fatalf("openmeteo: results = %d, want the 10 candidates of the fixture", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("openmeteo: result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("openmeteo: result %d: url %q is not absolute", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("openmeteo: result %d (%s): empty snippet", i, res.URL)
		}
		if n := utf8.RuneCountInString(res.Content); n > openmeteoSnippetRunes {
			t.Errorf("openmeteo: result %d snippet is %d runes, cap is %d", i, n, openmeteoSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("openmeteo: result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	// The first candidate is Berlin, the German capital: a coordinate permalink
	// with a pin, plus the class, the zone and the population in the snippet.
	first := out.Results[0]
	if first.Title != "Berlin, Germany" {
		t.Errorf("openmeteo: first title = %q, want Berlin, Germany", first.Title)
	}
	if want := "https://www.openstreetmap.org/?mlat=52.52437&mlon=13.41053#map=12/52.52437/13.41053"; first.URL != want {
		t.Errorf("openmeteo: first url = %q, want %q", first.URL, want)
	}
	for _, want := range []string{"capital", "52.52437, 13.41053", "Europe/Berlin", "population 3,426,354"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("openmeteo: first content = %q, want it to mention %q", first.Content, want)
		}
	}
	// "State of Berlin" only repeats the name and is dropped.
	if strings.Contains(first.Content, "State of Berlin") {
		t.Errorf("openmeteo: first content = %q, want the city-state prefix dropped", first.Content)
	}

	// The second candidate is the Berlin in New Hampshire: the state is what
	// tells the two apart.
	second := out.Results[1]
	if second.Title != "Berlin, United States" {
		t.Errorf("openmeteo: second title = %q, want Berlin, United States", second.Title)
	}
	if !strings.Contains(second.Content, "New Hampshire") {
		t.Errorf("openmeteo: second content = %q, want the state", second.Content)
	}
}

// TestOpenmeteoResponseEdges covers a search without matches, a candidate
// without a name and a body that is not JSON.
func TestOpenmeteoResponseEdges(t *testing.T) {
	eng := testOpenmeteo()

	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: []byte(`{"generationtime_ms":0.42}`)}, &models.SearchQuery{Query: "atlantis"})
	if err != nil {
		t.Fatalf("openmeteo: Response(no results): %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("openmeteo: results without a results key = %d, want 0", len(out.Results))
	}

	body := []byte(`{"results":[{"name":"","latitude":1,"longitude":2},{"name":"Kyoto","latitude":35.02107,"longitude":135.75385,"feature_code":"ADM2","country":"Japan","admin1":"Kyoto","admin2":"Kyoto","timezone":"Asia/Tokyo","population":1464890}]}`)
	out, err = eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "kyoto"})
	if err != nil {
		t.Fatalf("openmeteo: Response(edge): %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("openmeteo: results = %d, want 1 (the nameless candidate is dropped)", len(out.Results))
	}
	if got, want := out.Results[0].Title, "Kyoto, Japan"; got != want {
		t.Errorf("openmeteo: title = %q, want %q", got, want)
	}
	// admin1 and admin2 both say "Kyoto" and the name is Kyoto too: one of them.
	if got := out.Results[0].Content; strings.Count(got, "Kyoto") != 0 {
		t.Errorf("openmeteo: content = %q, want the repeated name dropped", got)
	}
	if got := out.Results[0].Content; !strings.Contains(got, "second-order administrative division") {
		t.Errorf("openmeteo: content = %q, want the GeoNames class", got)
	}

	if _, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: []byte("<html>")}, &models.SearchQuery{Query: "berlin"}); err == nil {
		t.Error("openmeteo: expected a parse error for a non-JSON body")
	}
}

// TestOpenmeteoHelpers pins the formatting helpers the snippet relies on.
func TestOpenmeteoHelpers(t *testing.T) {
	for in, want := range map[int64]string{
		0:       "0",
		999:     "999",
		1000:    "1,000",
		9367:    "9,367",
		3426354: "3,426,354",
	} {
		if got := openmeteoThousands(in); got != want {
			t.Errorf("openmeteoThousands(%d) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"PPLC":   "capital",
		"PPLA":   "administrative seat",
		"PPLX":   "populated place",
		"ADM1":   "first-order administrative division",
		"ADM2":   "second-order administrative division",
		"ADM3":   "administrative division",
		"ISLS":   "",
		"":       "",
		"pplc  ": "capital",
	} {
		if got := openmeteoFeature(in); got != want {
			t.Errorf("openmeteoFeature(%q) = %q, want %q", in, got, want)
		}
	}
	if got := openmeteoClip(strings.Repeat("ü", 400), openmeteoSnippetRunes); utf8.RuneCountInString(got) != openmeteoSnippetRunes {
		t.Errorf("openmeteo: clipped to %d runes, want %d", utf8.RuneCountInString(got), openmeteoSnippetRunes)
	}
}

// TestOpenmeteoLive talks to the API itself; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestOpenmeteoLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query geocoding-api.open-meteo.com")
	}

	eng := testOpenmeteo()
	for _, query := range []string{"berlin", "kyoto"} {
		q := &models.SearchQuery{Query: query, PageNo: 1}
		req, err := eng.Request(context.Background(), q)
		if err != nil {
			t.Fatalf("openmeteo: Request(%q): %v", query, err)
		}
		client := netx.NewClient(config.Outgoing{RequestTimeout: 30, MaxRequestTimeout: 30})
		resp, err := client.Do(context.Background(), req)
		if err != nil {
			t.Fatalf("openmeteo: live fetch %q: %v", query, err)
		}
		out, err := eng.Response(context.Background(), resp, q)
		if err != nil {
			t.Fatalf("openmeteo: Response(%q): %v", query, err)
		}
		if len(out.Results) < 3 {
			t.Fatalf("openmeteo: live results for %q = %d, want >= 3", query, len(out.Results))
		}
		t.Logf("openmeteo live %q: %d results, first=%s %q", query, len(out.Results), out.Results[0].URL, out.Results[0].Title)
	}
}
