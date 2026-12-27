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

// archiveAudioFixture loads the saved live answer to
// q=(title:("jazz piano") OR creator:("jazz piano")) AND mediatype:audio
// (captured 2026-12-27).
func archiveAudioFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "archive_audio.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

// archiveAudioNewEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func archiveAudioNewEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "archive audio",
		Engine:     "archive_audio",
		Shortcut:   "iaa",
		Categories: []string{models.CategoryMusic},
	})
	if err != nil {
		t.Fatalf("engine.New(archive_audio): %v", err)
	}
	return eng
}

func TestArchiveAudioInfo(t *testing.T) {
	info := archiveAudioNewEngine(t).Info()
	if info.Key != "archive_audio" {
		t.Errorf("key = %q, want archive_audio", info.Key)
	}
	if info.Shortcut != "iaa" {
		t.Errorf("shortcut = %q, want iaa", info.Shortcut)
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
	if info.Weight != 1.0 {
		t.Errorf("weight = %v, want 1.0", info.Weight)
	}
	if info.Timeout < archiveAudioTimeout {
		t.Errorf("timeout = %v, want at least %v", info.Timeout, archiveAudioTimeout)
	}
}

func TestArchiveAudioRequest(t *testing.T) {
	eng := archiveAudioNewEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "jazz piano"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, archiveAudioSearchURL+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, archiveAudioSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	query := u.Query()
	if got, want := query.Get("q"), `(title:("jazz piano") OR creator:("jazz piano")) AND mediatype:audio`; got != want {
		t.Errorf("q = %q, want %q", got, want)
	}
	if got, want := query.Get("rows"), "20"; got != want {
		t.Errorf("rows = %q, want %q", got, want)
	}
	if got, want := query.Get("page"), "1"; got != want {
		t.Errorf("page = %q, want %q", got, want)
	}
	if got, want := query.Get("output"), "json"; got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
	if fields := query["fl[]"]; len(fields) != len(archiveAudioFields) {
		t.Errorf("fl[] = %v, want the %d requested fields", fields, len(archiveAudioFields))
	}

	// Page 2 is the same expression with page=2: the front end pages by number.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "jazz piano", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("page"); got != "2" {
		t.Errorf("page = %q on page 2, want 2", got)
	}

	// Past the last page the engine opts out.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "jazz piano", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	// A query of punctuation only leaves no terms and cannot be searched.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: `"()[]:"`})
	if err != nil {
		t.Fatalf("Request on punctuation query: %v", err)
	}
	if req != nil {
		t.Errorf("Request on punctuation query = %q, want nil", req.URL)
	}
}

func TestArchiveAudioQuery(t *testing.T) {
	// Solr metacharacters must not reach the expression: a stray quote or
	// bracket turns the request into a 400 instead of a search.
	if got, want := archiveAudioTerms(`AC/DC "live" (1979)`), "AC DC live 1979"; got != want {
		t.Errorf("archiveAudioTerms = %q, want %q", got, want)
	}
	if got, want := archiveAudioTerms("  Guns N' Roses  "), "Guns N' Roses"; got != want {
		t.Errorf("archiveAudioTerms = %q, want %q", got, want)
	}
	// Non-ASCII letters are words, not punctuation.
	if got, want := archiveAudioTerms("Música Brasileira"), "Música Brasileira"; got != want {
		t.Errorf("archiveAudioTerms = %q, want %q", got, want)
	}
	if got := archiveAudioTerms("!?…"); got != "" {
		t.Errorf("archiveAudioTerms(punctuation) = %q, want empty", got)
	}
	if got := archiveAudioQuery(""); got != "" {
		t.Errorf("archiveAudioQuery(empty) = %q, want empty", got)
	}
}

func TestArchiveAudioResponse(t *testing.T) {
	eng := archiveAudioNewEngine(t)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        archiveAudioSearchURL + "?q=jazz+piano&rows=20&page=1&output=json",
		Body:       archiveAudioFixture(t),
	}, &models.SearchQuery{Query: "jazz piano"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 docs of the fixture", len(out.Results))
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
		if res.Engine != "archive audio" {
			t.Errorf("result %d: engine = %q, want archive audio", i, res.Engine)
		}
		if runes := len([]rune(res.Content)); runes > archiveAudioSnippetRunes {
			t.Errorf("result %d: snippet is %d runes, want <= %d", i, runes, archiveAudioSnippetRunes)
		}
		if res.Metadata["mediatype"] != "audio" {
			t.Errorf("result %d: mediatype = %q, want audio", i, res.Metadata["mediatype"])
		}
	}

	// The fixture is the real answer to "jazz piano": the first hit pins the
	// identifier join and the generated snippet, where year is a bare number in
	// the payload and still renders as text.
	first := out.Results[0]
	if first.Title != "Jazz Piano Intro" {
		t.Errorf("first title = %q, want Jazz Piano Intro", first.Title)
	}
	if first.URL != "https://archive.org/details/podcast_intro_1-dave_hatch" {
		t.Errorf("first url = %q, want the item page", first.URL)
	}
	if got, want := first.Content, "Dave Hatch · audio · 2015 · 193 downloads"; got != want {
		t.Errorf("first content = %q, want %q", got, want)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from publicdate")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2015-12-26" {
		t.Errorf("first published date = %q, want 2015-12-26", got)
	}
	if first.Metadata["year"] != "2015" || first.Metadata["creator"] != "Dave Hatch" {
		t.Errorf("first metadata = %v, want the year and the creator", first.Metadata)
	}

	// Two items of the fixture carry neither creator nor year; they must still
	// render from the media type alone.
	var bare *models.Result
	for i := range out.Results {
		if out.Results[i].Metadata["creator"] == "" {
			bare = &out.Results[i]
			break
		}
	}
	if bare == nil {
		t.Fatal("no item without a creator in the fixture")
	}
	if bare.Content == "" {
		t.Error("item without a creator: empty snippet")
	}
}

func TestArchiveAudioResponseFieldTypes(t *testing.T) {
	eng := archiveAudioNewEngine(t)

	// Solr answers each field as a scalar or a list, and year arrives as a bare
	// number; all three shapes have to decode. An item without an identifier
	// cannot be linked and is dropped. An item without a title falls back to its
	// identifier.
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        archiveAudioSearchURL,
		Body: []byte(`{"response":{"numFound":3,"start":0,"docs":[
			{"identifier":"scalar","title":"Scalar","creator":"One","year":1999,"mediatype":"audio","publicdate":"1999-01-02T03:04:05Z","downloads":7},
			{"identifier":"listed","title":["Listed"],"creator":["A","B","C"],"year":"2001","mediatype":["audio"],"downloads":0},
			{"identifier":"","title":"dropped"}
		]}}`),
	}, &models.SearchQuery{Query: "shapes"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("results = %d, want the item without an identifier dropped", len(out.Results))
	}
	if got, want := out.Results[0].Content, "One · audio · 1999 · 7 downloads"; got != want {
		t.Errorf("scalar content = %q, want %q", got, want)
	}
	if got, want := out.Results[1].Content, "A, B · audio · 2001"; got != want {
		t.Errorf("list content = %q, want %q", got, want)
	}
	if out.Results[1].Metadata["creator"] != "A, B, C" {
		t.Errorf("list metadata creator = %q, want all three", out.Results[1].Metadata["creator"])
	}
	if out.Results[1].PublishedDate != nil {
		t.Errorf("published = %v, want nil without a publicdate", out.Results[1].PublishedDate)
	}

	// An item without a title is still addressable through its identifier.
	out, err = eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        archiveAudioSearchURL,
		Body:       []byte(`{"response":{"docs":[{"identifier":"untitled-item","mediatype":"audio"}]}}`),
	}, &models.SearchQuery{Query: "untitled"})
	if err != nil {
		t.Fatalf("Response on untitled item: %v", err)
	}
	if len(out.Results) != 1 || out.Results[0].Title != "untitled-item" {
		t.Fatalf("results = %+v, want the identifier as the title", out.Results)
	}
	if got, want := out.Results[0].Content, "audio"; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

// TestArchiveAudioLive queries the real front end. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and
// deterministic, and it checks two queries: a style and a band.
func TestArchiveAudioLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live archive.org search")
	}
	eng := archiveAudioNewEngine(t)
	for _, query := range []string{"jazz piano", "daft punk"} {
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
