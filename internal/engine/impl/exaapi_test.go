// SPDX-License-Identifier: AGPL-3.0-or-later

package impl

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// exaAPIFixtureEndpoint is the call the saved payload documents: a POST of
// {"query":"golang context","type":"auto","numResults":10} to
// https://api.exa.ai/search.
//
// The fixture is **synthetic**: it is written from the documented response
// shape (SearXNG's exaapi.py plus https://exa.ai/docs/reference/search —
// results[] with title, url, publishedDate, author, image, favicon,
// highlights[], highlightScores[], summary). The endpoint answers from this
// host (the POST reaches Exa's edge), but without a key it returns HTTP 402 with
// an x402 payment challenge and no result list, so no payload could be
// captured. The fixture keeps the three shapes the parser has to survive:
// highlights joined into one snippet, a null publishedDate, and a title with
// markup in it.
const exaAPIFixtureEndpoint = "https://api.exa.ai/search"

func exaAPITestEngine(t *testing.T, extra map[string]any) engine.Engine {
	t.Helper()
	if extra == nil {
		extra = map[string]any{"api_key": "test-exa-key"}
	}
	eng, err := engine.New(config.EngineConfig{Name: "exaapi", Engine: "exaapi", Extra: extra})
	if err != nil {
		t.Fatalf("engine.New(exaapi): %v", err)
	}
	return eng
}

// TestExaAPIMissingKey proves the credential comes from the settings entry and
// that its absence is a clear error.
func TestExaAPIMissingKey(t *testing.T) {
	_, err := engine.New(config.EngineConfig{Name: "exaapi", Engine: "exaapi"})
	if err == nil {
		t.Fatal("engine.New(exaapi) without api_key succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "api_key") {
		t.Fatalf("error = %v, want it to name the missing api_key option", err)
	}
}

// TestExaAPIRejectsBadOptions proves the optional knobs are validated at
// start-up, so a typo is a warning instead of a failed query.
func TestExaAPIRejectsBadOptions(t *testing.T) {
	for name, extra := range map[string]map[string]any{
		"results_per_page zero":  {"api_key": "k", "results_per_page": 0},
		"results_per_page > 100": {"api_key": "k", "results_per_page": 101},
		"unknown search type":    {"api_key": "k", "search_type": "deeper"},
		"unknown content mode":   {"api_key": "k", "content_mode": "abstract"},
	} {
		if _, err := engine.New(config.EngineConfig{Name: "exaapi", Engine: "exaapi", Extra: extra}); err == nil {
			t.Errorf("%s: engine.New succeeded, want an error", name)
		}
	}
}

func TestExaAPIRequest(t *testing.T) {
	eng := exaAPITestEngine(t, nil)

	req, err := eng.Request(context.Background(), &models.SearchQuery{
		Query:      "golang context",
		PageNo:     1,
		TimeRange:  "week",
		SafeSearch: 2,
		Locale:     "de-DE",
	})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != http.MethodPost {
		t.Errorf("method = %q, want POST", req.Method)
	}
	if got, want := req.URL, exaAPIEndpoint; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
	if got, want := req.Header.Get("x-api-key"), "test-exa-key"; got != want {
		t.Errorf("x-api-key = %q, want %q", got, want)
	}
	if got := req.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}

	var body exaAPIRequestBody
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatalf("request body is not JSON: %v", err)
	}
	if got, want := body.Query, "golang context"; got != want {
		t.Errorf("body.query = %q, want %q", got, want)
	}
	if got, want := body.Type, "auto"; got != want {
		t.Errorf("body.type = %q, want %q", got, want)
	}
	if got, want := body.NumResults, exaAPIPerPage; got != want {
		t.Errorf("body.numResults = %d, want %d", got, want)
	}
	if body.Contents.Highlights == nil {
		t.Fatal("body.contents.highlights is missing, want the default excerpt mode")
	}
	if got, want := body.Contents.Highlights.MaxCharacters, exaAPIMaxCharacters; got != want {
		t.Errorf("body.contents.highlights.maxCharacters = %d, want %d", got, want)
	}
	if !body.Moderation {
		t.Error("body.moderation = false, want true for safesearch 2")
	}
	if got, want := body.UserLocation, "DE"; got != want {
		t.Errorf("body.userLocation = %q, want %q", got, want)
	}
	published, err := time.Parse(time.RFC3339, body.StartPublishedDate)
	if err != nil {
		t.Fatalf("body.startPublishedDate = %q, want RFC 3339: %v", body.StartPublishedDate, err)
	}
	if age := time.Since(published); age < 6*24*time.Hour || age > 8*24*time.Hour {
		t.Errorf("body.startPublishedDate = %q, want about a week ago", body.StartPublishedDate)
	}
}

// TestExaAPITextMode proves content_mode switches the requested excerpt field
// and the field the parser reads.
func TestExaAPITextMode(t *testing.T) {
	eng := exaAPITestEngine(t, map[string]any{"api_key": "k", "content_mode": "text"})

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	var body exaAPIRequestBody
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatalf("request body is not JSON: %v", err)
	}
	if body.Contents.Text == nil || body.Contents.Highlights != nil {
		t.Fatalf("contents = %+v, want text only", body.Contents)
	}
	if body.Moderation {
		t.Error("body.moderation = true, want false for safesearch 0")
	}
	if body.StartPublishedDate != "" {
		t.Errorf("body.startPublishedDate = %q, want it omitted without a time range", body.StartPublishedDate)
	}

	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"results":[{"title":"T","url":"https://example.com/a","text":"<p>full text</p>"}]}`),
	}, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) != 1 {
		t.Fatalf("got %d results, want 1", len(res.Results))
	}
	if got, want := res.Results[0].Content, "full text"; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

// TestExaAPIResponse parses the synthetic payload: highlights joined into one
// snippet, a null publishedDate and a title that carries markup.
func TestExaAPIResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/exaapi.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/exaapi.json is empty")
	}

	eng := exaAPITestEngine(t, nil)
	res, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body},
		&models.SearchQuery{Query: "golang context"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(res.Results))
	}
	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("result %d has no title: %+v", i, r)
		}
		if !strings.HasPrefix(r.URL, "http") {
			t.Errorf("result %d URL = %q, want an absolute http URL", i, r.URL)
		}
		if got := len([]rune(r.Content)); got > exaAPISnippet {
			t.Errorf("result %d content = %d runes, want at most %d", i, got, exaAPISnippet)
		}
	}

	first := res.Results[0]
	if got, want := first.URL, "https://pkg.go.dev/context"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if strings.Contains(first.Content, "Do not store") == false {
		t.Errorf("content = %q, want both highlights joined", first.Content)
	}
	if first.PublishedDate == nil {
		t.Error("first result has no published date")
	}
	if got, want := first.Metadata["favicon"], "https://pkg.go.dev/static/shared/icon/favicon.ico"; got != want {
		t.Errorf("favicon = %q, want %q", got, want)
	}

	if got, want := res.Results[1].Metadata["author"], "Sameer Ajmani"; got != want {
		t.Errorf("second result author = %q, want %q", got, want)
	}
	// A null publishedDate stays a nil date, and a marked-up title is stripped.
	if res.Results[2].PublishedDate != nil {
		t.Errorf("third result date = %v, want nil", res.Results[2].PublishedDate)
	}
	if got, want := res.Results[2].Title, "Context - Go by Example"; got != want {
		t.Errorf("third title = %q, want %q", got, want)
	}
}

// TestExaAPIErrorResponse proves an API error object is reported, not ignored.
func TestExaAPIErrorResponse(t *testing.T) {
	eng := exaAPITestEngine(t, nil)
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"requestId":"abc","error":"Invalid API key","tag":"INVALID_API_KEY"}`),
	}, &models.SearchQuery{Query: "golang"})
	if err == nil {
		t.Fatal("an error envelope was not reported as an error")
	}
	if !strings.Contains(err.Error(), "INVALID_API_KEY") {
		t.Errorf("error = %v, want the API error tag", err)
	}
}

// TestExaAPIEmptyAnswer proves a search without hits is an empty result set.
func TestExaAPIEmptyAnswer(t *testing.T) {
	eng := exaAPITestEngine(t, nil)
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"requestId":"abc","results":[]}`),
	}, &models.SearchQuery{Query: "zzqqxx"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("got %d results, want none", len(res.Results))
	}
}

// TestExaAPIRequestPageTwo proves the engine skips paging it cannot honour.
func TestExaAPIRequestPageTwo(t *testing.T) {
	eng := exaAPITestEngine(t, nil)
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req != nil {
		t.Fatalf("Request returned %q for page 2, want nil", req.URL)
	}
}

// TestExaAPISnippetCap proves the 300 rune budget, ellipsis included.
func TestExaAPISnippetCap(t *testing.T) {
	clipped := exaAPIClip(strings.Repeat("é", 400), exaAPISnippet)
	if got := len([]rune(clipped)); got != exaAPISnippet {
		t.Errorf("clipped content = %d runes, want %d", got, exaAPISnippet)
	}
}

// TestExaAPILive queries the API with a real key. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 and EXA_API_KEY are set.
func TestExaAPILive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 and EXA_API_KEY to query the live Exa API")
	}
	key := strings.TrimSpace(os.Getenv("EXA_API_KEY"))
	if key == "" {
		t.Skip("set EXA_API_KEY to query the live Exa API")
	}
	eng, err := engine.New(config.EngineConfig{
		Name:   "exaapi",
		Engine: "exaapi",
		Extra:  map[string]any{"api_key": key},
	})
	if err != nil {
		t.Fatalf("engine.New(exaapi): %v", err)
	}

	q := &models.SearchQuery{Query: "golang context", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("exaapi: Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("exaapi: live request: %v", err)
	}
	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("exaapi: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("exaapi: live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("exaapi: live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("exaapi live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
