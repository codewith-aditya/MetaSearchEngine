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

// discourseFixture loads the saved live answer of meta.discourse.org to
// query=golang (2026-12-26).
func discourseFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "discourse.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

func TestDiscourseInfo(t *testing.T) {
	info := newDiscourseEngine(config.EngineConfig{Name: "discourse", Engine: "discourse"}).Info()
	if info.Key != "discourse" || info.Shortcut != "dc" {
		t.Fatalf("key/shortcut = %q/%q, want discourse/dc", info.Key, info.Shortcut)
	}
	want := map[string]bool{models.CategorySocialMedia: true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
	// search.json returns one page of hits; ?page=2 is empty.
	if info.Paging {
		t.Error("paging = true, want false (page=2 answers no posts)")
	}
	if info.MaxPage != 1 {
		t.Errorf("max_page = %d, want 1", info.MaxPage)
	}

	if _, err := engine.New(config.EngineConfig{Name: "discourse", Engine: "discourse"}); err != nil {
		t.Fatalf("engine.New(discourse): %v", err)
	}
}

func TestDiscourseRequest(t *testing.T) {
	eng := newDiscourseEngine(config.EngineConfig{Name: "discourse", Engine: "discourse"})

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
	if !strings.HasPrefix(req.URL, discourseDefaultHost+discourseSearchPath+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, discourseDefaultHost+discourseSearchPath+"?")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := parsed.Query().Get("q"); got != "golang" {
		t.Errorf("q = %q, want golang", got)
	}
	if accept := req.Header.Get("Accept"); accept != "application/json" {
		t.Errorf("Accept = %q, want application/json", accept)
	}

	// The forum is configurable, because Discourse powers many independent
	// instances; a trailing slash must not double up in the path.
	other := newDiscourseEngine(config.EngineConfig{
		Name:   "discourse",
		Engine: "discourse",
		Extra:  map[string]any{"base_url": "https://forum.example.org/"},
	})
	req, err = other.Request(context.Background(), &models.SearchQuery{Query: "rust"})
	if err != nil {
		t.Fatalf("Request with base_url: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://forum.example.org"+discourseSearchPath+"?") {
		t.Errorf("url = %q, want the configured host", req.URL)
	}

	// Second page and empty query opt out.
	for _, query := range []*models.SearchQuery{
		{Query: "golang", PageNo: 2},
		{Query: "  "},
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

func TestDiscourseResponse(t *testing.T) {
	eng := newDiscourseEngine(config.EngineConfig{Name: "discourse", Engine: "discourse"})
	resp := &netx.Response{
		StatusCode: 200,
		URL:        discourseDefaultHost + discourseSearchPath + "?q=golang",
		Body:       discourseFixture(t),
	}

	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	if len(out.Results) != 26 {
		t.Errorf("results = %d, want the 26 posts of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q is not absolute", i, res.URL)
		}
		// The link has to land on the reply, not on the topic root.
		if !strings.Contains(res.URL, discourseDefaultHost+"/t/") || strings.Count(strings.TrimPrefix(res.URL, discourseDefaultHost+"/t/"), "/") < 2 {
			t.Errorf("result %d: url %q is not a /t/<slug>/<id>/<post> permalink", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if runes := len([]rune(res.Content)); runes > discourseSnippetRunes {
			t.Errorf("result %d: snippet is %d runes, want at most %d", i, runes, discourseSnippetRunes)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d (%s): published date not parsed from created_at", i, res.URL)
		}
		if res.Engine != "discourse" {
			t.Errorf("result %d: engine = %q, want discourse", i, res.Engine)
		}
	}

	// Pinning the top hit catches a renamed JSON field or a changed join.
	first := out.Results[0]
	if first.Title != "Passing params to delete API method using golang" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://meta.discourse.org/t/passing-params-to-delete-api-method-using-golang/83502/1" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "in Golang, I have created form values") {
		t.Errorf("first content = %q, want the blurb", first.Content)
	}
	// created_at carries fractional seconds, which ParseDate alone misses.
	if got := first.PublishedDate.UTC().Format(time.RFC3339); got != "2018-03-21T18:17:47Z" {
		t.Errorf("first published = %q, want 2018-03-21T18:17:47Z", got)
	}
	if first.Metadata["author"] != "richp10" || first.Metadata["post"] != "1" || first.Metadata["posts"] != "5" {
		t.Errorf("first metadata = %v", first.Metadata)
	}

	// A hit that is a reply keeps its own post number in the URL.
	var reply *models.Result
	for i := range out.Results {
		if out.Results[i].Metadata["post"] == "5" {
			reply = &out.Results[i]
			break
		}
	}
	if reply == nil {
		t.Fatal("no fifth-post hit in the fixture")
	}
	if !strings.HasSuffix(reply.URL, "/250744/5") {
		t.Errorf("reply url = %q, want it to end with /250744/5", reply.URL)
	}
	if reply.PublishedDate == nil || reply.PublishedDate.UTC().Format("2006-01-02") != "2023-01-05" {
		t.Errorf("reply published = %v, want 2023-01-05", reply.PublishedDate)
	}
}

func TestDiscourseResponseEmpty(t *testing.T) {
	eng := newDiscourseEngine(config.EngineConfig{Name: "discourse", Engine: "discourse"})

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        discourseDefaultHost + discourseSearchPath,
		Body:       []byte(`{"posts":[],"topics":[],"users":[],"categories":[],"tags":[]}`),
	}, &models.SearchQuery{Query: "zqxjvbnmplokij"})
	if err != nil {
		t.Fatalf("Response on empty answer: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("results = %d, want 0", len(out.Results))
	}

	// A post whose topic block is missing cannot be titled, so it is dropped
	// rather than shown as a bare link.
	out, err = eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        discourseDefaultHost + discourseSearchPath,
		Body:       []byte(`{"posts":[{"id":1,"topic_id":99,"post_number":1,"blurb":"orphan"}],"topics":[]}`),
	}, &models.SearchQuery{Query: "orphan"})
	if err != nil {
		t.Fatalf("Response on orphan post: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("results = %d, want the untitled hit dropped", len(out.Results))
	}

	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        discourseDefaultHost + discourseSearchPath,
		Body:       []byte("<html>cloudflare</html>"),
	}, &models.SearchQuery{Query: "golang"}); err == nil {
		t.Error("Response on an HTML body: err = nil, want a parse error")
	}
}
