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

// baiduFixtureEndpoint is the URL the saved answer came from. The body is the
// Internet Archive's byte-for-byte copy of that page (see baidu.go), because
// www.baidu.com does not answer from this host.
const baiduFixtureEndpoint = "https://www.baidu.com/s?wd=test"

func baiduTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "baidu",
		Engine:     "baidu",
		Shortcut:   "bd",
		Categories: []string{"general"},
	})
	if err != nil {
		t.Fatalf("engine.New(baidu): %v", err)
	}
	return eng
}

// baiduFixture reads the archived capture of https://www.baidu.com/s?wd=test
// (2026-12-26, 1,772,668 bytes, eight organic hits).
func baiduFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/baidu.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/baidu.html is empty")
	}
	return body
}

func TestBaiduInfo(t *testing.T) {
	info := baiduTestEngine(t).Info()
	if info.Key != "baidu" || info.Shortcut != "bd" {
		t.Errorf("key/shortcut = %q/%q, want baidu/bd", info.Key, info.Shortcut)
	}
	if !info.Paging || info.MaxPage != 10 {
		t.Errorf("paging = %v, max page = %d, want true/10", info.Paging, info.MaxPage)
	}
	if info.TimeRange {
		t.Error("time range = true, want false: gpc=stf=… could not be verified")
	}
	if len(info.Categories) != 1 || info.Categories[0] != "general" {
		t.Errorf("categories = %v, want [general]", info.Categories)
	}
}

func TestBaiduRequest(t *testing.T) {
	eng := baiduTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "并发 编程", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if !strings.HasPrefix(req.URL, "https://www.baidu.com/s?") {
		t.Errorf("url = %q, want the baidu result page", req.URL)
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got, want := parsed.Query().Get("wd"), "并发 编程"; got != want {
		t.Errorf("wd = %q, want %q", got, want)
	}
	if _, ok := parsed.Query()["pn"]; ok {
		t.Errorf("page 1 must not carry pn=, URL = %q", req.URL)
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
	if got, want := parsed.Query().Get("pn"), "20"; got != want {
		t.Errorf("page 3: pn = %q, want %q (offset, not the page number)", got, want)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 1, Language: "en"})
	if err != nil {
		t.Fatalf("Request (en): %v", err)
	}
	if got, want := req.Header.Get("Accept-Language"), "en,zh;q=0.6,en;q=0.5"; got != want {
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

func TestBaiduResponse(t *testing.T) {
	out, err := baiduTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        baiduFixtureEndpoint,
		Body:       baiduFixture(t),
	}, &models.SearchQuery{Query: "test", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(out.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(out.Results))
	}
	if got, want := len(out.Results), 8; got != want {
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
		if res.Engine != "baidu" {
			t.Errorf("result %d engine = %q, want baidu", i, res.Engine)
		}
		if strings.Contains(res.URL, "baidu.com/link") {
			t.Errorf("result %d still points at the redirect wrapper: %q", i, res.URL)
		}
		if strings.Contains(res.Title, "s-text") {
			t.Errorf("result %d title carries the SSR comment marker: %q", i, res.Title)
		}
		if got := len([]rune(res.Content)); got > baiduSnippetRunes {
			t.Errorf("result %d content = %d runes, want <= %d", i, got, baiduSnippetRunes)
		}
		if res.Content != "" {
			withSnippet++
		}
	}
	// Six of the eight cards carry a data-module="abstract" block; the two 百科
	// cards do not. Three complete rows are enough to prove the snippet path.
	if withSnippet < 3 {
		t.Fatalf("only %d results have a snippet, want at least 3", withSnippet)
	}

	first := out.Results[0]
	if got, want := first.URL, "https://cj.sina.com.cn/articles/view/4062110281/f21ee2490720327ns"; got != want {
		t.Errorf("first URL = %q, want %q (mu was not used)", got, want)
	}
	if got, want := first.Title, "AMD线程撕裂者9000,V12支持全核心跑测试吗?_新浪财经"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if !strings.HasPrefix(first.Content, "3天前用线程撕裂者9000跑内存测试的用户") {
		t.Errorf("first content = %q", first.Content)
	}
	if n := len([]rune(first.Content)); n > baiduSnippetRunes {
		t.Errorf("first content = %d runes, want <= %d", n, baiduSnippetRunes)
	}

	// The English hits of the capture prove that the parser is not tied to the
	// Chinese snippets.
	var merriam *models.Result
	for i := range out.Results {
		if strings.Contains(out.Results[i].URL, "merriam-webster.com") {
			merriam = &out.Results[i]
			break
		}
	}
	if merriam == nil {
		t.Fatalf("the merriam-webster hit is missing: %+v", out.Results)
	}
	if got, want := merriam.Title, "TESTS Definition & Meaning - Merriam-Webster"; got != want {
		t.Errorf("merriam title = %q, want %q", got, want)
	}
}

// TestBaiduModuleCards proves the page furniture is dropped: a card without a
// heading and a card whose target is one of Baidu's module hosts are not
// results.
func TestBaiduModuleCards(t *testing.T) {
	body := []byte(`<html><body><div id="content_left">` +
		`<div class="result c-container" mu="http://nourl.ubs.baidu.com/61344"><div data-module="abstract">test a drug</div></div>` +
		`<div class="result c-container" mu="https://example.org/one"><h3><a href="http://www.baidu.com/link?url=x">First hit</a></h3><div data-module="abstract">Snippet one</div></div>` +
		`<div class="result c-container" mu="https://example.org/two"><h3>Second hit</h3><div class="c-abstract">Older snippet</div></div>` +
		`<div class="result c-container"><h3>No target</h3></div>` +
		`</div></body></html>`)

	out, err := baiduTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        baiduFixtureEndpoint,
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("got %d results, want 2: %+v", len(out.Results), out.Results)
	}
	if got, want := out.Results[0].URL, "https://example.org/one"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := out.Results[0].Content, "Snippet one"; got != want {
		t.Errorf("first content = %q, want %q", got, want)
	}
	if got, want := out.Results[1].Content, "Older snippet"; got != want {
		t.Errorf("second content = %q, want the c-abstract fallback %q", got, want)
	}
}

// TestBaiduClip proves the display budget is a hard cap.
func TestBaiduClip(t *testing.T) {
	long := strings.Repeat("测", baiduSnippetRunes+25)
	got := baiduClip(long, baiduSnippetRunes)
	if n := len([]rune(got)); n != baiduSnippetRunes {
		t.Errorf("clip(long) = %d runes, want %d", n, baiduSnippetRunes)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("clip(long) does not mark the cut: %q", got)
	}
	if got := baiduClip("  ", baiduSnippetRunes); got != "" {
		t.Errorf("clip(blank) = %q, want empty", got)
	}
}
