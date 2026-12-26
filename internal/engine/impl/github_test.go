package impl

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// githubFixture loads a saved live response from testdata/.
func githubFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	if len(body) == 0 {
		t.Fatalf("fixture %s is empty", name)
	}
	return body
}

// newGithub builds the engine through the registry, so the test also covers
// registration and the settings mapping.
func newGithub(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "github",
		Engine:     "github",
		Shortcut:   "gh",
		Categories: []string{"it", "repos"},
	})
	if err != nil {
		t.Fatalf("engine.New(github): %v", err)
	}
	return eng
}

func TestGithubInfo(t *testing.T) {
	info := newGithub(t).Info()
	if info.Key != "github" {
		t.Errorf("key = %q, want %q", info.Key, "github")
	}
	if info.Shortcut != "gh" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "gh")
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	want := map[string]bool{"it": true, "repos": true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestGithubRequest(t *testing.T) {
	eng := newGithub(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "go http client", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, githubSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, githubSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	args := u.Query()
	for key, want := range map[string]string{
		"q":        "go http client",
		"sort":     "stars",
		"order":    "desc",
		"per_page": "10",
		"page":     "2",
	} {
		if got := args.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestGithubResponse(t *testing.T) {
	eng := newGithub(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        githubSearchURL + "?q=golang",
		Body:       githubFixture(t, "github.json"),
	}

	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if res.URL == "" {
			t.Errorf("result %d: empty url", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q does not start with http", i, res.URL)
		}
		if res.Engine != "github" {
			t.Errorf("result %d: engine = %q, want github", i, res.Engine)
		}
	}

	// The fixture is the live answer to q=golang&sort=stars, so the top hit is
	// pinned: a regression in field names shows up as a wrong first result.
	first := out.Results[0]
	if first.Title != "practical-tutorials/project-based-learning" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://github.com/practical-tutorials/project-based-learning" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "stars") {
		t.Errorf("first content = %q, want the star count in the snippet", first.Content)
	}
	if first.PublishedDate == nil {
		t.Error("first result: PublishedDate not parsed from updated_at")
	}
}

func TestGithubResponseRateLimit(t *testing.T) {
	eng := newGithub(t)
	// A refused search can still arrive as 200 with a message instead of items.
	body := []byte(`{"message":"API rate limit exceeded for 203.0.113.7.","documentation_url":"https://docs.github.com/rest"}`)
	_, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: githubSearchURL, Body: body}, &models.SearchQuery{Query: "golang"})
	if err == nil {
		t.Fatal("Response accepted a rate-limit message, want an error")
	}
	if !strings.Contains(err.Error(), "rate limit") {
		t.Errorf("error = %v, want the API message", err)
	}
}
