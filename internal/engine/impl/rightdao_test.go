package impl

import (
	"context"
	"os"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// newRightdaoForTest builds the engine through the registry, so the test covers
// the init() registration as well as the parser.
func newRightdaoForTest(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "rightdao", Engine: "rightdao"})
	if err != nil {
		t.Fatalf("engine.New(rightdao): %v", err)
	}
	return eng
}

func rightdaoFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return body
}

// rightdaoComplete counts the results that carry everything a row needs.
func rightdaoComplete(out *engine.Results) int {
	n := 0
	for _, res := range out.Results {
		if strings.TrimSpace(res.Title) != "" &&
			strings.TrimSpace(res.Content) != "" &&
			strings.HasPrefix(res.URL, "http") {
			n++
		}
	}
	return n
}

// TestRightdaoResponse parses testdata/rightdao.html, a live capture of
// https://rightdao.com/search?q=golang+concurrency taken on 2026-12-27 with a
// Chrome user agent (200, 20919 bytes, 12 hits).
func TestRightdaoResponse(t *testing.T) {
	eng := newRightdaoForTest(t)
	if info := eng.Info(); info.Shortcut != "rd" || !info.Paging || info.MaxPage != 10 {
		t.Fatalf("unexpected info: %+v", info)
	}

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://rightdao.com/search?q=golang+concurrency",
		Body:       rightdaoFixture(t, "rightdao.html"),
	}, &models.SearchQuery{Query: "golang concurrency", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if got, want := len(out.Results), 12; got != want {
		t.Fatalf("got %d results, want %d (one per div.item in the capture)", got, want)
	}
	if got := rightdaoComplete(out); got < 3 {
		t.Fatalf("only %d results have title, absolute URL and snippet, want at least 3", got)
	}
	for i, res := range out.Results {
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: URL %q is not absolute", i, res.URL)
		}
		if res.Title == "" {
			t.Errorf("result %d (%s): empty title", i, res.URL)
		}
		if res.Engine != "rightdao" {
			t.Errorf("result %d: engine = %q, want rightdao", i, res.Engine)
		}
	}

	// The first hit is the one the capture lists first, with the highlight
	// markup (<s></s>, <div class="ellipsis-lg">) stripped from the title.
	first := out.Results[0]
	if got, want := first.URL, "https://blog.golang.org/context"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Title, "Go Concurrency Patterns: Context - The Go Blog"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if !strings.HasPrefix(first.Content, "The Go Blog Sameer Ajmani 29 July 2014") {
		t.Errorf("first content = %q", first.Content)
	}
	if first.PublishedDate != nil {
		t.Errorf("first PublishedDate = %v, want nil (the capture has no date spans)", first.PublishedDate)
	}

	// A hit whose description is empty (the YouTube box) falls back to the
	// breadcrumb in .info instead of shipping a blank snippet.
	if got, want := out.Results[3].URL, "https://www.youtube.com/watch?v=f6kdp27TYZs"; got != want {
		t.Fatalf("fourth URL = %q, want %q", got, want)
	}
	if got, want := out.Results[3].Content, "https://www.youtube.com/watch?v=f6kdp27TYZs"; got != want {
		t.Errorf("fourth content = %q, want the .info breadcrumb %q", got, want)
	}
}

// TestRightdaoDateSpan keeps the date handling honest: the description starts
// with the date span, so a non-empty date must be lifted out of the snippet and
// parsed, not glued to the front of it.
func TestRightdaoDateSpan(t *testing.T) {
	eng := newRightdaoForTest(t)

	body := []byte(`<html><body><div class="results"><div class="item">` +
		`<div class="title"><a href="https://example.com/post"><div class="ellipsis-lg">A post</div></a></div>` +
		`<div class="description"><span class="date">12 March 2021</span>Body text.</div>` +
		`<div class="info"><span class="url">example.com/post</span></div>` +
		`</div></div></body></html>`)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://rightdao.com/search?q=example",
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("got %d results, want 1", len(out.Results))
	}
	res := out.Results[0]
	if got, want := res.Content, "Body text."; got != want {
		t.Errorf("Content = %q, want %q", got, want)
	}
	if res.PublishedDate == nil {
		t.Fatal("PublishedDate = nil, want 2021-03-12")
	}
	if got, want := res.PublishedDate.Format("2006-01-02"), "2021-03-12"; got != want {
		t.Errorf("PublishedDate = %q, want %q", got, want)
	}
}

// TestRightdaoEmpty keeps a page without results a non-error: a query with no
// hits is not a failed engine.
func TestRightdaoEmpty(t *testing.T) {
	eng := newRightdaoForTest(t)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://rightdao.com/search?q=zzzzqqqq",
		Body:       []byte(`<html><body><div class="results"></div></body></html>`),
	}, &models.SearchQuery{Query: "zzzzqqqq"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 0 {
		t.Fatalf("got %d results, want 0", len(out.Results))
	}
}

func TestRightdaoRequest(t *testing.T) {
	eng := newRightdaoForTest(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang concurrency", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if got, want := req.URL, "https://rightdao.com/search?q=golang+concurrency"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
	if req.Method != "GET" {
		t.Errorf("Method = %q, want GET", req.Method)
	}

	// start=(page-1)*12+1 reproduces the pager links the site itself prints
	// (13, 25, 37, … for pages 2, 3, 4, …).
	for _, tc := range []struct {
		page int
		want string
	}{
		{2, "start=13"},
		{3, "start=25"},
		{10, "start=109"},
	} {
		req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: tc.page})
		if err != nil {
			t.Fatalf("Request(page %d): %v", tc.page, err)
		}
		if !strings.Contains(req.URL, tc.want) {
			t.Errorf("page %d: URL %q is missing %q", tc.page, req.URL, tc.want)
		}
	}

	// Beyond MaxPage the engine opts out instead of asking for a page the site
	// does not serve.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 11})
	if err != nil {
		t.Fatalf("Request(page 11): %v", err)
	}
	if req != nil {
		t.Fatalf("page 11 returned a request (%q), want nil", req.URL)
	}
}
