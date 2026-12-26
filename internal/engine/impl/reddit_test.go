package impl

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// redditFixture loads testdata/reddit.json. Unlike the other engine fixtures
// this one is not a capture of a live answer: reddit.com replies
// "403 Blocked" to every host in this network (browser UA, descriptive UA,
// api./old. hosts alike), so the file follows the documented Listing schema of
// /search.json instead. The parser assertions therefore check field mapping and
// the block wall, not that Reddit still sends those fields today.
func redditFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "reddit.json"))
	if err != nil {
		t.Fatalf("read fixture reddit.json: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture reddit.json is empty")
	}
	return body
}

// newReddit builds the engine through the registry, so registration and the
// settings mapping are covered too.
func newReddit(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "reddit",
		Engine:     "reddit",
		Shortcut:   "re",
		Categories: []string{"social media"},
	})
	if err != nil {
		t.Fatalf("engine.New(reddit): %v", err)
	}
	return eng
}

func TestRedditInfo(t *testing.T) {
	info := newReddit(t).Info()
	if info.Key != "reddit" {
		t.Errorf("key = %q, want reddit", info.Key)
	}
	if info.Shortcut != "re" {
		t.Errorf("shortcut = %q, want re", info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != "social media" {
		t.Errorf("categories = %v, want [social media]", info.Categories)
	}
	// /search.json has no offset parameter, so page 2 cannot be requested.
	if info.Paging {
		t.Error("paging = true, want false (no offset/after token available)")
	}
}

func TestRedditRequest(t *testing.T) {
	eng := newReddit(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "rust borrow checker", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, redditSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, redditSearchURL+"?")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":        "rust borrow checker",
		"limit":    "25",
		"sort":     "relevance",
		"raw_json": "1",
	} {
		if got := parsed.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if ua := req.Header.Get("User-Agent"); !strings.Contains(ua, "metasucherengine") {
		t.Errorf("User-Agent = %q, want a descriptive metasucherengine agent", ua)
	}
	if accept := req.Header.Get("Accept"); accept != "application/json" {
		t.Errorf("Accept = %q, want application/json", accept)
	}

	// Paging is unsupported: page 2 opts out rather than repeating page 1.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "rust", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("Request page 2 = %q, want nil", req.URL)
	}
}

func TestRedditResponse(t *testing.T) {
	eng := newReddit(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        redditSearchURL + "?q=rust",
		Body:       redditFixture(t),
	}

	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "rust"})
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
		if res.URL == "" {
			t.Errorf("result %d: empty url", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q does not start with http", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d: empty snippet", i)
		}
		if res.Engine != "reddit" {
			t.Errorf("result %d: engine = %q, want reddit", i, res.Engine)
		}
		if !strings.HasPrefix(res.URL, "https://www.reddit.com/r/") {
			t.Errorf("result %d: url %q is not a thread permalink", i, res.URL)
		}
	}

	// Self post: the permalink becomes the result URL and the selftext the
	// snippet, and created_utc becomes the publication date.
	first := out.Results[0]
	want := "https://www.reddit.com/r/rust/comments/1a2b3c4/what_are_the_best_resources_to_learn_rust_in_2026/"
	if first.URL != want {
		t.Errorf("first url = %q, want %q", first.URL, want)
	}
	if first.Title != "What are the best resources to learn Rust in 2026?" {
		t.Errorf("first title = %q", first.Title)
	}
	if !strings.Contains(first.Content, "exercises") {
		t.Errorf("first content = %q, want the selftext", first.Content)
	}
	if first.PublishedDate == nil {
		t.Error("first result: PublishedDate not parsed from created_utc")
	}
	if first.Metadata["subreddit"] != "r/rust" {
		t.Errorf("first metadata subreddit = %q, want r/rust", first.Metadata["subreddit"])
	}

	// Link post: no selftext, so the snippet describes the submission and the
	// external target is kept for the UI.
	second := out.Results[1]
	if second.Metadata["link"] != "https://blog.rust-lang.org/2025/02/20/Rust-1.85.0.html" {
		t.Errorf("second metadata link = %q", second.Metadata["link"])
	}
	if !strings.Contains(second.Content, "blog.rust-lang.org") {
		t.Errorf("second content = %q, want the submission host", second.Content)
	}
	if !strings.HasPrefix(second.ThumbnailSrc, "https://") {
		t.Errorf("second thumbnail = %q, want a thumbnail URL", second.ThumbnailSrc)
	}

	// "default" is a placeholder, not a thumbnail.
	if third := out.Results[2]; third.ThumbnailSrc != "" {
		t.Errorf("third thumbnail = %q, want empty for the \"default\" placeholder", third.ThumbnailSrc)
	}

	// A self post without body still needs a snippet.
	fourth := out.Results[3]
	if !strings.Contains(fourth.Content, "points") || !strings.Contains(fourth.Content, "comments") {
		t.Errorf("fourth content = %q, want a score/comment summary", fourth.Content)
	}
}

func TestRedditResponseBlocked(t *testing.T) {
	eng := newReddit(t)
	// netx already turns 403 into ErrBlocked, but a block page can also arrive
	// as 200 HTML; it must not be reported as a parse error.
	page := []byte(`<!DOCTYPE html><html><head><title>Blocked</title></head><body>You've been blocked by network security.</body></html>`)
	_, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: redditSearchURL, Body: page}, &models.SearchQuery{Query: "rust"})
	if err == nil {
		t.Fatal("Response on a block page = nil error, want an error")
	}
	if !strings.Contains(err.Error(), "blocked") {
		t.Errorf("error = %v, want it to mention the block", err)
	}
}

// TestRedditLive runs the whole path — Request, netx, Response — against
// reddit.com. Opt in with METASUCHERENGINE_LIVE_TESTS=1 so `go test` stays offline.
//
// Reddit answers 403 "Blocked" to datacenter addresses, so a block is logged
// and accepted instead of failing: the engine is disabled by default and the
// interesting question is whether the block is still there.
func TestRedditLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to run live engine tests")
	}
	eng := newReddit(t)
	query := &models.SearchQuery{Query: "rust", PageNo: 1}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, query)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		if errors.Is(err, netx.ErrBlocked) {
			status := 0
			if resp != nil {
				status = resp.StatusCode
			}
			t.Logf("live: reddit blocks this host (status %d, %v)", status, err)
			return
		}
		t.Fatalf("live request to %s: %v", req.URL, err)
	}
	out, err := eng.Response(ctx, resp, query)
	if err != nil {
		t.Fatalf("live Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("live results = %d, want >= 3 (status %d)", len(out.Results), resp.StatusCode)
	}
	t.Logf("live: status=%d bytes=%d results=%d first=%q", resp.StatusCode, len(resp.Body), len(out.Results), out.Results[0].Title)
}
