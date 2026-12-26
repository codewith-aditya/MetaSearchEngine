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

// openalexFixtureEndpoint is the URL the saved response came from: page 1 of
// the query "transformer" against the live OpenAlex API.
const openalexFixtureEndpoint = "https://api.openalex.org/works?page=1&per-page=10&search=transformer"

func openalexTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "openalex", Engine: "openalex"})
	if err != nil {
		t.Fatalf("engine.New(openalex): %v", err)
	}
	return eng
}

func TestOpenalexRequest(t *testing.T) {
	eng := openalexTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "transformer", PageNo: 4})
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
	if got, want := parsed.Host, "api.openalex.org"; got != want {
		t.Errorf("host = %q, want %q", got, want)
	}
	if got, want := parsed.Path, "/works"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	params := parsed.Query()
	for key, want := range map[string]string{
		"search":   "transformer",
		"per-page": "10",
		"page":     "4",
	} {
		if got := params.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	// OpenAlex answers netx's browser identity with 429 and a named client with
	// 200, so the engine has to set its own User-Agent.
	if ua := req.Header.Get("User-Agent"); !strings.HasPrefix(ua, "metasucherengine/") {
		t.Errorf("User-Agent = %q, want the engine's own identity", ua)
	}
}

func TestOpenalexResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/openalex.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	out, err := openalexTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        openalexFixtureEndpoint,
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
		if res.Engine != "openalex" {
			t.Errorf("result %d engine = %q, want openalex", i, res.Engine)
		}
		if res.Content == "" {
			t.Errorf("result %d has no snippet", i)
		}
		// The inverted index must be text again, not a Go map dump.
		if strings.Contains(res.Content, "map[") || strings.Contains(res.Content, "{") {
			t.Errorf("result %d snippet looks like a raw index: %q", i, res.Content)
		}
	}

	first := out.Results[0]
	if want := "Transformer in Transformer"; first.Title != want {
		t.Errorf("first title = %q, want %q", first.Title, want)
	}
	if !strings.HasPrefix(first.URL, "https://proceedings.neurips.cc/") {
		t.Errorf("first URL = %q, want the primary_location landing page", first.URL)
	}
	if !strings.HasPrefix(first.Content, "Transformer is a new kind of") {
		t.Errorf("first snippet = %q, want the reassembled abstract", first.Content)
	}
	if len([]rune(first.Content)) > openalexSnippet+1 { // +1 for the ellipsis
		t.Errorf("first snippet is %d runes, want at most %d", len([]rune(first.Content)), openalexSnippet)
	}
	if first.PublishedDate == nil || first.PublishedDate.Year() != 2021 {
		t.Errorf("first published date = %v, want 2021", first.PublishedDate)
	}
	if got := first.Metadata["doi"]; got != "https://doi.org/10.48550/arxiv.2103.00112" {
		t.Errorf("first metadata doi = %q", got)
	}
	if got := first.Metadata["author"]; !strings.HasPrefix(got, "Kai Han, An Xiao, Enhua Wu") {
		t.Errorf("first metadata author = %q", got)
	}
}

// TestOpenalexAbstract checks the inverted index reassembly on hand written
// input, including a position beyond the reconstruction window.
func TestOpenalexAbstract(t *testing.T) {
	index := map[string][]int{
		"Deep":     {0},
		"learning": {1, 3},
		"for":      {2},
		"works.":   {4},
	}
	if got, want := openalexAbstract(index), "Deep learning for learning works."; got != want {
		t.Errorf("openalexAbstract() = %q, want %q", got, want)
	}
	if got := openalexAbstract(nil); got != "" {
		t.Errorf("openalexAbstract(nil) = %q, want empty", got)
	}
	if got := openalexAbstract(map[string][]int{"x": {openalexWords + 5}}); got != "" {
		t.Errorf("openalexAbstract(out of window) = %q, want empty", got)
	}
}

// TestOpenalexLive queries the real API. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and deterministic.
func TestOpenalexLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live OpenAlex API")
	}
	eng := openalexTestEngine(t)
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
	t.Logf("openalex live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
