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

// naverFixtureEndpoint is the URL the saved answer came from: the web tab for
// the query "golang".
const naverFixtureEndpoint = "https://search.naver.com/search.naver?query=golang&where=web"

func naverTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "naver",
		Engine:     "naver",
		Shortcut:   "nvr",
		Categories: []string{"general", "web"},
	})
	if err != nil {
		t.Fatalf("engine.New(naver): %v", err)
	}
	return eng
}

// naverFixture reads the live capture of
// https://search.naver.com/search.naver?query=golang (2026-12-27, 200, 759733
// bytes, five web documents inside a page full of Naver's own modules).
func naverFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/naver.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/naver.html is empty")
	}
	return body
}

func TestNaverInfo(t *testing.T) {
	info := naverTestEngine(t).Info()
	if info.Key != "naver" || info.Shortcut != "nvr" {
		t.Errorf("key/shortcut = %q/%q, want naver/nvr", info.Key, info.Shortcut)
	}
	if info.Paging {
		t.Error("paging = true, want false: start= does not change the web tab")
	}
	if info.MaxPage != 1 {
		t.Errorf("max page = %d, want 1", info.MaxPage)
	}
	if got, want := strings.Join(info.Categories, ","), "general,web"; got != want {
		t.Errorf("categories = %v, want %q", info.Categories, want)
	}
}

func TestNaverRequest(t *testing.T) {
	eng := naverTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "고 언어", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if !strings.HasPrefix(req.URL, "https://search.naver.com/search.naver?") {
		t.Errorf("url = %q, want the naver result page", req.URL)
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got, want := parsed.Query().Get("query"), "고 언어"; got != want {
		t.Errorf("query = %q, want %q", got, want)
	}
	if got, want := parsed.Query().Get("where"), "web"; got != want {
		t.Errorf("where = %q, want %q", got, want)
	}
	// start= is not sent: it does not page the web tab.
	if _, ok := parsed.Query()["start"]; ok {
		t.Errorf("page 1 must not carry start=, URL = %q", req.URL)
	}
	if got, want := req.Header.Get("Accept-Language"), "ko-KR,ko;q=0.9,en;q=0.8"; got != want {
		t.Errorf("Accept-Language = %q, want %q", got, want)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("Request page 2 = %q, want nil (the web tab does not page)", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 1, Language: "en"})
	if err != nil {
		t.Fatalf("Request (en): %v", err)
	}
	if got, want := req.Header.Get("Accept-Language"), "en,ko;q=0.6,en;q=0.5"; got != want {
		t.Errorf("Accept-Language = %q, want %q", got, want)
	}
}

func TestNaverResponse(t *testing.T) {
	out, err := naverTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        naverFixtureEndpoint,
		Body:       naverFixture(t),
	}, &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(out.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if strings.TrimSpace(res.Title) == "" {
			t.Errorf("result %d has an empty title: %+v", i, res)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d URL %q is not absolute", i, res.URL)
		}
		if res.Engine != "naver" {
			t.Errorf("result %d engine = %q, want naver", i, res.Engine)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s) has no snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > naverSnippetRunes {
			t.Errorf("result %d content = %d runes, want <= %d", i, got, naverSnippetRunes)
		}
		if strings.Contains(res.URL, "keep.naver.com") {
			t.Errorf("result %d points at Naver's own Keep button: %q", i, res.URL)
		}
		if strings.Contains(res.URL, "search.naver.com") {
			t.Errorf("result %d points at the search host: %q", i, res.URL)
		}
	}

	// The capture holds exactly five web documents; every other module on the
	// page has to be filtered out.
	if got, want := len(out.Results), 5; got != want {
		t.Fatalf("got %d results, want the %d web documents of the capture: %+v", got, want, out.Results)
	}

	first := out.Results[0]
	if got, want := first.URL, "https://go.dev/"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Title, "The Go Programming Language"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if !strings.HasPrefix(first.Content, "Go is an open source programming language") {
		t.Errorf("first content = %q", first.Content)
	}

	// The X card proves the headline anchor wins over the favicon/Keep anchors
	// that sit in front of it inside the same card.
	var x *models.Result
	for i := range out.Results {
		if out.Results[i].URL == "https://twitter.com/golang" {
			x = &out.Results[i]
			break
		}
	}
	if x == nil {
		t.Fatalf("the X hit is missing or points at twitter.com/ instead: %+v", out.Results)
	}

	// Percent escapes of the target survive as they are: the 나무위키 hit is a
	// percent-encoded Korean title, not a wrapped Naver link.
	var namu *models.Result
	for i := range out.Results {
		if strings.Contains(out.Results[i].URL, "namu.wiki") {
			namu = &out.Results[i]
			break
		}
	}
	if namu == nil {
		t.Fatal("the namu.wiki hit is missing from the results")
	}
	if !strings.HasPrefix(namu.URL, "https://namu.wiki/w/Go(") {
		t.Errorf("namu.wiki URL = %q", namu.URL)
	}
}

// TestNaverHeadlineAnchorWins pins the one trap of this parser: the first
// anchor of a card is Naver's own Keep button, the headline anchor is the
// result. A card whose headline sits inside no anchor at all falls back to any
// absolute href that is not Naver's.
func TestNaverHeadlineAnchorWins(t *testing.T) {
	body := []byte(`<html><body>` +
		`<div class="sds-comps-full-layout fds-web-doc-root">` +
		`<a href="https://keep.naver.com/">Keep</a>` +
		`<a href="https://example.com/one"><span class="sds-comps-text-type-headline1">First hit</span></a>` +
		`<span class="sds-comps-text-type-body1">First snippet</span>` +
		`</div>` +
		`<div class="sds-comps-full-layout fds-web-doc-root">` +
		`<a href="https://keep.naver.com/">Keep</a>` +
		`<span class="sds-comps-text-type-headline1">Second hit</span>` +
		`<a href="https://example.com/two">read more</a>` +
		`</div>` +
		`<div class="sds-comps-full-layout fds-web-doc-root">` +
		`<span class="sds-comps-text-type-headline1">Module without link</span>` +
		`<a href="https://keep.naver.com/">Keep</a>` +
		`</div>` +
		`</body></html>`)

	out, err := naverTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        naverFixtureEndpoint,
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("got %d results, want 2: %+v", len(out.Results), out.Results)
	}
	if got, want := out.Results[0].URL, "https://example.com/one"; got != want {
		t.Errorf("first URL = %q, want %q (headline anchor)", got, want)
	}
	if got, want := out.Results[0].Content, "First snippet"; got != want {
		t.Errorf("first content = %q, want %q", got, want)
	}
	if got, want := out.Results[1].URL, "https://example.com/two"; got != want {
		t.Errorf("second URL = %q, want %q (absolute fallback)", got, want)
	}
}

// TestNaverSearchLive drives Request + netx + Response against the live
// endpoint. It is opt-in (METASUCHERENGINE_LIVE_TESTS=1).
func TestNaverLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query search.naver.com")
	}

	eng := naverTestEngine(t)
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
