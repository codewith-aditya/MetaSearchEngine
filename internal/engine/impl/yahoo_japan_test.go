package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// yahooJapanFixtureEndpoint is the URL the saved answer came from: page 1 of
// the query "golang" against the live result page.
const yahooJapanFixtureEndpoint = "https://search.yahoo.co.jp/search?p=golang"

func yahooJapanTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "yahoo_japan",
		Engine:     "yahoo_japan",
		Shortcut:   "yjp",
		Categories: []string{"general"},
	})
	if err != nil {
		t.Fatalf("engine.New(yahoo_japan): %v", err)
	}
	return eng
}

// yahooJapanFixture reads the live capture of
// https://search.yahoo.co.jp/search?p=golang (2026-12-27, 200, 758695 bytes,
// six organic cards).
func yahooJapanFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/yahoo_japan.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/yahoo_japan.html is empty")
	}
	return body
}

func TestYahooJapanInfo(t *testing.T) {
	info := yahooJapanTestEngine(t).Info()
	if info.Key != "yahoo_japan" || info.Shortcut != "yjp" {
		t.Errorf("key/shortcut = %q/%q, want yahoo_japan/yjp", info.Key, info.Shortcut)
	}
	if !info.Paging || info.MaxPage != 10 {
		t.Errorf("paging = %v, max page = %d, want true/10", info.Paging, info.MaxPage)
	}
	if len(info.Categories) != 1 || info.Categories[0] != "general" {
		t.Errorf("categories = %v, want [general]", info.Categories)
	}
}

func TestYahooJapanRequest(t *testing.T) {
	eng := yahooJapanTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang 並行", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if !strings.HasPrefix(req.URL, "https://search.yahoo.co.jp/search?") {
		t.Errorf("url = %q, want the yahoo japan result page", req.URL)
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got, want := parsed.Query().Get("p"), "golang 並行"; got != want {
		t.Errorf("p = %q, want %q", got, want)
	}
	if _, ok := parsed.Query()["b"]; ok {
		t.Errorf("page 1 must not carry b=, URL = %q", req.URL)
	}
	if got, want := req.Header.Get("Accept-Language"), "ja-JP,ja;q=0.9,en;q=0.8"; got != want {
		t.Errorf("Accept-Language = %q, want %q", got, want)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 3})
	if err != nil {
		t.Fatalf("Request page 3: %v", err)
	}
	if parsed, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got, want := parsed.Query().Get("b"), "21"; got != want {
		t.Errorf("page 3: b = %q, want %q", got, want)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 2, Language: "ko"})
	if err != nil {
		t.Fatalf("Request page 2 (ko): %v", err)
	}
	if got, want := req.Header.Get("Accept-Language"), "ko,ja;q=0.6,en;q=0.5"; got != want {
		t.Errorf("Accept-Language = %q, want %q", got, want)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 11})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestYahooJapanResponse(t *testing.T) {
	out, err := yahooJapanTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        yahooJapanFixtureEndpoint,
		Body:       yahooJapanFixture(t),
	}, &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(out.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(out.Results))
	}
	if got, want := len(out.Results), 6; got != want {
		t.Fatalf("got %d results, want the %d organic cards of the capture", got, want)
	}
	for i, res := range out.Results {
		if strings.TrimSpace(res.Title) == "" {
			t.Errorf("result %d has an empty title: %+v", i, res)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d URL %q is not absolute", i, res.URL)
		}
		if res.Engine != "yahoo_japan" {
			t.Errorf("result %d engine = %q, want yahoo_japan", i, res.Engine)
		}
		if strings.Contains(res.URL, "search.yahoo.co.jp") {
			t.Errorf("result %d still points at the search host: %q", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > yahooJapanSnippetRunes {
			t.Errorf("result %d content = %d runes, want <= %d", i, got, yahooJapanSnippetRunes)
		}
		if res.Metadata["site"] == "" {
			t.Errorf("result %d has no site name: %+v", i, res)
		}
	}

	first := out.Results[0]
	if got, want := first.URL, "https://go.dev/"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Title, "The Go Programming Language"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	// The heading anchor also holds the site name and the breadcrumb URL; the
	// title is only the headline.
	if strings.Contains(first.Title, "https://") {
		t.Errorf("first title carries the citation line: %q", first.Title)
	}
	if got, want := out.Results[1].Title, "Go (programming language) - Wikipedia"; got != want {
		t.Errorf("second title = %q, want %q", got, want)
	}

	// A hit with a date label keeps the date in PublishedDate and out of the
	// snippet.
	var dated *models.Result
	for i := range out.Results {
		if strings.Contains(out.Results[i].URL, "geeksforgeeks.org") {
			dated = &out.Results[i]
			break
		}
	}
	if dated == nil {
		t.Fatalf("the geeksforgeeks hit is missing: %+v", out.Results)
	}
	if dated.PublishedDate == nil {
		t.Fatal("dated hit: PublishedDate not parsed from span.util-Text--sub")
	}
	if got, want := dated.PublishedDate.UTC().Format("2006-01-02"), "2026-12-04"; got != want {
		t.Errorf("dated hit: published date = %q, want %q", got, want)
	}
	if strings.HasPrefix(dated.Content, "2026/12/4") {
		t.Errorf("dated hit snippet still starts with the date label: %q", dated.Content)
	}
	if !strings.HasPrefix(dated.Content, "Go, also known as Golang") {
		t.Errorf("dated hit snippet = %q", dated.Content)
	}

	// A hit without a date label must not invent one.
	if out.Results[0].PublishedDate != nil {
		t.Errorf("undated hit got a date: %v", out.Results[0].PublishedDate)
	}
}

// TestYahooJapanModuleLinks pins the filter of this parser: cards whose heading
// points back at search.yahoo.co.jp are that host's own modules (video, images,
// "more"), while a protocol relative href is a real result.
func TestYahooJapanModuleLinks(t *testing.T) {
	body := []byte(`<html><body>` +
		`<div class="sw-Card"><a href="https://search.yahoo.co.jp/search?p=more" class="sw-Card__titleInner"><h3 class="sw-Card__titleMain"><span>Module link</span></h3></a></div>` +
		`<div class="sw-Card"><a href="//example.org/rel" class="sw-Card__titleInner"><h3 class="sw-Card__titleMain"><span>Protocol relative</span></h3></a>` +
		`<p class="sw-Card__summary">Snippet one</p></div>` +
		`<div class="sw-Card"><a href="https://example.com/two" class="sw-Card__titleInner"><h3><span>Second hit</span></h3></a></div>` +
		`</body></html>`)

	out, err := yahooJapanTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        yahooJapanFixtureEndpoint,
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("got %d results, want 2 (the search-host module link must be dropped): %+v", len(out.Results), out.Results)
	}
	if got, want := out.Results[0].URL, "https://example.org/rel"; got != want {
		t.Errorf("protocol relative URL = %q, want %q", got, want)
	}
	if got, want := out.Results[0].Content, "Snippet one"; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
	if got, want := out.Results[1].URL, "https://example.com/two"; got != want {
		t.Errorf("second URL = %q, want %q", got, want)
	}
	if got := out.Results[1].Content; got != "" {
		t.Errorf("content = %q, want empty (that card has no summary)", got)
	}
}

// TestYahooJapanLive drives Request + netx + Response against the live
// endpoint. It is opt-in (METASUCHERENGINE_LIVE_TESTS=1).
func TestYahooJapanLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query search.yahoo.co.jp")
	}

	eng := yahooJapanTestEngine(t)
	client := netx.NewClient(config.Outgoing{MaxRequestTimeout: 30})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	query := &models.SearchQuery{Query: "golang", PageNo: 1}
	req, err := eng.Request(ctx, query)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	resp, err := client.Do(ctx, req)
	if err != nil {
		t.Fatalf("live request failed: %v", err)
	}
	out, err := eng.Response(ctx, resp, query)
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("live results = %d, want >= 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Errorf("live result %d is incomplete: %+v", i, res)
		}
	}
}
