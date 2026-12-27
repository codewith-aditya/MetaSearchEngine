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

// wolframAlphaAPIFixtureEndpoint is the call the saved document documents:
// "integrate x^2 dx" against the v2 full-results endpoint.
//
// The fixture is **synthetic**: it is written from the XML shape the
// Wolfram|Alpha Full Results API documents (queryresult/pod/subpod/plaintext/img
// plus the primary pod flag and the sources block) and from the XPath set
// SearXNG's wolframalpha_api.py reads. api.wolframalpha.com is reachable from
// the development host — a request without a valid appid is answered with
// HTTP 401 and `<error status="401" message="Invalid appid"/>` — but no AppID
// was available, so no real answer could be captured. The document keeps the
// shapes the parser must survive: a primary pod, a pod whose text is only an
// image alt, a pod with an empty plaintext, a pod with two subpods, and an
// XML-escaped image URL.
const wolframAlphaAPIFixtureEndpoint = "https://api.wolframalpha.com/v2/query?appid=DEMO&input=integrate+x%5E2+dx"

func wolframAlphaAPITestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:   "wolframalpha_api",
		Engine: "wolframalpha_api",
		Extra:  map[string]any{"app_id": "TEST-APPID"},
	})
	if err != nil {
		t.Fatalf("engine.New(wolframalpha_api): %v", err)
	}
	return eng
}

// TestWolframAlphaAPIMissingKey proves the AppID is read from the settings entry
// and that its absence is a clear error.
func TestWolframAlphaAPIMissingKey(t *testing.T) {
	_, err := engine.New(config.EngineConfig{Name: "wolframalpha_api", Engine: "wolframalpha_api"})
	if err == nil {
		t.Fatal("engine.New(wolframalpha_api) without app_id succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "app_id") {
		t.Fatalf("error = %v, want it to name the missing app_id option", err)
	}
}

func TestWolframAlphaAPIRequest(t *testing.T) {
	eng := wolframAlphaAPITestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "  integrate   x^2 dx ", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request URL %q: %v", req.URL, err)
	}
	if got, want := parsed.Host, "api.wolframalpha.com"; got != want {
		t.Errorf("host = %q, want %q", got, want)
	}
	if got, want := parsed.Path, "/v2/query"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	params := parsed.Query()
	for key, want := range map[string]string{
		"appid":  "TEST-APPID",
		"input":  "integrate x^2 dx",
		"format": "plaintext,image",
	} {
		if got := params.Get(key); got != want {
			t.Errorf("query param %s = %q, want %q", key, got, want)
		}
	}
	if got, want := req.Header.Get("Referer"), "https://www.wolframalpha.com/input?i=integrate+x%5E2+dx"; got != want {
		t.Errorf("Referer = %q, want %q", got, want)
	}
}

// TestWolframAlphaAPIResponse parses the synthetic document: one result per pod,
// the primary pod first, and an infobox carrying the whole answer.
func TestWolframAlphaAPIResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/wolframalpha_api.xml")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/wolframalpha_api.xml is empty")
	}

	eng := wolframAlphaAPITestEngine(t)
	res, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body},
		&models.SearchQuery{Query: "integrate x^2 dx"})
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
		if got := len([]rune(r.Content)); got > wolframAlphaSnippet {
			t.Errorf("result %d content = %d runes, want at most %d", i, got, wolframAlphaSnippet)
		}
	}

	// The primary pod ("Indefinite integral") leads, ahead of the Input pod.
	first := res.Results[0]
	if got, want := first.Title, "Indefinite integral — integrate x^2 dx"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if got, want := first.Content, "x^3/3 + constant"; got != want {
		t.Errorf("first content = %q, want %q", got, want)
	}
	if got, want := first.URL, "https://www.wolframalpha.com/input?i=integrate+x%5E2+dx"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Metadata["pod"], "Indefinite integral"; got != want {
		t.Errorf("first pod = %q, want %q", got, want)
	}

	// The image-only pod falls back to the alt text and exposes the picture.
	var plot *models.Result
	for i := range res.Results {
		if res.Results[i].Metadata["pod"] == "Plot" {
			plot = &res.Results[i]
		}
	}
	if plot == nil {
		t.Fatal("the Plot pod did not become a result")
	}
	if got, want := plot.Content, "plot of x^3/3"; got != want {
		t.Errorf("plot content = %q, want the image alt %q", got, want)
	}
	if !strings.HasPrefix(plot.ImgSrc, "https://www6b3.wolframalpha.com/Calculate/MSP/") {
		t.Errorf("plot ImgSrc = %q, want the pod image", plot.ImgSrc)
	}

	if len(res.Infoboxes) != 1 {
		t.Fatalf("got %d infoboxes, want 1", len(res.Infoboxes))
	}
	box := res.Infoboxes[0]
	if len(box.Attributes) < 5 {
		t.Errorf("infobox has %d attributes, want one per pod", len(box.Attributes))
	}
	if got, want := box.Attributes[0].Label, "Input interpretation"; got != want {
		t.Errorf("first attribute label = %q, want %q", got, want)
	}
	if len(box.URLs) != 1 || !strings.HasPrefix(box.URLs[0].URL, "https://www.wolframalpha.com/input?") {
		t.Errorf("infobox URLs = %+v, want the Wolfram|Alpha page", box.URLs)
	}
}

// TestWolframAlphaAPIUninterpretable proves success="false" is an empty answer,
// exactly like SearXNG's failure XPath, and not an engine error.
func TestWolframAlphaAPIUninterpretable(t *testing.T) {
	eng := wolframAlphaAPITestEngine(t)
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<?xml version='1.0'?><queryresult success='false' error='false' numpods='0'></queryresult>`),
	}, &models.SearchQuery{Query: "asdfghjkl"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("got %d results, want none", len(res.Results))
	}
	if len(res.Infoboxes) != 0 {
		t.Fatalf("got %d infoboxes, want none", len(res.Infoboxes))
	}
}

// TestWolframAlphaAPIErrorDocument proves the rejected-request root element is
// reported as an error with its message.
func TestWolframAlphaAPIErrorDocument(t *testing.T) {
	eng := wolframAlphaAPITestEngine(t)
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 401,
		Body:       []byte(`<?xml version="1.0" encoding="UTF-8"?><error status="401" message="Invalid appid"></error>`),
	}, &models.SearchQuery{Query: "2+2"})
	if err == nil {
		t.Fatal("an <error> document was not reported as an error")
	}
	if !strings.Contains(err.Error(), "Invalid appid") {
		t.Errorf("error = %v, want the API message", err)
	}
}

// TestWolframAlphaAPIRejectsMarkup proves a non-API document (an HTML error
// page) is an error rather than an empty answer.
func TestWolframAlphaAPIRejectsMarkup(t *testing.T) {
	eng := wolframAlphaAPITestEngine(t)
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<!doctype html><html><body>Forbidden</body></html>`),
	}, &models.SearchQuery{Query: "2+2"})
	if err == nil {
		t.Fatal("an HTML page was not reported as an error")
	}
}

// TestWolframAlphaAPISnippetCap proves the 300 rune budget, ellipsis included.
func TestWolframAlphaAPISnippetCap(t *testing.T) {
	clipped := wolframAlphaClip(strings.Repeat("é", 400), wolframAlphaSnippet)
	if got := len([]rune(clipped)); got != wolframAlphaSnippet {
		t.Errorf("clipped content = %d runes, want %d", got, wolframAlphaSnippet)
	}
}

// TestWolframAlphaAPILive asks a real question with a real AppID. It is skipped
// unless METASUCHERENGINE_LIVE_TESTS=1 and WOLFRAMALPHA_APP_ID are set.
func TestWolframAlphaAPILive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 and WOLFRAMALPHA_APP_ID to query the live Wolfram|Alpha API")
	}
	appID := strings.TrimSpace(os.Getenv("WOLFRAMALPHA_APP_ID"))
	if appID == "" {
		t.Skip("set WOLFRAMALPHA_APP_ID to query the live Wolfram|Alpha API")
	}
	eng, err := engine.New(config.EngineConfig{
		Name:   "wolframalpha_api",
		Engine: "wolframalpha_api",
		Extra:  map[string]any{"app_id": appID},
	})
	if err != nil {
		t.Fatalf("engine.New(wolframalpha_api): %v", err)
	}

	q := &models.SearchQuery{Query: "integrate x^2 dx", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("wolframalpha_api: Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("wolframalpha_api: live request: %v", err)
	}
	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("wolframalpha_api: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("wolframalpha_api: live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("wolframalpha_api: live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("wolframalpha_api live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
