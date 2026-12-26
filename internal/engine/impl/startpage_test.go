package impl

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

func newStartpageEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "startpage", Engine: "startpage"})
	if err != nil {
		t.Fatalf("engine.New(startpage): %v", err)
	}
	return eng
}

func startpageFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return body
}

// TestStartpageResponse parses testdata/startpage.html, the real response of a
// POST to https://www.startpage.com/sp/search?query=golang+concurrency captured
// after solving Startpage's Anubis proof-of-work challenge by hand. The hits
// live in the React hydration payload, not in the markup.
func TestStartpageResponse(t *testing.T) {
	eng := newStartpageEngine(t)
	if info := eng.Info(); info.Shortcut != "sp" || info.Paging || info.TimeRange {
		t.Fatalf("unexpected info: %+v", info)
	}

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://www.startpage.com/sp/search",
		Body:       startpageFixture(t, "startpage.html"),
	}, &models.SearchQuery{Query: "golang concurrency", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(out.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(out.Results))
	}
	if len(out.Results) != 10 {
		t.Errorf("got %d results, want the 10 web hits of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if strings.TrimSpace(res.Title) == "" {
			t.Errorf("result %d (%s): empty title", i, res.URL)
		}
		if strings.TrimSpace(res.URL) == "" {
			t.Errorf("result %d (%q): empty URL", i, res.Title)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: URL %q does not start with http", i, res.URL)
		}
		if strings.ContainsAny(res.Title, "<>") {
			t.Errorf("result %d: title still carries markup: %q", i, res.Title)
		}
		if res.Engine != "startpage" {
			t.Errorf("result %d: engine = %q", i, res.Engine)
		}
	}

	if got, want := out.Results[0].URL, "https://go.dev/tour/concurrency/11"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got := out.Results[0].Title; got != "A Tour of Go, Concurrency - The Go Programming Language" {
		t.Errorf("first title = %q", got)
	}
	if out.Results[0].Content == "" {
		t.Error("first result has no content")
	}
	// Ads are a separate region; none of them may leak into the results.
	for i, res := range out.Results {
		if strings.Contains(res.URL, "startpage.com") {
			t.Errorf("result %d looks like an ad/redirect: %q", i, res.URL)
		}
	}
}

// TestStartpagePublishedDate covers the "13 Jun 2023 ... " stamp Startpage puts
// in front of some snippets.
func TestStartpagePublishedDate(t *testing.T) {
	content, published := startpagePublishedDate("13 Jun 2023 ... Best practices for concurrency")
	if published == nil {
		t.Fatal("expected a published date")
	}
	if got := published.Format("2006-01-02"); got != "2023-06-13" {
		t.Errorf("published = %q, want 2023-06-13", got)
	}
	if content != "Best practices for concurrency" {
		t.Errorf("content = %q", content)
	}

	content, published = startpagePublishedDate("no date in this snippet")
	if published != nil || content != "no date in this snippet" {
		t.Errorf("content = %q, published = %v", content, published)
	}
}

// TestStartpageChallenge verifies the Anubis wall is reported, not swallowed.
func TestStartpageChallenge(t *testing.T) {
	eng := newStartpageEngine(t)

	body := []byte(`<!DOCTYPE html><html><head>` +
		`<script id="anubis_challenge" type="application/json">{"rules":{"algorithm":"fast","difficulty":4}}</script>` +
		`</head><body>Making sure you are not a bot.</body></html>`)
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://www.startpage.com/sp/search",
		Body:       body,
	}, &models.SearchQuery{Query: "golang"})
	if err == nil || !strings.Contains(err.Error(), "CAPTCHA") {
		t.Fatalf("error = %v, want a CAPTCHA error", err)
	}

	// A redirect to /sp/captcha is the other way Startpage says "no".
	_, err = eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://www.startpage.com/sp/captcha",
		Body:       []byte(`<html><body>captcha</body></html>`),
	}, &models.SearchQuery{Query: "golang"})
	if err == nil || !strings.Contains(err.Error(), "CAPTCHA") {
		t.Fatalf("error = %v, want a CAPTCHA error", err)
	}
}

func TestStartpageRequest(t *testing.T) {
	eng := newStartpageEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{
		Query: "golang concurrency", PageNo: 4, SafeSearch: 2,
	})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req.Method != http.MethodPost {
		t.Errorf("method = %q, want POST", req.Method)
	}
	if req.URL != "https://www.startpage.com/sp/search" {
		t.Errorf("URL = %q", req.URL)
	}
	if req.Form == nil {
		t.Fatal("no form")
	}
	for field, want := range map[string]string{
		"query":   "golang concurrency",
		"cat":     "web",
		"t":       "device",
		"qsr":     "all",
		"qadf":    "heavy",
		"lui":     "english",
		"abe":     "1",
		"segment": "startpage.udog",
	} {
		if got := req.Form.Get(field); got != want {
			t.Errorf("form %s = %q, want %q", field, got, want)
		}
	}
	// Paging is not supported, so the page number must not leak into the form.
	if got := req.Form.Get("page"); got != "" {
		t.Errorf("form page = %q, want it to be absent", got)
	}
	if got := req.Form.Get("with_date"); got != "" {
		t.Errorf("form with_date = %q, want it to be absent", got)
	}

	prefs := req.Cookies["preferences"]
	for _, want := range []string{"enable_post_methodEEE1", "disable_family_filterEEEheavy", "lang_homepageEEEs/device/en/"} {
		if !strings.Contains(prefs, want) {
			t.Errorf("preferences cookie %q is missing %q", prefs, want)
		}
	}
	if got := len(strings.Split(prefs, "N1N")); got != 14 {
		t.Errorf("preferences cookie has %d pairs, want 14", got)
	}

	if got := req.Header.Get("Origin"); got != "https://www.startpage.com" {
		t.Errorf("Origin = %q", got)
	}
}
