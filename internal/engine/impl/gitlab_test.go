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

// glFixtureEndpoint is the live call testdata/gitlab.json was captured from:
// https://gitlab.com/api/v4/projects?search=golang&order_by=star_count&sort=desc&per_page=20&page=1
const glFixtureEndpoint = "https://gitlab.com/api/v4/projects?search=golang&order_by=star_count&sort=desc&per_page=20&page=1"

func newGitlabForTest(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "gitlab",
		Engine:     "gitlab",
		Shortcut:   "gl",
		Categories: []string{"it", "repos"},
	})
	if err != nil {
		t.Fatalf("engine.New(gitlab): %v", err)
	}
	return eng
}

func TestGitlabResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/gitlab.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := newGitlabForTest(t)
	resp := &netx.Response{StatusCode: 200, Body: body, URL: glFixtureEndpoint}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(out.Results) < 3 {
		t.Fatalf("Response returned %d results, want >= 3", len(out.Results))
	}
	for i, res := range out.Results {
		if strings.TrimSpace(res.Title) == "" {
			t.Errorf("result %d (%s): empty title", i, res.URL)
		}
		if strings.TrimSpace(res.URL) == "" {
			t.Errorf("result %d (%q): empty URL", i, res.Title)
			continue
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: URL %q does not start with http", i, res.URL)
		}
		if strings.TrimSpace(res.Content) == "" {
			t.Errorf("result %d (%s): empty content", i, res.URL)
		}
		if res.Engine != "gitlab" {
			t.Errorf("result %d: engine %q, want gitlab", i, res.Engine)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d (%s): missing PublishedDate", i, res.URL)
		}
	}

	// The fixture holds 20 projects, all with a web_url and a name.
	if len(out.Results) != 20 {
		t.Errorf("parsed %d results, want 20 (one per project)", len(out.Results))
	}

	byURL := map[string]models.Result{}
	for _, res := range out.Results {
		byURL[res.URL] = res
	}

	top, ok := byURL["https://gitlab.com/shackra/goimapnotify"]
	if !ok {
		t.Fatalf("missing https://gitlab.com/shackra/goimapnotify, parsed %d results", len(out.Results))
	}
	if top.Title != "goimapnotify" {
		t.Errorf("title %q, want goimapnotify (project name)", top.Title)
	}
	for _, want := range []string{"63 stars", "91 forks", "Execute scripts on IMAP mailbox changes"} {
		if !strings.Contains(top.Content, want) {
			t.Errorf("content %q misses %q", top.Content, want)
		}
	}

	// description is null for this project, the counters must still be there.
	noDesc, ok := byURL["https://gitlab.com/twn-youtube/golang-crash-course"]
	if !ok {
		t.Fatal("missing https://gitlab.com/twn-youtube/golang-crash-course")
	}
	if strings.TrimSpace(noDesc.Content) == "" {
		t.Errorf("project without description: empty content")
	}
	if !strings.Contains(noDesc.Content, "13 stars") {
		t.Errorf("project without description: content %q misses the star count", noDesc.Content)
	}
}

func TestGitlabRequest(t *testing.T) {
	eng := newGitlabForTest(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req.Method != "GET" {
		t.Errorf("method %q, want GET", req.Method)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request URL %q: %v", req.URL, err)
	}
	if u.Host != "gitlab.com" || u.Path != "/api/v4/projects" {
		t.Errorf("endpoint %s://%s%s, want https://gitlab.com/api/v4/projects", u.Scheme, u.Host, u.Path)
	}
	want := map[string]string{
		"search":   "golang",
		"order_by": "star_count",
		"sort":     "desc",
		"per_page": "20",
		"page":     "2",
	}
	args := u.Query()
	for key, value := range want {
		if got := args.Get(key); got != value {
			t.Errorf("%s=%q, want %q", key, got, value)
		}
	}

	// PageNo is 1-based and defaults to the first page.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Request(default page): %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request URL %q: %v", req.URL, err)
	}
	if got := u.Query().Get("page"); got != "1" {
		t.Errorf("page=%q, want 1", got)
	}
}

// TestGitlabLive runs Request and Response against the real GitLab API.
// It stays out of `go test ./...` unless METASUCHERENGINE_LIVE_TESTS=1.
func TestGitlabLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to run live engine tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	eng := newGitlabForTest(t)
	client := netx.NewClient(config.Outgoing{EnableHTTP2: true, MaxRequestTimeout: 8})

	q := &models.SearchQuery{Query: "golang", PageNo: 1}
	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	resp, err := client.Do(ctx, req)
	if err != nil {
		t.Fatalf("live request %s: %v", req.URL, err)
	}
	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("live response returned %d results, want >= 3", len(out.Results))
	}
	t.Logf("%s -> %d results, first %q %s", req.URL, len(out.Results), out.Results[0].Title, out.Results[0].URL)
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") || res.PublishedDate == nil {
			t.Errorf("result %d incomplete: %+v", i, res)
		}
	}
}
