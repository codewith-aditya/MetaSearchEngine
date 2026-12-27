package impl

import (
	"context"
	"encoding/base64"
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

// chinasoFixtureEndpoint is the URL the saved answer came from.
const chinasoFixtureEndpoint = "https://www.chinaso.com/v5/general/v1/web/search?q=golang&pn=1&ps=10"

func chinasoTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "chinaso",
		Engine:     "chinaso",
		Shortcut:   "chinaso",
		Categories: []string{"news"},
	})
	if err != nil {
		t.Fatalf("engine.New(chinaso): %v", err)
	}
	return eng
}

// chinasoFixture reads the live capture of the news API for "golang"
// (2026-12-27, 200, 18,961 bytes, total 13, ten documents).
func chinasoFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/chinaso.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/chinaso.json is empty")
	}
	return body
}

func TestChinasoInfo(t *testing.T) {
	info := chinasoTestEngine(t).Info()
	if info.Key != "chinaso" || info.Shortcut != "chinaso" {
		t.Errorf("key/shortcut = %q/%q, want chinaso/chinaso", info.Key, info.Shortcut)
	}
	if !info.Paging || info.MaxPage != 10 {
		t.Errorf("paging = %v, max page = %d, want true/10", info.Paging, info.MaxPage)
	}
	if !info.TimeRange {
		t.Error("time range = false, want true: stime= filtered the answer when probed")
	}
	if len(info.Categories) != 1 || info.Categories[0] != "news" {
		t.Errorf("categories = %v, want [news]", info.Categories)
	}
}

func TestChinasoRequest(t *testing.T) {
	eng := chinasoTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "新能源", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if !strings.HasPrefix(req.URL, "https://www.chinaso.com/v5/general/v1/web/search?") {
		t.Errorf("url = %q, want the v5 search API", req.URL)
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	query := parsed.Query()
	for key, want := range map[string]string{"q": "新能源", "pn": "1", "ps": "10"} {
		if got := query.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if _, ok := query["stime"]; ok {
		t.Errorf("no time range must not carry stime=, URL = %q", req.URL)
	}

	// The API expects a uid cookie; the value is the base64 of 16 random bytes.
	uid := req.Cookies["uid"]
	if uid == "" {
		t.Fatalf("Request carries no uid cookie: %+v", req.Cookies)
	}
	raw, err := base64.StdEncoding.DecodeString(uid)
	if err != nil {
		t.Errorf("uid %q is not standard base64: %v", uid, err)
	}
	if len(raw) != 16 {
		t.Errorf("uid decodes to %d bytes, want 16", len(raw))
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "新能源", PageNo: 2, TimeRange: "day"})
	if err != nil {
		t.Fatalf("Request page 2 (day): %v", err)
	}
	parsed, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got, want := parsed.Query().Get("pn"), "2"; got != want {
		t.Errorf("pn = %q, want %q", got, want)
	}
	if got, want := parsed.Query().Get("stime"), "24h"; got != want {
		t.Errorf("stime = %q, want %q", got, want)
	}
	if got, want := parsed.Query().Get("etime"), "now"; got != want {
		t.Errorf("etime = %q, want %q", got, want)
	}

	for timeRange, want := range map[string]string{"week": "1w", "month": "1m", "year": "1y"} {
		req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "q", PageNo: 1, TimeRange: timeRange})
		if err != nil {
			t.Fatalf("Request (%s): %v", timeRange, err)
		}
		parsed, err = url.Parse(req.URL)
		if err != nil {
			t.Fatalf("parse request url: %v", err)
		}
		if got := parsed.Query().Get("stime"); got != want {
			t.Errorf("%s: stime = %q, want %q", timeRange, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "新能源", PageNo: 11})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestChinasoResponse(t *testing.T) {
	out, err := chinasoTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        chinasoFixtureEndpoint,
		Body:       chinasoFixture(t),
	}, &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(out.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(out.Results))
	}
	if got, want := len(out.Results), 10; got != want {
		t.Fatalf("got %d results, want the %d documents of the capture", got, want)
	}
	for i, res := range out.Results {
		if strings.TrimSpace(res.Title) == "" {
			t.Errorf("result %d has an empty title: %+v", i, res)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d URL %q is not absolute", i, res.URL)
		}
		if res.Engine != "chinaso" {
			t.Errorf("result %d engine = %q, want chinaso", i, res.Engine)
		}
		// The highlight markers of the payload must be flattened, not kept.
		if strings.Contains(res.Title, "<em>") || strings.Contains(res.Title, "</em>") {
			t.Errorf("result %d title still carries highlight markup: %q", i, res.Title)
		}
		if strings.Contains(res.Content, "<em>") {
			t.Errorf("result %d content still carries highlight markup: %q", i, res.Content)
		}
		if got := len([]rune(res.Content)); got > chinasoSnippetRunes {
			t.Errorf("result %d content = %d runes, want <= %d", i, got, chinasoSnippetRunes)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d has no published date (timestamp was not parsed)", i)
		}
	}

	first := out.Results[0]
	if !strings.HasPrefix(first.URL, "https://www.chinaso.com/link?url=") {
		t.Errorf("first URL = %q, want ChinaSo's own redirect wrapper", first.URL)
	}
	if !strings.Contains(first.Title, "即时通讯") {
		t.Errorf("first title = %q", first.Title)
	}
	if got, want := first.PublishedDate.UTC().Format("2006-01-02"), "2026-09-29"; got != want {
		t.Errorf("first published date = %q, want %q", got, want)
	}
	if first.Metadata["source"] == "" {
		t.Errorf("first result has no source metadata: %+v", first.Metadata)
	}
}

// TestChinasoEmptyAnswer proves an empty answer is "no hits", not an error: the
// API says so with `{"status":0,"msg":"empty result","data":{}}`, which is what
// a day-filtered query without fresh documents returns.
func TestChinasoEmptyAnswer(t *testing.T) {
	out, err := chinasoTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        chinasoFixtureEndpoint,
		Body:       []byte(`{"status":0,"msg":"empty result","data":{}}`),
	}, &models.SearchQuery{Query: "golang", PageNo: 1, TimeRange: "day"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 0 {
		t.Fatalf("got %d results, want 0: %+v", len(out.Results), out.Results)
	}
}

// TestChinasoBrokenAnswers pins the failure modes: a non-zero status and a body
// that is not JSON are errors, so the orchestrator reports the engine as
// unresponsive instead of showing an empty result list.
func TestChinasoBrokenAnswers(t *testing.T) {
	eng := chinasoTestEngine(t)

	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"status":7,"msg":"forbidden"}`),
	}, &models.SearchQuery{Query: "golang"}); err == nil {
		t.Error("Response on status 7 = nil error, want an error")
	}

	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte("<html>not json</html>"),
	}, &models.SearchQuery{Query: "golang"}); err == nil {
		t.Error("Response on a non JSON body = nil error, want an error")
	}
}

// TestChinasoPlain pins the flattening of the markup the payload carries.
func TestChinasoPlain(t *testing.T) {
	cases := map[string]string{
		"<em>Golang</em>教程":            "Golang教程",
		"a &amp; b":                    "a & b",
		"  spaced\n\ttext  ":           "spaced text",
		"":                             "",
		"no markup at all":             "no markup at all",
		"&lt;not a tag&gt; &amp; more": "<not a tag> & more",
	}
	for in, want := range cases {
		if got := chinasoPlain(in); got != want {
			t.Errorf("chinasoPlain(%q) = %q, want %q", in, got, want)
		}
	}

	long := strings.Repeat("新", chinasoSnippetRunes+10)
	if got := len([]rune(chinasoClip(long, chinasoSnippetRunes))); got != chinasoSnippetRunes {
		t.Errorf("clip(long) = %d runes, want %d", got, chinasoSnippetRunes)
	}
}

// TestChinasoLive drives Request + netx + Response against the live API. It is
// opt-in (METASUCHERENGINE_LIVE_TESTS=1).
func TestChinasoLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query chinaso.com")
	}

	eng := chinasoTestEngine(t)
	client := netx.NewClient(config.Outgoing{MaxRequestTimeout: 30})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	query := &models.SearchQuery{Query: "新闻", PageNo: 1}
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
