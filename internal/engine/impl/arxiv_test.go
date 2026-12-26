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

// arxivFixtureEndpoint is the URL the saved response came from: page 1 of the
// query "transformer" against the live Atom API.
const arxivFixtureEndpoint = "https://export.arxiv.org/api/query?max_results=10&search_query=all%3Atransformer&sortBy=relevance&start=0"

func arxivTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "arxiv", Engine: "arxiv"})
	if err != nil {
		t.Fatalf("engine.New(arxiv): %v", err)
	}
	return eng
}

func TestArxivRequest(t *testing.T) {
	eng := arxivTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "transformer", PageNo: 3})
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
	if got, want := parsed.Host, "export.arxiv.org"; got != want {
		t.Errorf("host = %q, want %q", got, want)
	}
	if got, want := parsed.Path, "/api/query"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	params := parsed.Query()
	for key, want := range map[string]string{
		"search_query": "all:transformer",
		"max_results":  "10",
		"sortBy":       "relevance",
		"start":        "20", // page 3 of ten hits per page
	} {
		if got := params.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestArxivRequestBeyondMaxPage(t *testing.T) {
	eng := arxivTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "transformer", PageNo: 99})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req != nil {
		t.Fatalf("Request built %q for a page beyond MaxPage, want (nil, nil)", req.URL)
	}
}

func TestArxivResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/arxiv.xml")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	out, err := arxivTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        arxivFixtureEndpoint,
		Body:       body,
	}, &models.SearchQuery{Query: "transformer", PageNo: 1})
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
		if res.Engine != "arxiv" {
			t.Errorf("result %d engine = %q, want arxiv", i, res.Engine)
		}
	}

	// The fixture's first entry is "PyramidTNT"; arXiv publishes the abstract
	// page as the alternate link while the entry id says plain http.
	first := out.Results[0]
	if want := "https://arxiv.org/abs/2201.00978v1"; first.URL != want {
		t.Errorf("first URL = %q, want %q", first.URL, want)
	}
	if !strings.Contains(first.Title, "PyramidTNT") {
		t.Errorf("first title = %q, want it to mention PyramidTNT", first.Title)
	}
	if first.Content == "" {
		t.Error("first result has no snippet")
	}
	if strings.ContainsAny(first.Content, "\n\r") {
		t.Errorf("snippet still contains line breaks: %q", first.Content)
	}
	if first.PublishedDate == nil || first.PublishedDate.Year() != 2022 {
		t.Errorf("first published date = %v, want 2022", first.PublishedDate)
	}
	if got := first.Metadata["author"]; !strings.Contains(got, "Kai Han") {
		t.Errorf("first metadata author = %q, want it to mention Kai Han", got)
	}
}

// TestArxivResponseErrorEntry covers the feed arXiv returns for a query it
// cannot parse: one entry pointing at /api/errors instead of hits.
func TestArxivResponseErrorEntry(t *testing.T) {
	const feed = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <id>https://arxiv.org/api/errors</id>
    <title>Error</title>
    <summary>Invalid query string</summary>
    <link href="https://arxiv.org/api/errors" rel="alternate" type="text/html"/>
  </entry>
</feed>`

	out, err := arxivTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        arxivFixtureEndpoint,
		Body:       []byte(feed),
	}, &models.SearchQuery{Query: "AND", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 0 {
		t.Fatalf("got %d results for an error feed, want 0: %+v", len(out.Results), out.Results)
	}
}

// TestArxivLive queries the real API. It is skipped unless METASUCHERENGINE_LIVE_TESTS=1
// so that `go test ./...` stays offline and deterministic.
func TestArxivLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live arXiv API")
	}
	eng := arxivTestEngine(t)
	q := &models.SearchQuery{Query: "transformer", PageNo: 1}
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
	t.Logf("arxiv live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
