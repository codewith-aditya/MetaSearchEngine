package impl

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// librefmFixture loads the saved live answer to
// method=artist.search&artist=beethoven&format=json&limit=20 (captured
// 2026-12-27).
func librefmFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "librefm.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

// librefmNewEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func librefmNewEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "librefm",
		Engine:     "librefm",
		Shortcut:   "lfm",
		Categories: []string{models.CategoryMusic},
	})
	if err != nil {
		t.Fatalf("engine.New(librefm): %v", err)
	}
	return eng
}

func TestLibrefmInfo(t *testing.T) {
	info := librefmNewEngine(t).Info()
	if info.Key != "librefm" {
		t.Errorf("key = %q, want librefm", info.Key)
	}
	if info.Shortcut != "lfm" {
		t.Errorf("shortcut = %q, want lfm", info.Shortcut)
	}
	want := map[string]bool{models.CategoryMusic: true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
	// The API ignores the page parameter, so advertising paging would promise
	// pages that repeat page one.
	if info.Paging {
		t.Error("paging = true, want false: the API ignores the page parameter")
	}
	if info.MaxPage != 1 {
		t.Errorf("max_page = %d, want 1", info.MaxPage)
	}
	// Artist pages only: below full weight.
	if info.Weight >= 1 {
		t.Errorf("weight = %v, want below 1 for an artist-only answer", info.Weight)
	}
}

func TestLibrefmRequest(t *testing.T) {
	eng := librefmNewEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "nine inch nails"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, librefmAPIURL+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, librefmAPIURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"method": "artist.search",
		"artist": "nine inch nails",
		"format": "json",
		"limit":  "20",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if got := req.Header.Get("Accept"); got != "application/json" {
		t.Errorf("Accept = %q, want application/json", got)
	}

	// A blank query cannot be searched.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "\t "})
	if err != nil {
		t.Fatalf("Request on blank query: %v", err)
	}
	if req != nil {
		t.Errorf("Request on blank query = %q, want nil", req.URL)
	}
}

func TestLibrefmResponse(t *testing.T) {
	eng := librefmNewEngine(t)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        librefmAPIURL + "?method=artist.search&artist=beethoven&format=json&limit=20",
		Body:       librefmFixture(t),
	}, &models.SearchQuery{Query: "beethoven"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q is not absolute", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if res.Engine != "librefm" {
			t.Errorf("result %d: engine = %q, want librefm", i, res.Engine)
		}
		if runes := len([]rune(res.Content)); runes > librefmSnippetRunes {
			t.Errorf("result %d: snippet is %d runes, want <= %d", i, runes, librefmSnippetRunes)
		}
	}

	// The fixture holds 27 artist rows; Libre.fm keys artists by exact name, so
	// four of them are capitalisation twins and must collapse.
	if len(out.Results) != 23 {
		t.Errorf("results = %d, want the 23 distinct artists of 27 rows", len(out.Results))
	}
	seen := make(map[string]bool, len(out.Results))
	for _, res := range out.Results {
		key := strings.ToLower(res.Title)
		if seen[key] {
			t.Errorf("duplicate artist %q survived the fold", res.Title)
		}
		seen[key] = true
	}

	// The first hit pins the field names and the generated snippet.
	first := out.Results[0]
	if first.Title != "Composer: Beethoven; Conductor: Kleiber - Vienna Philharmonic" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://libre.fm/artist/Composer%3A+Beethoven%3B+Conductor%3A+Kleiber+-+Vienna+Philharmonic/" {
		t.Errorf("first url = %q, want the artist page", first.URL)
	}
	if first.Content != "artist page on Libre.fm" {
		t.Errorf("first content = %q, want the source note", first.Content)
	}
	if first.Metadata["source"] != "libre.fm" {
		t.Errorf("first metadata = %v, want the source", first.Metadata)
	}
}

func TestLibrefmResponseEdgeCases(t *testing.T) {
	eng := librefmNewEngine(t)

	// No matches: artistmatches is an empty string, not an object.
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        librefmAPIURL,
		Body:       []byte(`{"results":{"artistmatches":"","@attr":{"for":"zzqqxxvbnmplokij"}}}`),
	}, &models.SearchQuery{Query: "zzqqxxvbnmplokij"})
	if err != nil {
		t.Fatalf("Response on empty answer: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("results = %d, want 0", len(out.Results))
	}

	// A single match arrives as a bare object instead of a list.
	out, err = eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        librefmAPIURL,
		Body:       []byte(`{"results":{"artistmatches":{"artist":{"name":"Only One","url":"https://libre.fm/artist/Only+One/"}}}}`),
	}, &models.SearchQuery{Query: "only one"})
	if err != nil {
		t.Fatalf("Response on single-artist answer: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want the single object decoded as one artist", len(out.Results))
	}
	if out.Results[0].Title != "Only One" {
		t.Errorf("title = %q, want Only One", out.Results[0].Title)
	}

	// A refusal arrives with HTTP 200 and an error code; that is an error, not
	// an empty result list.
	_, err = eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        librefmAPIURL,
		Body:       []byte(`{"error":3,"message":"Invalid Method - No method with that name in this package"}`),
	}, &models.SearchQuery{Query: "beethoven"})
	if err == nil {
		t.Fatal("Response on a refused method: want an error")
	}
	if !strings.Contains(err.Error(), "Invalid Method") {
		t.Errorf("error = %q, want the API's reason", err)
	}

	// Names are HTML-escaped in the payload, and a row without a link is
	// dropped.
	out, err = eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        librefmAPIURL,
		Body: []byte(`{"results":{"artistmatches":{"artist":[
			{"name":"Health &amp; Nine Inch Nails","url":"https://libre.fm/artist/Health+%2526amp%3B+Nine+Inch+Nails/"},
			{"name":"Nine Inch Nails","url":"https://libre.fm/artist/Nine+Inch+Nails/"},
			{"name":"nine inch nails","url":"https://libre.fm/artist/nine+inch+nails/"},
			{"name":"No link","url":""}
		]}}}`),
	}, &models.SearchQuery{Query: "nine inch nails"})
	if err != nil {
		t.Fatalf("Response on synthetic body: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("results = %d, want the two distinct artists", len(out.Results))
	}
	if out.Results[0].Title != "Health & Nine Inch Nails" {
		t.Errorf("title = %q, want the entity decoded", out.Results[0].Title)
	}
}

// TestLibrefmLive queries the real API. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and
// deterministic, and it checks two queries: a band and a composer.
func TestLibrefmLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live libre.fm API")
	}
	eng := librefmNewEngine(t)
	for _, query := range []string{"beethoven", "nine inch nails"} {
		resp, err := musicLiveFetch(t, eng, query)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: query})
		if err != nil {
			t.Fatalf("%s: Response: %v", query, err)
		}
		if len(out.Results) < 3 {
			t.Fatalf("%s: results = %d, want >= 3", query, len(out.Results))
		}
		for i, res := range out.Results {
			if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
				t.Fatalf("%s: result %d incomplete: %+v", query, i, res)
			}
		}
		t.Logf("%s: %d results, first = %q", query, len(out.Results), out.Results[0].Title)
	}
}
