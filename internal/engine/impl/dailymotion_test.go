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

// testDailymotionEngine builds the engine through its default factory so the
// test asserts against the same metadata the registry sees.
func testDailymotionEngine() *dailymotion {
	return newDailymotionEngine(config.EngineConfig{Name: "dailymotion", Engine: "dailymotion"})
}

// TestDailymotionInfo pins the contract entry: key, shortcut, category, paging.
func TestDailymotionInfo(t *testing.T) {
	info := testDailymotionEngine().Info()
	if info.Key != "dailymotion" || info.Shortcut != "dm" {
		t.Fatalf("dailymotion: key/shortcut = %q/%q, want dailymotion/dm", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryVideos {
		t.Fatalf("dailymotion: categories = %v, want [videos]", info.Categories)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Fatalf("dailymotion: paging = %v, max page = %d, want paging with several pages",
			info.Paging, info.MaxPage)
	}

	// The init() registration is what a settings entry resolves against.
	registered, err := engine.New(config.EngineConfig{Name: "dailymotion", Engine: "dailymotion"})
	if err != nil {
		t.Fatalf("dailymotion: registry lookup: %v", err)
	}
	if _, ok := registered.(*dailymotion); !ok {
		t.Fatalf("dailymotion: registry returned %T", registered)
	}
}

// TestDailymotionRequest checks the API parameters and the page mapping.
func TestDailymotionRequest(t *testing.T) {
	eng := testDailymotionEngine()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang tutorial", PageNo: 1})
	if err != nil {
		t.Fatalf("dailymotion: Request: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://api.dailymotion.com/videos?") {
		t.Fatalf("dailymotion: unexpected endpoint %q", req.URL)
	}
	if got := req.Header.Get("Accept"); got != "application/json" {
		t.Errorf("dailymotion: Accept = %q, want application/json", got)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("dailymotion: parse request URL: %v", err)
	}
	query := u.Query()
	if got := query.Get("search"); got != "golang tutorial" {
		t.Errorf("dailymotion: search = %q, want %q", got, "golang tutorial")
	}
	if got := query.Get("limit"); got != "20" {
		t.Errorf("dailymotion: limit = %q, want 20", got)
	}
	if got := query.Get("page"); got != "1" {
		t.Errorf("dailymotion: page = %q, want 1", got)
	}
	fields := query.Get("fields")
	for _, want := range []string{"title", "url", "duration", "thumbnail_360_url", "created_time", "owner.screenname"} {
		if !strings.Contains(fields, want) {
			t.Errorf("dailymotion: fields %q is missing %q", fields, want)
		}
	}

	// Page 3 must ask the API for page 3.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 3})
	if err != nil {
		t.Fatalf("dailymotion: Request page 3: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("dailymotion: parse request URL: %v", err)
	}
	if got := u.Query().Get("page"); got != "3" {
		t.Errorf("dailymotion: page = %q, want 3", got)
	}

	// With paging switched off the settings entry pins the engine to page 1.
	paging := false
	flat := newDailymotionEngine(config.EngineConfig{Name: "dailymotion", Engine: "dailymotion", Paging: &paging})
	req, err = flat.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 4})
	if err != nil {
		t.Fatalf("dailymotion: Request with paging off: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("dailymotion: parse request URL: %v", err)
	}
	if got := u.Query().Get("page"); got != "1" {
		t.Errorf("dailymotion: page = %q with paging off, want 1", got)
	}
}

// TestDailymotionResponse parses the saved answer of the exact request the
// engine builds:
// https://api.dailymotion.com/videos?fields=id,title,url,duration,thumbnail_360_url,thumbnail_720_url,description,created_time,owner.screenname&limit=20&page=1&search=golang+tutorial
// Captured 2026-12-26 with a desktop Chrome user agent; 20 hits, total 1000.
func TestDailymotionResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/dailymotion.json")
	if err != nil {
		t.Fatalf("dailymotion: read fixture: %v", err)
	}

	eng := testDailymotionEngine()
	resp := &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://api.dailymotion.com/videos?search=golang+tutorial&limit=20&page=1",
	}
	res, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang tutorial", PageNo: 1})
	if err != nil {
		t.Fatalf("dailymotion: Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("dailymotion: got %d results, want >= 3", len(res.Results))
	}

	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("dailymotion: result %d has an empty title", i)
		}
		if r.URL == "" {
			t.Errorf("dailymotion: result %d has an empty URL", i)
		}
		if !strings.HasPrefix(r.URL, "http") {
			t.Errorf("dailymotion: result %d URL %q is not absolute", i, r.URL)
		}
		if r.Engine != "dailymotion" {
			t.Errorf("dailymotion: result %d engine = %q, want dailymotion", i, r.Engine)
		}
		if !strings.HasPrefix(r.URL, "https://www.dailymotion.com/video/") {
			t.Errorf("dailymotion: result %d URL %q is not a video page", i, r.URL)
		}
		if !strings.HasPrefix(r.ThumbnailSrc, "http") || !strings.HasPrefix(r.ImgSrc, "http") {
			t.Errorf("dailymotion: result %d image fields = %q/%q", i, r.ThumbnailSrc, r.ImgSrc)
		}
		if r.Content == "" {
			t.Errorf("dailymotion: result %d has empty content", i)
		}
		if r.Metadata["length"] == "" {
			t.Errorf("dailymotion: result %d metadata = %v, want a length", i, r.Metadata)
		}
		if r.PublishedDate == nil {
			t.Errorf("dailymotion: result %d has no published date", i)
		}
	}

	// The fixture's first hit: "Golang Channels", 458 s, published 2023-10-06.
	first := res.Results[0]
	if !strings.Contains(first.Title, "Golang") {
		t.Errorf("dailymotion: first title = %q, want the Golang hit", first.Title)
	}
	if !strings.Contains(first.Content, "7:38") {
		t.Errorf("dailymotion: first content = %q, want the 7:38 duration", first.Content)
	}
	if first.Metadata["channel"] != "Ryan Lake" {
		t.Errorf("dailymotion: first channel = %q, want Ryan Lake", first.Metadata["channel"])
	}
	if first.PublishedDate == nil || first.PublishedDate.UTC().Format("2006-01-02") != "2023-10-06" {
		t.Errorf("dailymotion: first published date = %v, want 2023-10-06", first.PublishedDate)
	}
}

// TestDailymotionEmptyAndError covers the two non-result answers: a depleted
// page and the API's error object.
func TestDailymotionEmptyAndError(t *testing.T) {
	eng := testDailymotionEngine()

	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"page":9,"limit":20,"total":1000,"has_more":false,"list":[]}`),
	}, &models.SearchQuery{Query: "golang", PageNo: 9})
	if err != nil {
		t.Fatalf("dailymotion: Response on empty page: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("dailymotion: empty page produced %d results", len(res.Results))
	}

	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 400,
		Body:       []byte(`{"error":{"code":400,"message":"Unrecognized value (nosuchfield)","type":"invalid_request_error"}}`),
	}, &models.SearchQuery{Query: "golang"}); err == nil {
		t.Fatal("dailymotion: error object was not reported as an error")
	}
}

// TestDailymotionHelpers keeps the display helpers honest: an HTML description
// must not leak markup into the snippet, and durations must read like a clock.
func TestDailymotionHelpers(t *testing.T) {
	if got := dailymotionText("line one<br />line two &amp; more"); got != "line one line two & more" {
		t.Errorf("dailymotion: text = %q", got)
	}
	cases := map[int]string{0: "", 9: "0:09", 458: "7:38", 3600: "1:00:00", 3723: "1:02:03"}
	for seconds, want := range cases {
		if got := dailymotionLength(seconds); got != want {
			t.Errorf("dailymotion: length(%d) = %q, want %q", seconds, got, want)
		}
	}
	if got := dailymotionSnippet("short blurb"); got != "short blurb" {
		t.Errorf("dailymotion: short snippet = %q, want it unchanged", got)
	}
	long := dailymotionSnippet(strings.Repeat("word ", 100))
	if !strings.HasSuffix(long, "…") {
		t.Errorf("dailymotion: long snippet = %q, want an ellipsis", long)
	}
	if size := len([]rune(long)); size > 301 {
		t.Errorf("dailymotion: long snippet is %d runes, want it bounded", size)
	}
	if cut := strings.TrimSuffix(long, "…"); !strings.HasSuffix(cut, "word") {
		t.Errorf("dailymotion: long snippet = %q, want a whole word before the ellipsis", long)
	}

	if got := dailymotionDate(0); got != nil {
		t.Errorf("dailymotion: date(0) = %v, want nil", got)
	}
	if got := dailymotionDate(1696610275); got == nil || !got.Equal(time.Unix(1696610275, 0).UTC()) {
		t.Errorf("dailymotion: date(1696610275) = %v, want %v", got, time.Unix(1696610275, 0).UTC())
	}
}

// TestDailymotionLive queries the real API. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and deterministic.
func TestDailymotionLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live Dailymotion API")
	}
	eng := testDailymotionEngine()
	q := &models.SearchQuery{Query: "golang tutorial", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("dailymotion: Request: %v", err)
	}
	client := netx.NewClient(config.Outgoing{})
	// The Dailymotion edge occasionally drops a freshly opened connection
	// (observed with curl as well, roughly one cold attempt in three), so the
	// live check retries once before failing.
	resp, err := client.Do(ctx, req)
	if err != nil {
		time.Sleep(2 * time.Second)
		if resp, err = client.Do(ctx, req); err != nil {
			t.Fatalf("dailymotion: live GET %s: %v", req.URL, err)
		}
	}

	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("dailymotion: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("dailymotion: live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("dailymotion: live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("dailymotion live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
