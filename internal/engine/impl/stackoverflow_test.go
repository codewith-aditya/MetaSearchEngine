package impl

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// stackExchangeFixture loads a saved live response from testdata/. It is shared
// by the stackoverflow and stackexchange tests.
func stackExchangeFixture(t *testing.T, name string) []byte {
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

// newStackoverflow builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func newStackoverflow(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "stackoverflow",
		Engine:     "stackoverflow",
		Shortcut:   "so",
		Categories: []string{"it"},
	})
	if err != nil {
		t.Fatalf("engine.New(stackoverflow): %v", err)
	}
	return eng
}

func TestStackoverflowInfo(t *testing.T) {
	info := newStackoverflow(t).Info()
	if info.Key != "stackoverflow" {
		t.Errorf("key = %q, want stackoverflow", info.Key)
	}
	if info.Shortcut != "so" {
		t.Errorf("shortcut = %q, want so", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if len(info.Categories) != 1 || info.Categories[0] != "it" {
		t.Errorf("categories = %v, want [it]", info.Categories)
	}
}

func TestStackoverflowRequest(t *testing.T) {
	eng := newStackoverflow(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "go generics", PageNo: 3})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 3")
	}
	if !strings.HasPrefix(req.URL, stackExchangeAPI+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, stackExchangeAPI+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	args := u.Query()
	for key, want := range map[string]string{
		"order":    "desc",
		"sort":     "relevance",
		"q":        "go generics",
		"site":     "stackoverflow",
		"pagesize": "10",
		"page":     "3",
	} {
		if got := args.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	// Accept-Encoding must stay untouched: net/http adds gzip and decompresses.
	if got := req.Header.Get("Accept-Encoding"); got != "" {
		t.Errorf("Accept-Encoding = %q, want it left to net/http", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "go", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestStackoverflowResponse(t *testing.T) {
	eng := newStackoverflow(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        stackExchangeAPI + "?q=golang&site=stackoverflow",
		Body:       stackExchangeFixture(t, "stackoverflow.json"),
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
		if res.Content == "" {
			t.Errorf("result %d: empty content", i)
		}
		if res.Engine != "stackoverflow" {
			t.Errorf("result %d: engine = %q, want stackoverflow", i, res.Engine)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d: PublishedDate not parsed from creation_date", i)
		}
	}

	// The fixture is the live answer for q=golang, relevance sorted.
	first := out.Results[0]
	if first.Title != "How to print struct variables in console?" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://stackoverflow.com/questions/24512112/how-to-print-struct-variables-in-console" {
		t.Errorf("first url = %q", first.URL)
	}
	// The default filter carries no excerpt, so the snippet is built from the
	// metadata the API does return.
	if !strings.Contains(first.Content, "score 762") {
		t.Errorf("first content = %q, want the score in the snippet", first.Content)
	}
}

func TestStackoverflowResponseBodyFilter(t *testing.T) {
	eng := newStackoverflow(t)
	// A &filter=withbody answer carries HTML in "body"; it must become text.
	body := []byte(`{"items":[
		{"title":"How do I &quot;cast&quot; in Go?","link":"https://stackoverflow.com/questions/1/x",
		 "body":"<p>Use a <code>type assertion</code>: <b>x.(T)</b>.</p>","score":12,"answer_count":2,
		 "is_answered":true,"creation_date":1700000000,"tags":["go"]},
		{"title":"Second","link":"https://stackoverflow.com/questions/2/y","score":3,"answer_count":0,
		 "is_answered":false,"creation_date":1700000001},
		{"title":"Third","link":"https://stackoverflow.com/questions/3/z","excerpt":"<p>An excerpt.</p>",
		 "score":1,"is_answered":true,"creation_date":1700000002}
	]}`)

	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: stackExchangeAPI, Body: body}, &models.SearchQuery{Query: "go"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 3 {
		t.Fatalf("results = %d, want 3", len(out.Results))
	}
	if got, want := out.Results[0].Title, "How do I \"cast\" in Go?"; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}
	if got := out.Results[0].Content; got != "Use a type assertion: x.(T)." {
		t.Errorf("body content = %q", got)
	}
	if got := out.Results[2].Content; got != "An excerpt." {
		t.Errorf("excerpt content = %q", got)
	}
	if got := out.Results[1].Content; !strings.Contains(got, "unanswered") {
		t.Errorf("metadata content = %q, want it marked unanswered", got)
	}
}

func TestStackoverflowResponseAPIError(t *testing.T) {
	eng := newStackoverflow(t)
	body := []byte(`{"error_id":502,"error_message":"too many requests from this IP","error_name":"throttle_violation"}`)
	_, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: stackExchangeAPI, Body: body}, &models.SearchQuery{Query: "go"})
	if err == nil {
		t.Fatal("Response accepted an API error envelope, want an error")
	}
	if !strings.Contains(err.Error(), "too many requests") {
		t.Errorf("error = %v, want the API message", err)
	}
}

func TestStackExchangeClip(t *testing.T) {
	// Cutting inside a multi-byte rune must not produce invalid UTF-8.
	long := strings.Repeat("ü", 400)
	got := stackExchangeClip(long, 301)
	if !utf8.ValidString(got) {
		t.Errorf("clip produced invalid UTF-8: %q", got)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("clip = %q, want it marked with an ellipsis", got)
	}
	if len(got) > 310 {
		t.Errorf("clip length = %d, want it near the limit", len(got))
	}
	if short := stackExchangeClip("short", 300); short != "short" {
		t.Errorf("clip of a short string = %q, want it unchanged", short)
	}
}
