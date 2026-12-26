package impl

import (
	"context"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// hnFixtureEndpoint is the live call testdata/hackernews.json was captured
// from: https://hn.algolia.com/api/v1/search?query=golang&page=0&hitsPerPage=20
const hnFixtureEndpoint = "https://hn.algolia.com/api/v1/search?query=golang&page=0&hitsPerPage=20"

func newHackernewsForTest(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "hackernews",
		Engine:     "hackernews",
		Shortcut:   "hn",
		Categories: []string{"it", "news"},
	})
	if err != nil {
		t.Fatalf("engine.New(hackernews): %v", err)
	}
	return eng
}

func TestHackernewsResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/hackernews.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := newHackernewsForTest(t)
	resp := &netx.Response{StatusCode: 200, Body: body, URL: hnFixtureEndpoint}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(out.Results) < 3 {
		t.Fatalf("Response returned %d results, want >= 3", len(out.Results))
	}
	for i, res := range out.Results {
		if strings.TrimSpace(res.Title) == "" {
			t.Errorf("result %d (%s): empty title", i, res.URL)
		}
		if strings.TrimSpace(res.URL) == "" {
			t.Errorf("result %d (%q): empty URL", i, res.Title)
			continue
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: URL %q does not start with http", i, res.URL)
		}
		if strings.TrimSpace(res.Content) == "" {
			t.Errorf("result %d (%s): empty content", i, res.URL)
		}
		if res.Engine != "hackernews" {
			t.Errorf("result %d: engine %q, want hackernews", i, res.Engine)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d (%s): missing PublishedDate", i, res.URL)
		} else if res.PublishedDate.Year() < 2007 {
			t.Errorf("result %d: implausible PublishedDate %s", i, res.PublishedDate)
		}
	}

	// The fixture holds 20 hits; every one of them carries a title, so the
	// parser must not silently drop any.
	if len(out.Results) != 20 {
		t.Errorf("parsed %d results, want 20 (one per hit)", len(out.Results))
	}

	// An "Ask HN" hit has url == null and must fall back to the HN permalink.
	var askHN bool
	var external bool
	for _, res := range out.Results {
		switch res.URL {
		case "https://news.ycombinator.com/item?id=9522973":
			askHN = true
			if !strings.Contains(res.Content, "279 points") {
				t.Errorf("Ask HN hit: content %q misses the points line", res.Content)
			}
		case "https://withinboredom.info/blog/2022/12/29/golang-is-evil-on-shitty-networks/":
			external = true
			for _, want := range []string{"806 points", "370 comments", "by withinboredom"} {
				if !strings.Contains(res.Content, want) {
					t.Errorf("external hit: content %q misses %q", res.Content, want)
				}
			}
		}
	}
	if !askHN {
		t.Error("expected the hit without a url to point at news.ycombinator.com/item?id=9522973")
	}
	if !external {
		t.Error("expected the hit with a url to keep its external link")
	}
}

func TestHackernewsRequest(t *testing.T) {
	eng := newHackernewsForTest(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 3})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req.Method != "GET" {
		t.Errorf("method %q, want GET", req.Method)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request URL %q: %v", req.URL, err)
	}
	if u.Host != "hn.algolia.com" || u.Path != "/api/v1/search" {
		t.Errorf("endpoint %s://%s%s, want https://hn.algolia.com/api/v1/search", u.Scheme, u.Host, u.Path)
	}
	args := u.Query()
	if got := args.Get("query"); got != "golang" {
		t.Errorf("query=%q, want golang", got)
	}
	if got := args.Get("page"); got != "2" {
		t.Errorf("page=%q, want 2 (PageNo 3 is Algolia page index 2)", got)
	}
	if got := args.Get("hitsPerPage"); got != "20" {
		t.Errorf("hitsPerPage=%q, want 20", got)
	}
	if got := args.Get("numericFilters"); got != "" {
		t.Errorf("numericFilters=%q, want none without a time range", got)
	}

	// A time range must switch to search_by_date and add a numeric filter.
	req, err = eng.Request(context.Background(), &models.SearchQuery{
		Query:     "golang",
		PageNo:    1,
		TimeRange: models.TimeRangeWeek,
	})
	if err != nil {
		t.Fatalf("Request(time range): %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request URL %q: %v", req.URL, err)
	}
	if u.Path != "/api/v1/search_by_date" {
		t.Errorf("path %q, want /api/v1/search_by_date", u.Path)
	}
	filter := u.Query().Get("numericFilters")
	if !strings.HasPrefix(filter, "created_at_i>") {
		t.Fatalf("numericFilters=%q, want created_at_i>", filter)
	}
	since, err := strconv.ParseInt(strings.TrimPrefix(filter, "created_at_i>"), 10, 64)
	if err != nil {
		t.Fatalf("numericFilters=%q: %v", filter, err)
	}
	age := time.Since(time.Unix(since, 0))
	if age < 7*24*time.Hour-time.Minute || age > 7*24*time.Hour+time.Minute {
		t.Errorf("created_at_i bound is %s old, want one week", age.Round(time.Second))
	}
}

// TestHackernewsLive runs Request and Response against the real Algolia API.
// It stays out of `go test ./...` unless METASUCHERENGINE_LIVE_TESTS=1.
func TestHackernewsLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to run live engine tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	eng := newHackernewsForTest(t)
	client := netx.NewClient(config.Outgoing{EnableHTTP2: true, MaxRequestTimeout: 8})

	for _, tc := range []struct {
		name      string
		timeRange string
	}{
		{name: "relevance"},
		{name: "time range", timeRange: models.TimeRangeWeek},
	} {
		q := &models.SearchQuery{Query: "golang", PageNo: 1, TimeRange: tc.timeRange}
		req, err := eng.Request(ctx, q)
		if err != nil {
			t.Fatalf("%s: Request: %v", tc.name, err)
		}
		resp, err := client.Do(ctx, req)
		if err != nil {
			t.Fatalf("%s: live request %s: %v", tc.name, req.URL, err)
		}
		out, err := eng.Response(ctx, resp, q)
		if err != nil {
			t.Fatalf("%s: Response: %v", tc.name, err)
		}
		if len(out.Results) < 3 {
			t.Fatalf("%s: live response returned %d results, want >= 3", tc.name, len(out.Results))
		}
		t.Logf("%s: %s -> %d results, first %q %s", tc.name, req.URL, len(out.Results), out.Results[0].Title, out.Results[0].URL)
		for i, res := range out.Results {
			if res.Title == "" || !strings.HasPrefix(res.URL, "http") || res.PublishedDate == nil {
				t.Errorf("%s: result %d incomplete: %+v", tc.name, i, res)
			}
		}
	}
}
