package impl

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// musicbrainzFixture loads the saved live answer to
// query=bohemian rhapsody&fmt=json&limit=20 (captured 2026-12-27).
func musicbrainzFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "musicbrainz.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

// musicbrainzNewEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func musicbrainzNewEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "musicbrainz",
		Engine:     "musicbrainz",
		Shortcut:   "mb",
		Categories: []string{models.CategoryMusic},
	})
	if err != nil {
		t.Fatalf("engine.New(musicbrainz): %v", err)
	}
	return eng
}

func TestMusicbrainzInfo(t *testing.T) {
	info := musicbrainzNewEngine(t).Info()
	if info.Key != "musicbrainz" {
		t.Errorf("key = %q, want musicbrainz", info.Key)
	}
	if info.Shortcut != "mb" {
		t.Errorf("shortcut = %q, want mb", info.Shortcut)
	}
	want := map[string]bool{models.CategoryMusic: true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}
	// Half weight is a deliberate choice: the endpoint ranks title matches, so
	// covers and tributes named after the artist come first.
	if info.Weight != 0.5 {
		t.Errorf("weight = %v, want 0.5", info.Weight)
	}
	// MusicBrainz is regularly busy; the default 4 s budget was too short.
	if info.Timeout < musicbrainzTimeout {
		t.Errorf("timeout = %v, want at least %v", info.Timeout, musicbrainzTimeout)
	}
}

func TestMusicbrainzRequest(t *testing.T) {
	eng := musicbrainzNewEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "bohemian rhapsody"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, musicbrainzSearchURL+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, musicbrainzSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"query": "bohemian rhapsody",
		"fmt":   "json",
		"limit": "20",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	// Page one asks for no offset: that keeps the canonical URL.
	if got := u.Query().Get("offset"); got != "" {
		t.Errorf("offset on page 1 = %q, want none", got)
	}
	// MusicBrainz refuses anonymous clients, so the agent must name us.
	ua := req.Header.Get("User-Agent")
	if !strings.Contains(ua, "metasucherengine") || !strings.Contains(ua, "http") {
		t.Errorf("User-Agent = %q, want a descriptive agent with a URL", ua)
	}
	if got := req.Header.Get("Accept"); got != "application/json" {
		t.Errorf("Accept = %q, want application/json", got)
	}

	// Page 3 starts at hit 40: the service pages with an offset.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "queen", PageNo: 3})
	if err != nil {
		t.Fatalf("Request page 3: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("offset"); got != "40" {
		t.Errorf("offset on page 3 = %q, want 40", got)
	}

	// Past the last page the engine opts out instead of hammering the service.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "queen", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	// An empty query cannot be searched and must not cost a request.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "   "})
	if err != nil {
		t.Fatalf("Request on blank query: %v", err)
	}
	if req != nil {
		t.Errorf("Request on blank query = %q, want nil", req.URL)
	}
}

func TestMusicbrainzQueryEscape(t *testing.T) {
	// Lucene syntax: an unterminated quote or a trailing backslash breaks the
	// expression, so both are escaped and the text stays searchable.
	if got, want := musicbrainzQuery(`say "hello"`), `say \"hello\"`; got != want {
		t.Errorf("musicbrainzQuery = %q, want %q", got, want)
	}
	if got, want := musicbrainzQuery(`back\slash`), `back\\slash`; got != want {
		t.Errorf("musicbrainzQuery = %q, want %q", got, want)
	}
	// Ordinary punctuation is left to the search server: AC/DC and rock:pop are
	// valid Lucene, and quoting them would turn the query into a phrase.
	if got := musicbrainzQuery("AC/DC"); got != "AC/DC" {
		t.Errorf("musicbrainzQuery(AC/DC) = %q, want it untouched", got)
	}
	if got := musicbrainzQuery("  spaced   out  "); got != "spaced out" {
		t.Errorf("musicbrainzQuery whitespace = %q, want it collapsed", got)
	}
	if got := musicbrainzQuery("   "); got != "" {
		t.Errorf("musicbrainzQuery(blank) = %q, want empty", got)
	}
}

func TestMusicbrainzResponse(t *testing.T) {
	eng := musicbrainzNewEngine(t)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        musicbrainzSearchURL + "?query=bohemian+rhapsody&fmt=json&limit=20",
		Body:       musicbrainzFixture(t),
	}, &models.SearchQuery{Query: "bohemian rhapsody"})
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
		if res.Engine != "musicbrainz" {
			t.Errorf("result %d: engine = %q, want musicbrainz", i, res.Engine)
		}
		if runes := len([]rune(res.Content)); runes > musicbrainzSnippetRunes {
			t.Errorf("result %d: snippet is %d runes, want <= %d", i, runes, musicbrainzSnippetRunes)
		}
	}

	// The fixture is the real answer to "bohemian rhapsody": every hit is a
	// recording of that title, and the first one pins the field names.
	first := out.Results[0]
	if first.Title != "Bohemian Rhapsody" {
		t.Errorf("first title = %q, want Bohemian Rhapsody", first.Title)
	}
	if first.URL != "https://musicbrainz.org/recording/1eecaecb-0939-4730-bd6f-d19eae69f9c7" {
		t.Errorf("first url = %q, want the recording page", first.URL)
	}
	if got, want := first.Content, "University of California, Los Angeles Awaken A Cappella · Co-Ed Naked Singing (1997) · Album · 5:33"; got != want {
		t.Errorf("first content = %q, want %q", got, want)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from first-release-date")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "1997-01-01" {
		t.Errorf("first published date = %q, want 1997", got)
	}
	if first.Metadata["album"] != "Co-Ed Naked Singing" || first.Metadata["type"] != "Album" {
		t.Errorf("first metadata = %v, want the album and its type", first.Metadata)
	}

	// A collaboration is joined with its own join phrase instead of being glued
	// together: the fixture holds one four-link credit.
	var joined *models.Result
	for i := range out.Results {
		if strings.Count(out.Results[i].Metadata["artist"], ", ") == 3 {
			joined = &out.Results[i]
			break
		}
	}
	if joined == nil {
		t.Fatal("no four-artist credit in the fixture")
	}
	if !strings.Contains(joined.Content, "Momo Cortés, María Blanco, Javier Navares, Sheilah Cuffy") {
		t.Errorf("joined credit = %q, want the credit chain in order", joined.Content)
	}

	// A hit without a release or a length still renders from the credit alone.
	var bare *models.Result
	for i := range out.Results {
		if out.Results[i].Metadata["album"] == "" && out.Results[i].Metadata["length"] == "" {
			bare = &out.Results[i]
			break
		}
	}
	if bare == nil {
		t.Fatal("no hit without a release in the fixture")
	}
	if strings.Contains(bare.Content, " · ") {
		t.Errorf("bare content = %q, want the credit only", bare.Content)
	}
}

func TestMusicbrainzResponseEdgeCases(t *testing.T) {
	eng := musicbrainzNewEngine(t)

	// A busy service announces itself inside the body; that is an error, not an
	// empty result list.
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 503,
		URL:        musicbrainzSearchURL,
		Body:       []byte(`{"error":"The MusicBrainz web server is currently busy. Please try again later."}`),
	}, &models.SearchQuery{Query: "queen"})
	if err == nil {
		t.Fatal("Response on a busy answer: want an error")
	}
	if !strings.Contains(err.Error(), "busy") {
		t.Errorf("error = %q, want the service's reason", err)
	}

	// A hit without an id cannot be linked to and is dropped; a recording
	// without a length or a release still renders.
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        musicbrainzSearchURL,
		Body: []byte(`{"recordings":[
			{"id":"","title":"no id","artist-credit":[{"name":"X"}]},
			{"id":"8f34f309-e574-4d6a-9c3f-8d1e2b3a4c5d","title":"Bare","score":97,
			 "artist-credit":[{"name":"A","joinphrase":" & "},{"name":"B","joinphrase":""}]}
		]}`),
	}, &models.SearchQuery{Query: "bare"})
	if err != nil {
		t.Fatalf("Response on synthetic body: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want the hit without an id dropped", len(out.Results))
	}
	if got := out.Results[0].Content; got != "A & B" {
		t.Errorf("content = %q, want the joined credit only", got)
	}
	if out.Results[0].PublishedDate != nil {
		t.Errorf("published = %v, want nil without a date", out.Results[0].PublishedDate)
	}
	if out.Results[0].Metadata["score"] != "97" {
		t.Errorf("metadata score = %q, want 97", out.Results[0].Metadata["score"])
	}

	// A snippet over the budget is cut on a rune boundary and marked.
	long := musicbrainzClip(strings.Repeat("ü", 400), musicbrainzSnippetRunes)
	if runes := len([]rune(long)); runes != musicbrainzSnippetRunes {
		t.Errorf("capped snippet is %d runes, want %d", runes, musicbrainzSnippetRunes)
	}
	if !strings.HasSuffix(long, "…") {
		t.Errorf("capped snippet = %q, want a marked cut", long)
	}
}

// musicLiveFetch runs one Request through a real client and returns the
// response. It is shared by the five music live tests in this package, which is
// why it lives next to the first of them rather than inside each one.
func musicLiveFetch(t *testing.T, eng engine.Engine, query string) (*netx.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()

	q := &models.SearchQuery{Query: query, PageNo: 1}
	req, err := eng.Request(ctx, q)
	if err != nil {
		return nil, err
	}
	if req == nil {
		t.Fatalf("%s: Request returned nil, the engine refused the query", query)
	}
	return netx.NewClient(config.Outgoing{}).Do(ctx, req)
}

// TestMusicbrainzLive queries the real web service. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and
// deterministic, and it checks two queries: a song title and an artist name.
//
// The service answers 503 "currently busy" whenever its search index is
// saturated, which is a documented condition rather than a bug; the test
// therefore retries a busy answer instead of failing on the first one.
func TestMusicbrainzLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live MusicBrainz API")
	}
	eng := musicbrainzNewEngine(t)
	for _, query := range []string{"bohemian rhapsody", "daft punk"} {
		resp, err := musicbrainzLiveRetry(t, eng, query)
		if err != nil {
			// A saturated search server answers 503 at random — two thirds of
			// the requests during the live check. That is the service, not the
			// parser, so an exhausted retry skips instead of failing.
			var httpErr *netx.HTTPError
			if errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusServiceUnavailable {
				t.Skipf("%s: MusicBrainz answered 503 (search server busy) on every attempt", query)
			}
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

// musicbrainzLiveRetry fetches one query, retrying while the service reports
// that it is busy.
func musicbrainzLiveRetry(t *testing.T, eng engine.Engine, query string) (*netx.Response, error) {
	t.Helper()
	var lastErr error
	// Eight attempts: a busy answer arrives at random, so a single query can
	// miss several times in a row and still be fine a moment later.
	for attempt := 0; attempt < 8; attempt++ {
		if attempt > 0 {
			time.Sleep(3 * time.Second)
		}
		resp, err := musicLiveFetch(t, eng, query)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		var httpErr *netx.HTTPError
		if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusServiceUnavailable {
			return nil, err
		}
		t.Logf("%s: attempt %d answered 503 (service busy), retrying", query, attempt+1)
	}
	return nil, lastErr
}
