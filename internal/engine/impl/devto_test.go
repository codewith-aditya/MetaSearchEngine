package impl

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// devtoFixture loads the saved live answer to tag=golang (2026-12-26).
func devtoFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "devto.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

func TestDevtoInfo(t *testing.T) {
	info := newDevtoEngine(config.EngineConfig{Name: "devto", Engine: "devto"}).Info()
	if info.Key != "devto" || info.Shortcut != "dt" {
		t.Fatalf("key/shortcut = %q/%q, want devto/dt", info.Key, info.Shortcut)
	}
	want := map[string]bool{models.CategoryIT: true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}

	if _, err := engine.New(config.EngineConfig{Name: "devto", Engine: "devto"}); err != nil {
		t.Fatalf("engine.New(devto): %v", err)
	}
}

func TestDevtoRequest(t *testing.T) {
	eng := newDevtoEngine(config.EngineConfig{Name: "devto", Engine: "devto"})

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, devtoAPIURL+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, devtoAPIURL+"?")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"tag":      "golang",
		"per_page": "20",
		"page":     "1",
	} {
		if got := parsed.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if accept := req.Header.Get("Accept"); accept != "application/json" {
		t.Errorf("Accept = %q, want application/json", accept)
	}

	// The API only knows tags: a multi-word query has to become the single
	// lower-case token dev.to would have filed the posts under.
	for query, want := range map[string]string{
		"Machine Learning": "machinelearning",
		"  Rust  ":         "rust",
		"C++":              "c++",
		"web-dev!":         "web-dev",
	} {
		req, err = eng.Request(context.Background(), &models.SearchQuery{Query: query})
		if err != nil {
			t.Fatalf("Request(%q): %v", query, err)
		}
		if req == nil {
			t.Fatalf("Request(%q) returned nil", query)
		}
		if parsed, err = url.Parse(req.URL); err != nil {
			t.Fatalf("parse request url: %v", err)
		}
		if got := parsed.Query().Get("tag"); got != want {
			t.Errorf("tag for %q = %q, want %q", query, got, want)
		}
	}

	// Page two is a page argument, and the last page is the last one asked for.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if parsed, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := parsed.Query().Get("page"); got != "2" {
		t.Errorf("page = %q, want 2", got)
	}

	// Nothing tag-shaped left, or past the last page: opt out.
	for _, query := range []*models.SearchQuery{
		{Query: "!!! ... ???"},
		{Query: "golang", PageNo: devtoMaxPage + 1},
	} {
		req, err = eng.Request(context.Background(), query)
		if err != nil {
			t.Fatalf("Request(%q, page %d): %v", query.Query, query.PageNo, err)
		}
		if req != nil {
			t.Errorf("Request(%q, page %d) = %q, want nil", query.Query, query.PageNo, req.URL)
		}
	}
}

func TestDevtoResponse(t *testing.T) {
	eng := newDevtoEngine(config.EngineConfig{Name: "devto", Engine: "devto"})
	resp := &netx.Response{
		StatusCode: 200,
		URL:        devtoAPIURL + "?tag=golang&per_page=20&page=1",
		Body:       devtoFixture(t),
	}

	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	if len(out.Results) != 7 {
		t.Errorf("results = %d, want the 7 articles of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://dev.to/") {
			t.Errorf("result %d: url %q is not a dev.to permalink", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if runes := len([]rune(res.Content)); runes > devtoSnippetRunes {
			t.Errorf("result %d: snippet is %d runes, want at most %d", i, runes, devtoSnippetRunes)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d (%s): published date not parsed from published_at", i, res.URL)
		}
		if res.Engine != "devto" {
			t.Errorf("result %d: engine = %q, want devto", i, res.Engine)
		}
	}

	// Pinning the top hit catches a renamed JSON field.
	first := out.Results[0]
	if !strings.HasPrefix(first.Title, "What Actually Happens When a Domain Gets Hijacked") {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://dev.to/adambg/what-actually-happens-when-a-domain-gets-hijacked-and-why-i-built-a-go-service-to-watch-for-it-262k" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "compromised registrar account") {
		t.Errorf("first content = %q, want the description", first.Content)
	}
	if got := first.PublishedDate.UTC().Format(time.RFC3339); got != "2026-07-11T16:02:32Z" {
		t.Errorf("first published = %q, want 2026-07-11T16:02:32Z", got)
	}
	if first.Metadata["author"] != "Adam Ben-Gur" {
		t.Errorf("first author = %q", first.Metadata["author"])
	}
	if first.Metadata["tags"] != "golang, php, buildinpublic, mongodb" {
		t.Errorf("first tags = %q", first.Metadata["tags"])
	}
	if first.Metadata["reading_time"] != "5" {
		t.Errorf("first reading_time = %q", first.Metadata["reading_time"])
	}

	// A post with cover art carries it as the thumbnail.
	var illustrated *models.Result
	for i := range out.Results {
		if out.Results[i].ThumbnailSrc != "" {
			illustrated = &out.Results[i]
			break
		}
	}
	if illustrated == nil {
		t.Fatal("no article with cover art in the fixture")
	}
	if !strings.HasPrefix(illustrated.ThumbnailSrc, "http") {
		t.Errorf("thumbnail = %q, want an absolute URL", illustrated.ThumbnailSrc)
	}
}

func TestDevtoResponseEdgeCases(t *testing.T) {
	eng := newDevtoEngine(config.EngineConfig{Name: "devto", Engine: "devto"})

	// An unknown tag is an empty array, not an error.
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        devtoAPIURL,
		Body:       []byte(`[]`),
	}, &models.SearchQuery{Query: "zqxjvbnmplokij"})
	if err != nil {
		t.Fatalf("Response on empty answer: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("results = %d, want 0", len(out.Results))
	}

	// A long description is capped, an empty one falls back to the counters, and
	// a row without a title is dropped.
	long := strings.Repeat("gopher ", 80)
	out, err = eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        devtoAPIURL,
		Body: []byte(`[
			{"title":"Long","description":"` + long + `","url":"https://dev.to/a/long-1","published_at":"2026-01-02T03:04:05Z","tag_list":["go"]},
			{"title":"No description","url":"https://dev.to/a/short-2","reading_time_minutes":3,"tag_list":["go","testing"]},
			{"title":"","url":"https://dev.to/a/untitled-3","description":"dropped"}
		]`),
	}, &models.SearchQuery{Query: "go"})
	if err != nil {
		t.Fatalf("Response on synthetic body: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("results = %d, want the untitled row dropped", len(out.Results))
	}
	if runes := len([]rune(out.Results[0].Content)); runes != devtoSnippetRunes {
		t.Errorf("capped snippet is %d runes, want %d", runes, devtoSnippetRunes)
	}
	if !strings.HasSuffix(out.Results[0].Content, "…") {
		t.Errorf("capped snippet = %q, want a marked cut", out.Results[0].Content)
	}
	if out.Results[1].Content != "3 min read · go, testing" {
		t.Errorf("fallback snippet = %q, want the reading time and tags", out.Results[1].Content)
	}
	if out.Results[1].PublishedDate != nil {
		t.Errorf("published = %v, want nil when published_at is absent", out.Results[1].PublishedDate)
	}

	// An error object is a parse error, not an empty page.
	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        devtoAPIURL,
		Body:       []byte(`{"error":"Not Found","status":404}`),
	}, &models.SearchQuery{Query: "golang"}); err == nil {
		t.Error("Response on an error object: err = nil, want a parse error")
	}
}
