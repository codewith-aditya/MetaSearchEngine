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

// yahooFixtureEndpoint is the URL the saved answer came from: page 1 of the
// query "golang" against the live result page.
const yahooFixtureEndpoint = yahooSearchURL + "?ei=UTF-8&p=golang"

func yahooTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "yahoo",
		Engine:     "yahoo",
		Shortcut:   "yh",
		Categories: []string{"general"},
	})
	if err != nil {
		t.Fatalf("engine.New(yahoo): %v", err)
	}
	return eng
}

func yahooFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/yahoo.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/yahoo.html is empty")
	}
	return body
}

func TestYahooInfo(t *testing.T) {
	info := yahooTestEngine(t).Info()
	if info.Key != "yahoo" {
		t.Errorf("key = %q, want yahoo", info.Key)
	}
	if info.Shortcut != "yh" {
		t.Errorf("shortcut = %q, want yh", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.TimeRange {
		t.Error("time range = true, want false: the endpoint filter was not verified")
	}
	if len(info.Categories) != 1 || info.Categories[0] != "general" {
		t.Errorf("categories = %v, want [general]", info.Categories)
	}
}

func TestYahooRequest(t *testing.T) {
	eng := yahooTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang channels", PageNo: 3})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 3")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, yahooSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, yahooSearchURL+"?")
	}

	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"p":  "golang channels",
		"ei": "UTF-8",
		// Yahoo's own pagination links use pz=7 with b = 1, 8, 15, …
		"b":  "15",
		"pz": "7",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	// Page 1 needs no offset at all.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Request page 1: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("b"); got != "" {
		t.Errorf("b = %q on page 1, want it absent", got)
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestYahooResponse(t *testing.T) {
	out, err := yahooTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        yahooFixtureEndpoint,
		Body:       yahooFixture(t),
	}, &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(out.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if strings.TrimSpace(res.Title) == "" {
			t.Errorf("result %d has an empty title: %+v", i, res)
		}
		if strings.TrimSpace(res.URL) == "" {
			t.Errorf("result %d has an empty URL: %+v", i, res)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d URL %q is not absolute", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s) has no snippet", i, res.URL)
		}
		if strings.Contains(res.URL, "yahoo.com") {
			t.Errorf("result %d still points at Yahoo: %q", i, res.URL)
		}
		if strings.Contains(res.Content, "\n") {
			t.Errorf("result %d snippet still contains line breaks: %q", i, res.Content)
		}
		if res.Engine != "yahoo" {
			t.Errorf("result %d engine = %q, want yahoo", i, res.Engine)
		}
	}

	// The fixture renders seven organic div.algo blocks; the video module and
	// the search links around them must not add hits.
	if len(out.Results) != 7 {
		t.Fatalf("results = %d, want the 7 organic hits of the fixture", len(out.Results))
	}

	first := out.Results[0]
	if want := "https://go.dev/"; first.URL != want {
		t.Errorf("first URL = %q, want %q (RU segment not decoded)", first.URL, want)
	}
	if want := "The Go Programming Language"; first.Title != want {
		t.Errorf("first title = %q, want %q", first.Title, want)
	}

	// Percent escapes of the wrapper survive decoding: %28go…%29 is the page.
	var wiki *models.Result
	for i := range out.Results {
		if strings.Contains(out.Results[i].URL, "wikipedia.org") {
			wiki = &out.Results[i]
			break
		}
	}
	if wiki == nil {
		t.Fatal("wikipedia hit missing from the results")
	}
	if want := "https://en.wikipedia.org/wiki/Go_(programming_language)"; wiki.URL != want {
		t.Errorf("wikipedia URL = %q, want %q", wiki.URL, want)
	}

	// A hit with a span.fc-smoke date keeps the date in PublishedDate and out
	// of the snippet.
	var dated *models.Result
	for i := range out.Results {
		if strings.Contains(out.Results[i].URL, "geeksforgeeks.org/go-language/go/") {
			dated = &out.Results[i]
			break
		}
	}
	if dated == nil {
		t.Fatal("geeksforgeeks hit missing from the results")
	}
	if dated.PublishedDate == nil {
		t.Fatal("dated hit: PublishedDate not parsed from span.fc-smoke")
	}
	if got := dated.PublishedDate.UTC().Format("2006-01-02"); got != "2025-09-03" {
		t.Errorf("dated hit: published date = %q, want 2025-09-03", got)
	}
	if strings.HasPrefix(dated.Content, "Sep 3, 2025") {
		t.Errorf("dated hit snippet still starts with the date label: %q", dated.Content)
	}
}

// TestYahooLive drives Request + netx + Response against the live endpoint. It
// is opt-in (METASUCHERENGINE_LIVE_TESTS=1) so `go test ./...` stays offline.
//
// search.yahoo.com puts the result page behind an Akamai challenge: a cold
// browser is answered with a 307 to /_bv/y, that hop sets the day-long YBV
// cookie and redirects back, and only the third request renders results. curl
// completes the chain from this machine; Go's client is answered with 500 over
// HTTP/1.1 and a connection reset over HTTP/2, so the test fails here for a
// reason that lives in netx's TLS/HTTP fingerprint, not in this parser. Run it
// from a network where the endpoint answers Go and it becomes a real
// end-to-end check.
func TestYahooLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query search.yahoo.com")
	}

	eng := yahooTestEngine(t)
	client := netx.NewClient(config.Outgoing{MaxRequestTimeout: 30})
	query := &models.SearchQuery{Query: "golang channels", PageNo: 1}

	var out *engine.Results
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		req, err := eng.Request(ctx, query)
		if err != nil {
			cancel()
			t.Fatalf("Request: %v", err)
		}
		resp, err := client.Do(ctx, req)
		if err == nil {
			out, err = eng.Response(ctx, resp, query)
		}
		cancel()
		if err == nil {
			lastErr = nil
			break
		}
		lastErr = err
	}
	if lastErr != nil {
		t.Fatalf("live request failed after 3 attempts (Akamai gate in front of search.yahoo.com?): %v", lastErr)
	}
	if len(out.Results) < 3 {
		t.Fatalf("live results = %d, want >= 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Errorf("live result %d is incomplete: %+v", i, res)
		}
		if strings.Contains(res.URL, "yahoo.com") {
			t.Errorf("live result %d still points at Yahoo: %q", i, res.URL)
		}
	}
}
