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

// newBilibiliEngine builds the engine through the registry.
func newBilibiliEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "bilibili", Engine: "bilibili"})
	if err != nil {
		t.Fatalf("engine.New(bilibili): %v", err)
	}
	return eng
}

// bilibiliResults runs the captured answer through Response and asserts the
// invariants every engine owes the orchestrator.
func bilibiliResults(t *testing.T, eng engine.Engine, fixture, endpoint string) *engine.Results {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatalf("read fixture %s: %v", fixture, err)
	}
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        endpoint,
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
			t.Errorf("result %d: url %q does not start with http", i, res.URL)
		}
		if strings.Contains(res.Title, "<") {
			t.Errorf("result %d: title %q still carries markup", i, res.Title)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}
	return out
}

func TestBilibiliInfo(t *testing.T) {
	info := newBilibiliEngine(t).Info()
	if info.Key != "bilibili" {
		t.Errorf("key = %q, want bilibili", info.Key)
	}
	if info.Shortcut != "bil" {
		t.Errorf("shortcut = %q, want bil", info.Shortcut)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("paging = %v, maxPage = %d, want paging with room for page 2", info.Paging, info.MaxPage)
	}
	found := false
	for _, c := range info.Categories {
		if c == models.CategoryVideos {
			found = true
		}
	}
	if !found {
		t.Errorf("categories = %v, want %s", info.Categories, models.CategoryVideos)
	}
}

func TestBilibiliRequest(t *testing.T) {
	eng := newBilibiliEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json 教程", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, bilibiliSearchURL+"?") {
		t.Errorf("url = %q, want the search API", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"search_type": "video",
		"keyword":     "json 教程",
		"page":        "2",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	// The fingerprint check needs the whole browser: a request with the
	// headers below answered 200, the same URL without them 412.
	for header, want := range map[string]string{
		"User-Agent":         bilibiliUserAgent,
		"Origin":             "https://search.bilibili.com",
		"sec-fetch-site":     "same-site",
		"sec-fetch-mode":     "cors",
		"sec-ch-ua-platform": `"Windows"`,
		"Accept-Language":    "zh-CN,zh;q=0.9,en;q=0.8",
	} {
		if got := req.Header.Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	if got := req.Header.Get("Referer"); !strings.HasPrefix(got, bilibiliReferer) {
		t.Errorf("Referer = %q, want the search page", got)
	}
	// A Chrome UA has to announce itself as Chrome, not as the rotator's
	// current pick.
	if ua := req.Header.Get("User-Agent"); !strings.Contains(ua, "Chrome/") {
		t.Errorf("User-Agent = %q, want a Chrome UA matching the client hints", ua)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestBilibiliResponse(t *testing.T) {
	eng := newBilibiliEngine(t)
	out := bilibiliResults(t, eng, "bilibili.json", bilibiliSearchURL+"?search_type=video&keyword=json&page=1")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 videos of the fixture", len(out.Results))
	}

	first := out.Results[0]
	// The API marks the matched words with <em class="keyword">Json</em>.
	if first.Title != "带你快速了解Json以及Json的用法" {
		t.Errorf("first title = %q, want the tag-free title", first.Title)
	}
	if first.URL != "https://www.bilibili.com/video/BV1954y1p7s6" {
		t.Errorf("first url = %q, want the bvid page", first.URL)
	}
	for _, want := range []string{"桐谷和泉丶Kirizu", "18:4", "181052 plays", "前面那个什么是Json"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want %q", first.Content, want)
		}
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from pubdate")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2021-01-31" {
		t.Errorf("first published date = %q, want 2021-01-31", got)
	}
	// pic is protocol relative in the payload.
	if first.ThumbnailSrc != "https://i0.hdslb.com/bfs/archive/9a9987a5543bad7fdd45f921e9177f5734cca8d5.jpg" {
		t.Errorf("first thumbnail = %q, want the https cover", first.ThumbnailSrc)
	}
	for key, want := range map[string]string{
		"channel": "桐谷和泉丶Kirizu",
		"length":  "18:4",
		"views":   "181052",
	} {
		if got := first.Metadata[key]; got != want {
			t.Errorf("first metadata %s = %q, want %q", key, got, want)
		}
	}
}

// TestBilibiliResponseRejects covers the shapes the capture does not contain:
// the -412 body of the fingerprint check, a video without an id, an av-number
// arcurl that has to be upgraded to https and a body that is not JSON.
func TestBilibiliResponseRejects(t *testing.T) {
	eng := newBilibiliEngine(t)

	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"code": -412, "message": "request was banned", "ttl": 1}`),
	}, &models.SearchQuery{Query: "x"})
	if err == nil || !strings.Contains(err.Error(), "request was banned") {
		t.Errorf("error = %v, want the ban message", err)
	}

	body := []byte(`{"code": 0, "data": {"result": [
	  {"type": "video", "title": "No id at all", "author": "A"},
	  {"type": "video", "title": "Only an av number", "author": "Uploader", "arcurl": "http://www.bilibili.com/video/av843957836",
	   "duration": "", "play": 0},
	  {"type": "video", "title": "&quot;quoted&quot; &amp; <em class=\"keyword\">tagged</em>",
	   "bvid": "BV1xx411c7mD", "pic": "http://i0.hdslb.com/cover.jpg"}
	]}}`)
	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("results = %d, want 2 (the idless video is dropped)", len(out.Results))
	}
	if out.Results[0].URL != "https://www.bilibili.com/video/av843957836" {
		t.Errorf("av url = %q, want https", out.Results[0].URL)
	}
	if out.Results[0].Content != "Uploader" {
		t.Errorf("content = %q, want the author", out.Results[0].Content)
	}
	third := out.Results[1]
	if third.Title != `"quoted" & tagged` {
		t.Errorf("title = %q, want the entities decoded and the tag stripped", third.Title)
	}
	if third.ThumbnailSrc != "https://i0.hdslb.com/cover.jpg" {
		t.Errorf("thumbnail = %q, want https", third.ThumbnailSrc)
	}

	if _, err := eng.Response(context.Background(), &netx.Response{Body: []byte(`<html>`)}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("Response accepted a non JSON body, want an error")
	}
}

func TestBilibiliURL(t *testing.T) {
	cases := map[string]string{
		"//i0.hdslb.com/a.jpg":       "https://i0.hdslb.com/a.jpg",
		"http://i0.hdslb.com/a.jpg":  "https://i0.hdslb.com/a.jpg",
		"https://i0.hdslb.com/a.jpg": "https://i0.hdslb.com/a.jpg",
		"/bfs/archive/a.jpg":         "",
		"":                           "",
	}
	for raw, want := range cases {
		if got := bilibiliURL(raw); got != want {
			t.Errorf("bilibiliURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestBilibiliText(t *testing.T) {
	cases := map[string]string{
		`带你快速了解<em class="keyword">Json</em>的用法`: "带你快速了解Json的用法",
		`a &amp; b`:        "a & b",
		"  spaced   out  ": "spaced out",
		"":                 "",
	}
	for raw, want := range cases {
		if got := bilibiliText(raw); got != want {
			t.Errorf("bilibiliText(%q) = %q, want %q", raw, got, want)
		}
	}
}
