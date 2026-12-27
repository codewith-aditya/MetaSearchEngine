package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// sogouFixtureEndpoint is the URL the saved answer came from. The body is the
// Internet Archive's byte-for-byte copy of that page (see sogou.go), because
// www.sogou.com does not answer from this host.
const sogouFixtureEndpoint = "https://www.sogou.com/web?query=golang"

func sogouTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "sogou",
		Engine:     "sogou",
		Shortcut:   "sogou",
		Categories: []string{"general"},
	})
	if err != nil {
		t.Fatalf("engine.New(sogou): %v", err)
	}
	return eng
}

// sogouFixture reads the archived capture of
// https://www.sogou.com/web?query=golang (2025-01-13, 398,791 bytes, twelve
// titled hits).
func sogouFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/sogou.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/sogou.html is empty")
	}
	return body
}

func TestSogouInfo(t *testing.T) {
	info := sogouTestEngine(t).Info()
	if info.Key != "sogou" || info.Shortcut != "sogou" {
		t.Errorf("key/shortcut = %q/%q, want sogou/sogou", info.Key, info.Shortcut)
	}
	if !info.Paging || info.MaxPage != 10 {
		t.Errorf("paging = %v, max page = %d, want true/10", info.Paging, info.MaxPage)
	}
	if info.TimeRange {
		t.Error("time range = true, want false: s_from=inttime_day could not be verified")
	}
	if len(info.Categories) != 1 || info.Categories[0] != "general" {
		t.Errorf("categories = %v, want [general]", info.Categories)
	}
}

func TestSogouRequest(t *testing.T) {
	eng := sogouTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "微信 小程序", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if !strings.HasPrefix(req.URL, "https://www.sogou.com/web?") {
		t.Errorf("url = %q, want the sogou result page", req.URL)
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got, want := parsed.Query().Get("query"), "微信 小程序"; got != want {
		t.Errorf("query = %q, want %q", got, want)
	}
	if _, ok := parsed.Query()["page"]; ok {
		t.Errorf("page 1 must not carry page=, URL = %q", req.URL)
	}
	if got, want := req.Header.Get("Accept-Language"), "zh-CN,zh;q=0.9,en;q=0.8"; got != want {
		t.Errorf("Accept-Language = %q, want %q", got, want)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 4})
	if err != nil {
		t.Fatalf("Request page 4: %v", err)
	}
	if parsed, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got, want := parsed.Query().Get("page"), "4"; got != want {
		t.Errorf("page = %q, want %q", got, want)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 1, Language: "ja"})
	if err != nil {
		t.Fatalf("Request (ja): %v", err)
	}
	if got, want := req.Header.Get("Accept-Language"), "ja,zh;q=0.6,en;q=0.5"; got != want {
		t.Errorf("Accept-Language = %q, want %q", got, want)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 11})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestSogouResponse(t *testing.T) {
	out, err := sogouTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        sogouFixtureEndpoint,
		Body:       sogouFixture(t),
	}, &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(out.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(out.Results))
	}
	if got, want := len(out.Results), 12; got != want {
		t.Fatalf("got %d results, want the %d titled cards of the capture: %+v", got, want, out.Results)
	}
	withSnippet := 0
	for i, res := range out.Results {
		if strings.TrimSpace(res.Title) == "" {
			t.Errorf("result %d has an empty title: %+v", i, res)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d URL %q is not absolute", i, res.URL)
		}
		if res.Engine != "sogou" {
			t.Errorf("result %d engine = %q, want sogou", i, res.Engine)
		}
		// Every titled card of the capture carries a data-url, so no result may
		// still point at the /link redirect.
		if strings.Contains(res.URL, "sogou.com/link?url=") {
			t.Errorf("result %d still points at the redirect wrapper: %q", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > sogouSnippetRunes {
			t.Errorf("result %d content = %d runes, want <= %d", i, got, sogouSnippetRunes)
		}
		if res.Content != "" {
			withSnippet++
		}
	}
	if withSnippet < 3 {
		t.Fatalf("only %d results have a snippet, want at least 3", withSnippet)
	}

	// The 百科 card is a heading *without* an anchor of its own: its target can
	// only come from the data-url attribute, and its subtitle must be cut.
	first := out.Results[0]
	if got, want := first.URL, "https://baike.sogou.com/v64548119.htm?ch=frombaikevr&fromTitle=go"; got != want {
		t.Errorf("first URL = %q, want %q (data-url was not used)", got, want)
	}
	if got, want := first.Title, "go"; got != want {
		t.Errorf("first title = %q, want %q (title-summary subtitle not cut)", got, want)
	}

	// An organic card keeps the data-url target instead of the /link redirect.
	var php *models.Result
	for i := range out.Results {
		if strings.Contains(out.Results[i].URL, "php.cn/faq/504649.html") {
			php = &out.Results[i]
			break
		}
	}
	if php == nil {
		t.Fatalf("the php.cn hit is missing: %+v", out.Results)
	}
	if got, want := php.Title, "golang是什么-Golang-PHP中文网"; got != want {
		t.Errorf("php.cn title = %q, want %q", got, want)
	}

	// A WeChat article carries an absolute heading href; data-url of that card
	// is a counter pixel and must not win.
	var weixin *models.Result
	for i := range out.Results {
		if strings.Contains(out.Results[i].URL, "mp.weixin.qq.com/s?src=") {
			weixin = &out.Results[i]
			break
		}
	}
	if weixin == nil {
		t.Fatalf("the WeChat hit is missing or points at the counter pixel: %+v", out.Results)
	}
	if strings.Contains(weixin.URL, "/count/") {
		t.Errorf("WeChat hit points at the counter pixel: %q", weixin.URL)
	}
}

// TestSogouAbsoluteHrefWins pins the target precedence: absolute heading href,
// then data-url, then the /link redirect.
func TestSogouAbsoluteHrefWins(t *testing.T) {
	body := []byte(`<html><body>` +
		`<div class="vrwrap"><h3 class="vr-title"><a href="https://example.com/article">Absolute hit</a></h3>` +
		`<a data-url="https://example.com/counter">x</a></div>` +
		`<div class="vrwrap"><h3 class="vr-title"><a href="/link?url=abc">Redirected hit</a></h3>` +
		`<a data-url="https://example.com/target">x</a></div>` +
		`<div class="vrwrap"><h3 class="vr-title"><a href="/link?url=def">No attribute</a></h3></div>` +
		`<div class="vrwrap"><a href="https://example.com/no-heading">not a result</a></div>` +
		`</body></html>`)

	out, err := sogouTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        sogouFixtureEndpoint,
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 3 {
		t.Fatalf("got %d results, want 3: %+v", len(out.Results), out.Results)
	}
	if got, want := out.Results[0].URL, "https://example.com/article"; got != want {
		t.Errorf("absolute href: URL = %q, want %q", got, want)
	}
	if got, want := out.Results[1].URL, "https://example.com/target"; got != want {
		t.Errorf("data-url: URL = %q, want %q", got, want)
	}
	if got := out.Results[2].URL; !strings.HasPrefix(got, "https://www.sogou.com/link?url=") {
		t.Errorf("fallback URL = %q, want the sogou redirect", got)
	}
}

// TestSogouClip proves the display budget is a hard cap.
func TestSogouClip(t *testing.T) {
	long := strings.Repeat("搜", sogouSnippetRunes+40)
	got := sogouClip(long, sogouSnippetRunes)
	if n := len([]rune(got)); n != sogouSnippetRunes {
		t.Errorf("clip(long) = %d runes, want %d", n, sogouSnippetRunes)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("clip(long) does not mark the cut")
	}
	if got := sogouClip(" a  b ", sogouSnippetRunes); got != "a b" {
		t.Errorf("clip(spacey) = %q, want %q", got, "a b")
	}
}
