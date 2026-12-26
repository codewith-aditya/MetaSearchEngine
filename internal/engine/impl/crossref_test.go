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

// crossrefFixtureEndpoint is the URL the saved response came from: page 1 of
// the query "climate change" against the live Crossref API. Seven of its ten
// items carry a publisher abstract, the rest have none.
const crossrefFixtureEndpoint = "https://api.crossref.org/works?offset=0&query=climate+change&rows=10"

func crossrefTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "crossref", Engine: "crossref"})
	if err != nil {
		t.Fatalf("engine.New(crossref): %v", err)
	}
	return eng
}

func TestCrossrefRequest(t *testing.T) {
	eng := crossrefTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "climate change", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for a supported page")
	}

	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request URL %q: %v", req.URL, err)
	}
	if got, want := parsed.Host, "api.crossref.org"; got != want {
		t.Errorf("host = %q, want %q", got, want)
	}
	if got, want := parsed.Path, "/works"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	params := parsed.Query()
	for key, want := range map[string]string{
		"query":  "climate change",
		"rows":   "10",
		"offset": "10", // page 2 of ten hits per page
	} {
		if got := params.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if got := params.Get("mailto"); got != "" {
		t.Errorf("mailto = %q, want it unset without configuration", got)
	}
}

func TestCrossrefResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/crossref.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	out, err := crossrefTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        crossrefFixtureEndpoint,
		Body:       body,
	}, &models.SearchQuery{Query: "climate change", PageNo: 1})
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
		if res.Engine != "crossref" {
			t.Errorf("result %d engine = %q, want crossref", i, res.Engine)
		}
		// The JATS markup Crossref ships must never leak into a snippet.
		if strings.Contains(res.Content, "<p>") || strings.Contains(res.Content, "<jats:") {
			t.Errorf("result %d snippet still contains markup: %q", i, res.Content)
		}
	}

	first := out.Results[0]
	if want := "Climate Change and Agriculture"; first.Title != want {
		t.Errorf("first title = %q, want %q", first.Title, want)
	}
	if !strings.HasPrefix(first.URL, "https://doi.org/10.1093/") {
		t.Errorf("first URL = %q, want the DOI resolver link", first.URL)
	}
	if !strings.HasPrefix(first.Content, "This chapter discusses") {
		t.Errorf("first snippet = %q, want the stripped abstract", first.Content)
	}
	if first.PublishedDate == nil || first.PublishedDate.Year() != 2023 {
		t.Errorf("first published date = %v, want 2023", first.PublishedDate)
	}
	if got := first.Metadata["doi"]; got != "10.1093/hesc/9780198807506.003.0005" {
		t.Errorf("first metadata doi = %q", got)
	}
}

// TestCrossrefResponseDateFallback checks the "Industry" chapter, whose
// published and issued dates are [[null]] and whose created date is all that is
// left, and whose missing abstract becomes a citation line.
func TestCrossrefResponseDateFallback(t *testing.T) {
	body, err := os.ReadFile("testdata/crossref.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	out, err := crossrefTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        crossrefFixtureEndpoint,
		Body:       body,
	}, &models.SearchQuery{Query: "climate change", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	var found *models.Result
	for i := range out.Results {
		if out.Results[i].Title == "Industry" {
			found = &out.Results[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("fixture item %q missing from the parsed results", "Industry")
	}
	if found.PublishedDate == nil || found.PublishedDate.Year() != 2012 {
		t.Errorf("published date = %v, want the 2012 created date", found.PublishedDate)
	}
	if found.Content == "" {
		t.Error("snippet is empty, want the citation fallback")
	}
}

// TestCrossrefAbstractHeading covers the JATS abstracts whose heading is an
// element of its own, e.g. "<jats:title>Abstract</jats:title><jats:p>…".
func TestCrossrefAbstractHeading(t *testing.T) {
	raw := "<jats:title>Abstract</jats:title>\n  <jats:p>The paper\n describes a thing.</jats:p>"
	if got, want := crossrefAbstract(raw), "The paper describes a thing."; got != want {
		t.Errorf("crossrefAbstract() = %q, want %q", got, want)
	}
}

// TestCrossrefLive queries the real API. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and deterministic.
func TestCrossrefLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live Crossref API")
	}
	eng := crossrefTestEngine(t)
	q := &models.SearchQuery{Query: "climate change", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("live GET %s: %v", req.URL, err)
	}

	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("crossref live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
