package impl

import (
	"context"
	"encoding/json"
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

// semanticScholarFixture loads the live Graph API answer saved in testdata/.
func semanticScholarFixture(t *testing.T, name string) []byte {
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

// newSemanticScholar builds the engine through the registry.
func newSemanticScholar(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "semantic scholar",
		Engine:     "semantic_scholar",
		Shortcut:   "ss",
		Categories: []string{"science", "scientific publications"},
	})
	if err != nil {
		t.Fatalf("engine.New(semantic_scholar): %v", err)
	}
	return eng
}

func TestSemanticScholarInfo(t *testing.T) {
	info := newSemanticScholar(t).Info()
	if info.Key != "semantic_scholar" {
		t.Errorf("key = %q, want %q", info.Key, "semantic_scholar")
	}
	if info.Shortcut != "ss" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "ss")
	}
	if info.Paging {
		t.Error("paging = true, want false")
	}
	want := map[string]bool{"science": true, "scientific publications": true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestSemanticScholarRequest(t *testing.T) {
	eng := newSemanticScholar(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "crispr cas9"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url %q: %v", req.URL, err)
	}
	if u.Scheme+"://"+u.Host+u.Path != semanticScholarEndpoint {
		t.Errorf("url = %q, want endpoint %q", req.URL, semanticScholarEndpoint)
	}
	args := u.Query()
	if got := args.Get("query"); got != "crispr cas9" {
		t.Errorf("query = %q, want %q", got, "crispr cas9")
	}
	if got := args.Get("limit"); got != "10" {
		t.Errorf("limit = %q, want 10", got)
	}
	for _, field := range []string{"title", "abstract", "url", "year", "authors", "venue", "externalIds", "citationCount"} {
		if !strings.Contains(args.Get("fields"), field) {
			t.Errorf("fields %q misses %q", args.Get("fields"), field)
		}
	}

	// Paging is off, so a deep page must not change the request.
	deep, err := eng.Request(context.Background(), &models.SearchQuery{Query: "crispr cas9", PageNo: 4})
	if err != nil {
		t.Fatalf("Request(page 4): %v", err)
	}
	if deep == nil || deep.URL != req.URL {
		t.Errorf("page 4 url = %v, want the same single page request", deep)
	}
}

func TestSemanticScholarResponse(t *testing.T) {
	eng := newSemanticScholar(t)
	body := semanticScholarFixture(t, "semantic_scholar.json")

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        semanticScholarEndpoint + "?query=crispr+cas9&limit=10&fields=" + semanticScholarFields,
	}, &models.SearchQuery{Query: "crispr cas9"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	for i, res := range out.Results {
		if strings.TrimSpace(res.Title) == "" {
			t.Errorf("result %d has no title", i)
		}
		if strings.TrimSpace(res.URL) == "" {
			t.Errorf("result %d has no url", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d url = %q, want http(s)", i, res.URL)
		}
		if strings.TrimSpace(res.Content) == "" {
			t.Errorf("result %d has no snippet", i)
		}
		if res.Engine != "semantic scholar" {
			t.Errorf("result %d engine = %q, want %q", i, res.Engine, "semantic scholar")
		}
	}
	if first := out.Results[0]; !strings.HasPrefix(first.URL, "https://www.semanticscholar.org/paper/") {
		t.Errorf("first url = %q, want the semanticscholar paper page", first.URL)
	}
}

// TestSemanticScholarResponseNoAbstract covers papers without an abstract or
// venue, which the API returns regularly.
func TestSemanticScholarResponseNoAbstract(t *testing.T) {
	eng := newSemanticScholar(t)
	body := []byte(`{"total":1,"offset":0,"data":[
	  {"paperId":"abc123","title":"A paper without an abstract","url":"https://www.semanticscholar.org/paper/abc123",
	   "year":2019,"venue":"","citationCount":0,"abstract":null,
	   "authors":[{"authorId":"1","name":"Ada Lovelace"}],
	   "externalIds":{"DOI":"10.1000/xyz","CorpusId":42}}
	]}`)

	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(out.Results))
	}
	res := out.Results[0]
	if res.Title != "A paper without an abstract" {
		t.Errorf("title = %q", res.Title)
	}
	if res.Content != "2019 · Ada Lovelace" {
		t.Errorf("content = %q, want %q", res.Content, "2019 · Ada Lovelace")
	}
}

// TestSemanticScholarResponseError covers the API's habit of answering 200
// with an error object instead of a result list.
func TestSemanticScholarResponseError(t *testing.T) {
	eng := newSemanticScholar(t)
	body := []byte(`{"message": "Too Many Requests. Please wait and try again or apply for a key for higher rate limits.", "code": "429"}`)
	if _, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{}); err == nil {
		t.Fatal("Response ignored an error body")
	}

	headerBody := []byte(`{"timestamp":"2026-01-01T00:00:00Z","status":429,"error":"Too Many Requests","path":"/graph/v1/paper/search"}`)
	if _, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: headerBody}, &models.SearchQuery{}); err == nil {
		t.Fatal("Response ignored a spring-style error body")
	}
}

func TestSemanticScholarFixtureShape(t *testing.T) {
	var api semanticScholarResponse
	if err := json.Unmarshal(semanticScholarFixture(t, "semantic_scholar.json"), &api); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}
	if api.Total == 0 || len(api.Data) == 0 {
		t.Fatalf("fixture total = %d, papers = %d", api.Total, len(api.Data))
	}
	for i, paper := range api.Data {
		if paper.Title == "" {
			t.Errorf("paper %d has no title", i)
		}
		if paper.URL == "" && paper.ExternalIDs.DOI == "" && paper.PaperID == "" {
			t.Errorf("paper %d has no identifier at all", i)
		}
	}
}
