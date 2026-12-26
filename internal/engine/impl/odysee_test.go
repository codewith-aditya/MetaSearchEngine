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

// testOdyseeEngine builds the engine through its default factory so the test
// asserts against the same metadata the registry sees.
func testOdyseeEngine() *odysee {
	return newOdyseeEngine(config.EngineConfig{Name: "odysee", Engine: "odysee"})
}

// TestOdyseeInfo pins the contract entry: key, shortcut, category, paging.
func TestOdyseeInfo(t *testing.T) {
	info := testOdyseeEngine().Info()
	if info.Key != "odysee" || info.Shortcut != "od" {
		t.Fatalf("odysee: key/shortcut = %q/%q, want odysee/od", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryVideos {
		t.Fatalf("odysee: categories = %v, want [videos]", info.Categories)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Fatalf("odysee: paging = %v, max page = %d, want paging with several pages",
			info.Paging, info.MaxPage)
	}
	if !info.TimeRange {
		t.Fatal("odysee: time range must be advertised (time_filter is accepted)")
	}

	// The init() registration is what a settings entry resolves against.
	registered, err := engine.New(config.EngineConfig{Name: "odysee", Engine: "odysee"})
	if err != nil {
		t.Fatalf("odysee: registry lookup: %v", err)
	}
	if _, ok := registered.(*odysee); !ok {
		t.Fatalf("odysee: registry returned %T", registered)
	}
}

// TestOdyseeRequest checks the lighthouse parameters: the include list that
// makes the answer usable, the offset paging and the nsfw mapping.
func TestOdyseeRequest(t *testing.T) {
	eng := testOdyseeEngine()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("odysee: Request: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://lighthouse.odysee.tv/search?") {
		t.Fatalf("odysee: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("odysee: parse request URL: %v", err)
	}
	query := u.Query()
	if got := query.Get("s"); got != "golang" {
		t.Errorf("odysee: s = %q, want golang", got)
	}
	if got := query.Get("size"); got != "20" {
		t.Errorf("odysee: size = %q, want 20", got)
	}
	if got := query.Get("from"); got != "0" {
		t.Errorf("odysee: from = %q, want 0", got)
	}
	if got := query.Get("mediaType"); got != "video" {
		t.Errorf("odysee: mediaType = %q, want video", got)
	}
	include := query.Get("include")
	for _, want := range []string{"title", "thumbnail_url", "duration", "release_time", "channel"} {
		if !strings.Contains(include, want) {
			t.Errorf("odysee: include %q is missing %q", include, want)
		}
	}
	// Safesearch off is the only level that asks for unfiltered hits.
	if got := query.Get("nsfw"); got != "true" {
		t.Errorf("odysee: nsfw = %q with safesearch off, want true", got)
	}

	// Page 3 is the offset 40; a safesearch level turns nsfw off; a time range
	// maps onto time_filter.
	req, err = eng.Request(context.Background(), &models.SearchQuery{
		Query:      "golang",
		PageNo:     3,
		SafeSearch: 1,
		TimeRange:  models.TimeRangeWeek,
	})
	if err != nil {
		t.Fatalf("odysee: Request page 3: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("odysee: parse request URL: %v", err)
	}
	query = u.Query()
	if got := query.Get("from"); got != "40" {
		t.Errorf("odysee: from = %q on page 3, want 40", got)
	}
	if got := query.Get("nsfw"); got != "false" {
		t.Errorf("odysee: nsfw = %q with safesearch on, want false", got)
	}
	if got := query.Get("time_filter"); got != "thisweek" {
		t.Errorf("odysee: time_filter = %q, want thisweek", got)
	}
}

// TestOdyseeResponse parses the saved answer of the exact request the engine
// builds:
// https://lighthouse.odysee.tv/search?from=0&include=channel,thumbnail_url,title,description,duration,release_time&mediaType=video&nsfw=true&s=golang&size=20
// Captured 2026-12-26 with a desktop Chrome user agent; 20 hits.
func TestOdyseeResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/odysee.json")
	if err != nil {
		t.Fatalf("odysee: read fixture: %v", err)
	}

	eng := testOdyseeEngine()
	resp := &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://lighthouse.odysee.tv/search?s=golang&size=20&from=0",
	}
	res, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("odysee: Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("odysee: got %d results, want >= 3", len(res.Results))
	}

	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("odysee: result %d has an empty title", i)
		}
		if r.URL == "" {
			t.Errorf("odysee: result %d has an empty URL", i)
		}
		if !strings.HasPrefix(r.URL, "https://odysee.com/") {
			t.Errorf("odysee: result %d URL %q is not an odysee watch page", i, r.URL)
		}
		if !strings.Contains(r.URL, ":") {
			t.Errorf("odysee: result %d URL %q has no claim id", i, r.URL)
		}
		if r.Engine != "odysee" {
			t.Errorf("odysee: result %d engine = %q, want odysee", i, r.Engine)
		}
		if !strings.HasPrefix(r.ThumbnailSrc, "https://thumbnails.odycdn.com/") {
			t.Errorf("odysee: result %d thumbnail = %q", i, r.ThumbnailSrc)
		}
		if !strings.HasPrefix(r.ImgSrc, "http") {
			t.Errorf("odysee: result %d poster = %q", i, r.ImgSrc)
		}
		if !strings.HasPrefix(r.IFrameSrc, "https://odysee.com/$/embed/") {
			t.Errorf("odysee: result %d iframe = %q", i, r.IFrameSrc)
		}
		if r.Content == "" {
			t.Errorf("odysee: result %d has empty content", i)
		}
		if r.Metadata["length"] == "" {
			t.Errorf("odysee: result %d metadata = %v, want a length", i, r.Metadata)
		}
		if r.PublishedDate == nil {
			t.Errorf("odysee: result %d has no published date", i)
		}
	}

	// The fixture's first hit: "@gaza", 195 s, released 2026-07-11.
	first := res.Results[0]
	if first.Metadata["channel"] != "@gaza" {
		t.Errorf("odysee: first channel = %q, want @gaza", first.Metadata["channel"])
	}
	if !strings.Contains(first.Content, "3:15") {
		t.Errorf("odysee: first content = %q, want the 3:15 duration", first.Content)
	}
	if first.PublishedDate == nil || first.PublishedDate.UTC().Format("2006-01-02") != "2026-07-11" {
		t.Errorf("odysee: first published date = %v, want 2026-07-11", first.PublishedDate)
	}
	if !strings.HasSuffix(first.URL, ":99d80dcfe401433062e081cca42fc861498afef6") {
		t.Errorf("odysee: first URL = %q, want the captured claim id", first.URL)
	}
}

// TestOdyseeEmptyAndJunk covers the answers the parser must survive: an empty
// array, a truncated object and a duration that is not a number.
func TestOdyseeEmptyAndJunk(t *testing.T) {
	eng := testOdyseeEngine()

	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`[]`),
	}, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("odysee: Response on empty array: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("odysee: empty array produced %d results", len(res.Results))
	}

	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`[{"name":`),
	}, &models.SearchQuery{Query: "golang"}); err == nil {
		t.Fatal("odysee: truncated answer was not reported as an error")
	}

	// A claim without a name or without an id cannot be linked, so it is
	// dropped, and a quoted duration is tolerated.
	res, err = eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body: []byte(`[{"name":"","claimId":"abc","title":"No name"},
			{"name":"some-video","claimId":"","title":"No claim"},
			{"name":"quoted","claimId":"deadbeef","title":"Quoted duration","duration":"125","thumbnail_url":"not a url"}]`),
	}, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("odysee: Response on junk: %v", err)
	}
	if len(res.Results) != 1 {
		t.Fatalf("odysee: got %d results from junk, want 1", len(res.Results))
	}
	if got := res.Results[0].Metadata["length"]; got != "2:05" {
		t.Errorf("odysee: quoted duration length = %q, want 2:05", got)
	}
	if res.Results[0].ThumbnailSrc != "" || res.Results[0].ImgSrc != "" {
		t.Errorf("odysee: junk thumbnail leaked into %q/%q",
			res.Results[0].ThumbnailSrc, res.Results[0].ImgSrc)
	}
}

// TestOdyseeHelpers pins the claim builder, the duration parser and the clock
// formatting.
func TestOdyseeHelpers(t *testing.T) {
	if got := odyseeClaim("name", "abc123"); got != "name:abc123" {
		t.Errorf("odysee: claim = %q, want name:abc123", got)
	}
	if got := odyseeClaim("", "abc123"); got != "" {
		t.Errorf("odysee: claim with empty name = %q, want empty", got)
	}
	if got := odyseeClaim("name", "  "); got != "" {
		t.Errorf("odysee: claim with empty id = %q, want empty", got)
	}

	var quoted, bare, junk odyseeSeconds
	if err := quoted.UnmarshalJSON([]byte(`"970"`)); err != nil || quoted != 970 {
		t.Errorf("odysee: quoted seconds = %d (err %v), want 970", quoted, err)
	}
	if err := bare.UnmarshalJSON([]byte(`970`)); err != nil || bare != 970 {
		t.Errorf("odysee: bare seconds = %d (err %v), want 970", bare, err)
	}
	if err := junk.UnmarshalJSON([]byte(`"n/a"`)); err != nil || junk != 0 {
		t.Errorf("odysee: junk seconds = %d (err %v), want 0 and no error", junk, err)
	}

	if got := odyseeSnippet("short blurb"); got != "short blurb" {
		t.Errorf("odysee: short snippet = %q, want it unchanged", got)
	}
	long := odyseeSnippet(strings.Repeat("word ", 100))
	if !strings.HasSuffix(long, "…") {
		t.Errorf("odysee: long snippet = %q, want an ellipsis", long)
	}
	if size := len([]rune(long)); size > 301 {
		t.Errorf("odysee: long snippet is %d runes, want it bounded", size)
	}
	if cut := strings.TrimSuffix(long, "…"); !strings.HasSuffix(cut, "word") {
		t.Errorf("odysee: long snippet = %q, want a whole word before the ellipsis", long)
	}

	cases := map[int64]string{0: "", 9: "0:09", 195: "3:15", 3600: "1:00:00", 3723: "1:02:03"}
	for seconds, want := range cases {
		if got := odyseeLength(odyseeSeconds(seconds)); got != want {
			t.Errorf("odysee: length(%d) = %q, want %q", seconds, got, want)
		}
	}
}

// TestOdyseeLive queries the real lighthouse API. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and deterministic.
func TestOdyseeLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live Odysee search API")
	}
	eng := testOdyseeEngine()
	q := &models.SearchQuery{Query: "golang", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("odysee: Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("odysee: live GET %s: %v", req.URL, err)
	}

	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("odysee: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("odysee: live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("odysee: live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("odysee live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
