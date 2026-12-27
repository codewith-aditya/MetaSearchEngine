// SPDX-License-Identifier: AGPL-3.0-or-later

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

// braveAPIFixtureEndpoint is the call the saved payload documents: page 1 of
// "golang context" against the Brave Search API.
//
// The fixture is **synthetic**: it is written from the response shape the API
// documentation and SearXNG's braveapi.py describe (web.results[] with title,
// url, description, page_age, age, profile, thumbnail and meta_url). The API
// endpoint itself is reachable from the development host, but every call
// without a subscribed token is answered with HTTP 422 and an error object, so
// no result payload could be captured. Nothing below pretends to be a live
// capture.
const braveAPIFixtureEndpoint = "https://api.search.brave.com/res/v1/web/search?q=golang+context&count=20&offset=0"

func braveAPITestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:   "braveapi",
		Engine: "braveapi",
		Extra:  map[string]any{"api_key": "test-subscription-token"},
	})
	if err != nil {
		t.Fatalf("engine.New(braveapi): %v", err)
	}
	return eng
}

// TestBraveAPIMissingKey proves the credential is read from the settings entry
// and that its absence is a clear error, not a request without a token.
func TestBraveAPIMissingKey(t *testing.T) {
	_, err := engine.New(config.EngineConfig{Name: "braveapi", Engine: "braveapi"})
	if err == nil {
		t.Fatal("engine.New(braveapi) without api_key succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "api_key") {
		t.Fatalf("error = %v, want it to name the missing api_key option", err)
	}
}

func TestBraveAPIRequest(t *testing.T) {
	eng := braveAPITestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{
		Query:      "  golang   context ",
		PageNo:     2,
		TimeRange:  "week",
		SafeSearch: 1,
	})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for a supported page")
	}
	if got, want := req.Header.Get("X-Subscription-Token"), "test-subscription-token"; got != want {
		t.Errorf("X-Subscription-Token = %q, want %q", got, want)
	}
	if got := req.Header.Get("Accept"); got != "application/json" {
		t.Errorf("Accept = %q, want application/json", got)
	}

	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request URL %q: %v", req.URL, err)
	}
	if got, want := parsed.Host, "api.search.brave.com"; got != want {
		t.Errorf("host = %q, want %q", got, want)
	}
	if got, want := parsed.Path, "/res/v1/web/search"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	params := parsed.Query()
	for key, want := range map[string]string{
		"q":                "golang context",
		"count":            "20",
		"offset":           "1",
		"time_range":       "past_week",
		"safesearch":       "moderate",
		"text_decorations": "false",
	} {
		if got := params.Get(key); got != want {
			t.Errorf("query param %s = %q, want %q", key, got, want)
		}
	}
}

// TestBraveAPIRequestBeyondMaxPage proves paging past the cap skips the engine
// instead of asking the API for a window it does not serve.
func TestBraveAPIRequestBeyondMaxPage(t *testing.T) {
	eng := braveAPITestEngine(t)
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "x", PageNo: braveAPIMaxPage + 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req != nil {
		t.Fatalf("Request returned %q for page %d, want nil", req.URL, braveAPIMaxPage+1)
	}
}

// TestBraveAPIResponse parses the synthetic payload, which carries the shapes
// the parser has to survive: an HTML decorated description, an absolute
// page_age, a humanized age without a date, a thumbnail flagged as a logo and a
// hit that has no thumbnail at all.
func TestBraveAPIResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/braveapi.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/braveapi.json is empty")
	}

	eng := braveAPITestEngine(t)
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
		if r.Engine != "braveapi" {
			t.Errorf("result %d engine = %q, want braveapi", i, r.Engine)
		}
		if got := len([]rune(r.Content)); got > braveAPISnippet+1 {
			t.Errorf("result %d content = %d runes, want at most %d", i, got, braveAPISnippet)
		}
	}

	first := res.Results[0]
	if got, want := first.URL, "https://pkg.go.dev/context"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if strings.Contains(first.Content, "<strong>") {
		t.Errorf("content kept the HTML markup: %q", first.Content)
	}
	if !strings.Contains(first.Content, "Context type") {
		t.Errorf("content = %q, want the stripped description", first.Content)
	}
	if first.PublishedDate == nil {
		t.Error("first result has no published date, want the parsed page_age")
	}
	if got, want := first.ThumbnailSrc, "https://imgs.search.brave.com/thumb/pkg-go-dev-context"; got != want {
		t.Errorf("thumbnail = %q, want %q", got, want)
	}
	if got, want := first.Metadata["site"], "pkg.go.dev"; got != want {
		t.Errorf("site = %q, want %q", got, want)
	}

	// hit 2 carries a logo, not a page preview.
	if got := res.Results[1].ThumbnailSrc; got != "" {
		t.Errorf("logo thumbnail = %q, want it dropped", got)
	}
	// hit 3 has no page_age, only a year: the date stays empty, the age label
	// is kept as metadata.
	if res.Results[2].PublishedDate != nil {
		t.Errorf("third result date = %v, want nil for a year-only age", res.Results[2].PublishedDate)
	}
	if got, want := res.Results[2].Metadata["age"], "2023"; got != want {
		t.Errorf("third result age = %q, want %q", got, want)
	}
}

// TestBraveAPIErrorResponse proves an API error envelope is reported as an
// engine failure instead of an empty answer.
func TestBraveAPIErrorResponse(t *testing.T) {
	eng := braveAPITestEngine(t)
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body: []byte(`{"type":"ErrorResponse","error":{"code":"SUBSCRIPTION_TOKEN_INVALID",` +
			`"detail":"The provided subscription token is invalid.","status":401}}`),
	}, &models.SearchQuery{Query: "golang"})
	if err == nil {
		t.Fatal("an error envelope was not reported as an error")
	}
	if !strings.Contains(err.Error(), "SUBSCRIPTION_TOKEN_INVALID") {
		t.Errorf("error = %v, want the API error code", err)
	}
}

// TestBraveAPIEmptyAnswer proves a search without hits is an empty result set,
// not an error.
func TestBraveAPIEmptyAnswer(t *testing.T) {
	eng := braveAPITestEngine(t)
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"type":"search","web":{"type":"search","results":[]}}`),
	}, &models.SearchQuery{Query: "zzqqxx"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("got %d results, want none", len(res.Results))
	}
}

// TestBraveAPISnippetCap proves the 300 rune budget, ellipsis included.
func TestBraveAPISnippetCap(t *testing.T) {
	clipped := braveAPIClip(strings.Repeat("é", 400), braveAPISnippet)
	if got := len([]rune(clipped)); got != braveAPISnippet {
		t.Errorf("clipped content = %d runes, want %d", got, braveAPISnippet)
	}
	if !strings.HasSuffix(clipped, "…") {
		t.Errorf("clipped content = %q, want a trailing ellipsis", clipped)
	}
}

// TestBraveAPILive queries the API with a real subscription token. It is skipped
// unless METASUCHERENGINE_LIVE_TESTS=1 and BRAVE_API_KEY are set, so
// `go test ./...` stays offline and deterministic.
func TestBraveAPILive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 and BRAVE_API_KEY to query the live Brave Search API")
	}
	key := strings.TrimSpace(os.Getenv("BRAVE_API_KEY"))
	if key == "" {
		t.Skip("set BRAVE_API_KEY to query the live Brave Search API")
	}
	eng, err := engine.New(config.EngineConfig{
		Name:   "braveapi",
		Engine: "braveapi",
		Extra:  map[string]any{"api_key": key},
	})
	if err != nil {
		t.Fatalf("engine.New(braveapi): %v", err)
	}

	q := &models.SearchQuery{Query: "golang context", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("braveapi: Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("braveapi: live request: %v", err)
	}
	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("braveapi: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("braveapi: live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("braveapi: live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("braveapi live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
