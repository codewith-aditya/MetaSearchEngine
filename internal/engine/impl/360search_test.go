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

// threeSixtyFixtureEndpoint is the URL the saved answer came from: page 1 of the
// query "golang" against the live result page.
const threeSixtyFixtureEndpoint = "https://www.so.com/s?pn=1&q=golang"

// threeSixtyTestEngine builds the engine through the registry, so the test
// covers the init() registration as well as the parser.
func threeSixtyTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "360search",
		Engine:     "360search",
		Shortcut:   "360so",
		Categories: []string{"general"},
	})
	if err != nil {
		t.Fatalf("engine.New(360search): %v", err)
	}
	return eng
}

// threeSixtyFixture reads the live capture of https://www.so.com/s?q=golang
// (2026-12-27, 200 after the WAF's self redirect, 518050 bytes). It is the page
// that still carries the AI answer card, so the test also proves that card does
// not turn into a result.
func threeSixtyFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/360search.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/360search.html is empty")
	}
	return body
}

func TestThreeSixtySearchInfo(t *testing.T) {
	info := threeSixtyTestEngine(t).Info()
	if info.Key != "360search" {
		t.Errorf("key = %q, want 360search", info.Key)
	}
	if info.Shortcut != "360so" {
		t.Errorf("shortcut = %q, want 360so", info.Shortcut)
	}
	if !info.Paging || info.MaxPage != 10 {
		t.Errorf("paging = %v, max page = %d, want true/10", info.Paging, info.MaxPage)
	}
	if info.TimeRange {
		t.Error("time range = true, want false: adv_t left the result list unchanged when probed")
	}
	if len(info.Categories) != 1 || info.Categories[0] != "general" {
		t.Errorf("categories = %v, want [general]", info.Categories)
	}
}

func TestThreeSixtySearchRequest(t *testing.T) {
	eng := threeSixtyTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang 并发", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, "https://www.so.com/s?") {
		t.Errorf("url = %q, want the so.com result page", req.URL)
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	query := parsed.Query()
	if got, want := query.Get("q"), "golang 并发"; got != want {
		t.Errorf("q = %q, want %q", got, want)
	}
	if got, want := query.Get("pn"), "1"; got != want {
		t.Errorf("pn = %q, want %q (page number, not an offset)", got, want)
	}
	if got, want := req.Header.Get("Accept-Language"), "zh-CN,zh;q=0.9,en;q=0.8"; got != want {
		t.Errorf("Accept-Language = %q, want %q", got, want)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 3})
	if err != nil {
		t.Fatalf("Request page 3: %v", err)
	}
	if parsed, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got, want := parsed.Query().Get("pn"), "3"; got != want {
		t.Errorf("page 3: pn = %q, want %q", got, want)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 2, Language: "ja"})
	if err != nil {
		t.Fatalf("Request page 2 (ja): %v", err)
	}
	if got, want := req.Header.Get("Accept-Language"), "ja,zh;q=0.7,en;q=0.5"; got != want {
		t.Errorf("Accept-Language = %q, want %q", got, want)
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 11})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	// An empty query is not a search.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "   ", PageNo: 1})
	if err != nil {
		t.Fatalf("Request empty query: %v", err)
	}
	if req != nil {
		t.Errorf("Request empty query = %q, want nil", req.URL)
	}
}

func TestThreeSixtySearchResponse(t *testing.T) {
	out, err := threeSixtyTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        threeSixtyFixtureEndpoint,
		Body:       threeSixtyFixture(t),
	}, &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if got, want := len(out.Results), 6; got != want {
		t.Fatalf("got %d results, want %d (one per h3.res-title in the capture)", got, want)
	}
	for i, res := range out.Results {
		if strings.TrimSpace(res.Title) == "" {
			t.Errorf("result %d has an empty title: %+v", i, res)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d URL %q is not absolute", i, res.URL)
		}
		if res.Engine != "360search" {
			t.Errorf("result %d engine = %q, want 360search", i, res.Engine)
		}
		if got := len([]rune(res.Content)); got > threeSixtySnippetRunes {
			t.Errorf("result %d content = %d runes, want <= %d", i, got, threeSixtySnippetRunes)
		}
		if strings.ContainsAny(res.Content, "\n\r\t") {
			t.Errorf("result %d content still carries whitespace runs: %q", i, res.Content)
		}
	}

	first := out.Results[0]
	if got, want := first.URL, "https://golang.google.cn/"; got != want {
		t.Errorf("first URL = %q, want %q (data-mdurl was not used)", got, want)
	}
	if got, want := first.Title, "The Go Programming Language"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if !strings.HasPrefix(first.Content, "A small language that compiles fast") {
		t.Errorf("first content = %q, want the res-list-summary snippet", first.Content)
	}

	// 360's own 百科 hit has no data-mdurl; the href of the heading anchor is
	// the fallback and resolves against so.com.
	var baike bool
	for _, res := range out.Results {
		if strings.Contains(res.URL, "baike.so.com/doc/2990659-3154231.html") {
			baike = true
		}
	}
	if !baike {
		t.Errorf("the 百科 hit is missing from the results: %+v", out.Results)
	}

	// The AI answer card carries an <li class="res-list"> but no heading anchor,
	// so no result may contain its script payload.
	for i, res := range out.Results {
		if strings.Contains(res.Content, "mh-card-layout") || strings.Contains(res.Title, "mohe-ai") {
			t.Errorf("result %d is the AI answer card: %+v", i, res)
		}
	}
}

// TestThreeSixtySearchEmptyPage proves a challenge page without list items is
// reported as a markup change instead of as "no results".
func TestThreeSixtySearchEmptyPage(t *testing.T) {
	eng := threeSixtyTestEngine(t)
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        threeSixtyFixtureEndpoint,
		Body:       []byte(`<html><body><div id="main">captcha</div></body></html>`),
	}, &models.SearchQuery{Query: "golang"})
	if err == nil {
		t.Fatal("Response on a page without li.res-list = nil error, want a parse error")
	}
}

func TestThreeSixtyClip(t *testing.T) {
	short := "a short snippet"
	if got := threeSixtyClip(short, threeSixtySnippetRunes); got != short {
		t.Errorf("clip(short) = %q, want it unchanged", got)
	}
	if got := threeSixtyClip("   ", threeSixtySnippetRunes); got != "" {
		t.Errorf("clip(blank) = %q, want empty", got)
	}

	long := strings.Repeat("语", threeSixtySnippetRunes+50)
	clipped := threeSixtyClip(long, threeSixtySnippetRunes)
	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	if got := len([]rune(clipped)); got != threeSixtySnippetRunes {
		t.Errorf("clip(long) = %d runes, want %d", got, threeSixtySnippetRunes)
	}
	if !strings.HasSuffix(clipped, "…") {
		t.Errorf("clip(long) does not mark the cut: %q", clipped[len(clipped)-10:])
	}
}

// TestThreeSixtySearchLive drives Request + netx + Response against the live
// endpoint. It is opt-in (METASUCHERENGINE_LIVE_TESTS=1) so `go test ./...`
// stays offline. The first hop is expected to be the WAF's self redirect; the
// client's cookie jar turns it into a 200 page.
func TestThreeSixtySearchLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query so.com")
	}

	eng := threeSixtyTestEngine(t)
	client := netx.NewClient(config.Outgoing{MaxRequestTimeout: 30})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	query := &models.SearchQuery{Query: "golang", PageNo: 1}
	req, err := eng.Request(ctx, query)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	resp, err := client.Do(ctx, req)
	if err != nil {
		t.Fatalf("live request failed: %v", err)
	}
	out, err := eng.Response(ctx, resp, query)
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("live results = %d, want >= 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Errorf("live result %d is incomplete: %+v", i, res)
		}
	}
}
