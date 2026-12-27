package impl

import (
	"context"
	"encoding/json"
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

// newAcfunEngine builds the engine through the registry.
func newAcfunEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "acfun", Engine: "acfun"})
	if err != nil {
		t.Fatalf("engine.New(acfun): %v", err)
	}
	return eng
}

// TestAcfunResponse runs the captured answer through Response and asserts the
// invariants every engine owes the orchestrator.
func TestAcfunResponse(t *testing.T) {
	eng := newAcfunEngine(t)
	body, err := os.ReadFile(filepath.Join("testdata", "acfun.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://www.acfun.cn/rest/pc-direct/search/video?keyword=json",
		Body:       body,
	}, &models.SearchQuery{Query: "json", PageNo: 1})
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
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q is not absolute", i, res.URL)
		}
		if strings.Contains(res.Title, "<") {
			t.Errorf("result %d: title %q still carries markup", i, res.Title)
		}
		if n := utf8.RuneCountInString(res.Content); n > 300 {
			t.Errorf("result %d: content is %d runes, want <= 300", i, n)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	// The capture is "json" on page 1 of AcFun: the first hit is the
	// 尚学堂 course, its page id is the contentId (not the videoId), the cover
	// is https and the millisecond timestamp is 2021-01-04.
	first := out.Results[0]
	if first.URL != "https://www.acfun.cn/v/ac21373388" {
		t.Errorf("first url = %q, want the /v/ac<contentId> page", first.URL)
	}
	if !strings.Contains(first.Title, "Ajax") || !strings.Contains(first.Title, "JSON") {
		t.Errorf("first title = %q, want the course title", first.Title)
	}
	if first.ThumbnailSrc != "https://tx-free-imgs.acfun.cn/o_1er669jui331q7a16b417l9uts0.jpeg?imageslim" {
		t.Errorf("first thumbnail = %q, want the cover as given", first.ThumbnailSrc)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result has no published date, want 2021-01-04")
	}
	if got := first.PublishedDate.Format("2006-01-02"); got != "2021-01-04" {
		t.Errorf("first published date = %q, want 2021-01-04", got)
	}
	for key, want := range map[string]string{
		"channel": "尚学堂官方",
		"length":  "18:10",
		"views":   "798",
	} {
		if got := first.Metadata[key]; got != want {
			t.Errorf("first metadata %s = %q, want %q", key, got, want)
		}
	}
	// decr carries "<br/>" line breaks; the snippet must be plain text.
	if !strings.Contains(first.Content, "尚学堂官方 · 18:10 · 798 plays · ") {
		t.Errorf("first content = %q, want the prefixed row", first.Content)
	}
	if strings.Contains(first.Content, "<br") {
		t.Errorf("first content = %q, still carries markup", first.Content)
	}
}

// TestAcfunResponseRejects covers the shapes the capture does not contain: an
// empty search (result 0, no videoList), a refused request, a hit without an
// id or title, and a body that is not JSON.
func TestAcfunResponseRejects(t *testing.T) {
	eng := newAcfunEngine(t)

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"result":0,"pageSize":30,"totalNum":0,"pageNum":0,"requestId":"x"}`),
	}, &models.SearchQuery{Query: "zzqqxx"})
	if err != nil {
		t.Fatalf("empty answer: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("empty answer returned %d results, want 0", len(out.Results))
	}

	if _, err := eng.Response(context.Background(), &netx.Response{
		Body: []byte(`{"result":403,"totalNum":0}`),
	}, &models.SearchQuery{Query: "x"}); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("error = %v, want a refusal", err)
	}

	// A hit without a contentId has no page to link to, even when its videoId
	// looks fine: /v/ac<videoId> is a 404.
	body := []byte(`{"result":0,"videoList":[
	  {"videoId":"18225006","title":"No content id","contentId":0},
	  {"contentId":30641385,"title":""},
	  {"videoId":"30641385","contentId":41026937,"emTitle":"Creating a <em>JSON</em> CRUD &amp; API",
	   "decr":null,"coverUrl":"//tx-free-imgs.acfun.cn/cover.jpg","playDuration":"34:08","viewCount":237}
	]}`)
	out, err = eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1 (the content-id- and title-less hits are dropped)", len(out.Results))
	}
	only := out.Results[0]
	if only.URL != "https://www.acfun.cn/v/ac41026937" {
		t.Errorf("url = %q, want the contentId in the path", only.URL)
	}
	if only.Title != "Creating a JSON CRUD & API" {
		t.Errorf("title = %q, want the highlight stripped and the entity decoded", only.Title)
	}
	if only.ThumbnailSrc != "https://tx-free-imgs.acfun.cn/cover.jpg" {
		t.Errorf("thumbnail = %q, want the protocol relative cover upgraded", only.ThumbnailSrc)
	}
	if only.PublishedDate != nil {
		t.Errorf("published date = %v, want none for ctime 0", only.PublishedDate)
	}

	if _, err := eng.Response(context.Background(), &netx.Response{Body: []byte(`<html>`)}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("Response accepted a non JSON body, want an error")
	}
}

func TestAcfunRequest(t *testing.T) {
	eng := newAcfunEngine(t)
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "c++ & go", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if u.Host != "www.acfun.cn" || u.Path != "/rest/pc-direct/search/video" {
		t.Errorf("request url = %q, want the search endpoint", req.URL)
	}
	if got := u.Query().Get("keyword"); got != "c++ & go" {
		t.Errorf("keyword = %q, want the raw query", got)
	}
	if got := u.Query().Get("pageSize"); got != "20" {
		t.Errorf("pageSize = %q, want 20", got)
	}
	if got := req.Header.Get("Referer"); !strings.HasPrefix(got, "https://www.acfun.cn/search?keyword=") {
		t.Errorf("Referer = %q, want the search page", got)
	}
	if req.Header.Get("User-Agent") == "" {
		t.Error("no User-Agent pinned")
	}

	// Page 2 is opted out of: the endpoint would repeat page 1.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("page 2 request = %+v, want nil", req)
	}
}

// TestAcfunFixtureStillDecodes guards against a truncated capture: the fixture
// has to carry the 30 videos of the answer, not an error page.
func TestAcfunFixtureStillDecodes(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "acfun.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var answer acfunAnswer
	if err := json.Unmarshal(body, &answer); err != nil {
		t.Fatalf("fixture is not the expected JSON: %v", err)
	}
	if answer.Result != 0 || len(answer.VideoList) < 20 {
		t.Fatalf("fixture holds %d videos (result %d), want the captured 30", len(answer.VideoList), answer.Result)
	}
}

// TestAcfunInfo pins the contract entry: key, shortcut, category and the
// deliberate absence of paging (pageNo is answered but not honoured).
func TestAcfunInfo(t *testing.T) {
	info := newAcfunEngine(t).Info()
	if info.Key != "acfun" || info.Shortcut != "acf" {
		t.Fatalf("acfun: key/shortcut = %q/%q, want acfun/acf", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryVideos {
		t.Fatalf("acfun: categories = %v, want [videos]", info.Categories)
	}
	if info.Paging || info.MaxPage != 1 {
		t.Fatalf("acfun: paging = %v, max page = %d, want off/1", info.Paging, info.MaxPage)
	}
	if info.Timeout != acfunTimeout {
		t.Fatalf("acfun: timeout = %v, want %v", info.Timeout, acfunTimeout)
	}
}
