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

// bingNewsFixtureEndpoint is the URL the saved fixture was fetched from.
const bingNewsFixtureEndpoint = "https://www.bing.com/news/search?q=golang&first=1"

func newBingNewsEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "bing news",
		Engine:     "bing_news",
		Shortcut:   "bin",
		Categories: []string{"news"},
	})
	if err != nil {
		t.Fatalf("engine.New(bing_news): %v", err)
	}
	return eng
}

func TestBingNewsInfo(t *testing.T) {
	info := newBingNewsEngine(t).Info()
	if info.Key != "bing_news" || info.Shortcut != "bin" {
		t.Errorf("info = %q/%q, want bing_news/bin", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryNews {
		t.Errorf("categories = %v, want [news]", info.Categories)
	}
	if !info.Paging || !info.TimeRange {
		t.Errorf("paging/time-range = %v/%v, want true/true", info.Paging, info.TimeRange)
	}
}

func TestBingNewsRequest(t *testing.T) {
	eng := newBingNewsEngine(t)
	ctx := context.Background()

	cases := []struct {
		name  string
		query models.SearchQuery
		first string
		qft   string
		skip  bool
	}{
		{name: "page 1", query: models.SearchQuery{Query: "golang", PageNo: 1}, first: "1"},
		{name: "page 2", query: models.SearchQuery{Query: "golang", PageNo: 2}, first: "11"},
		{name: "past day", query: models.SearchQuery{Query: "golang", PageNo: 1, TimeRange: "day"}, first: "1", qft: `interval="7"`},
		{name: "past month", query: models.SearchQuery{Query: "golang", PageNo: 1, TimeRange: "month"}, first: "1", qft: `interval="9"`},
		{name: "year has no interval", query: models.SearchQuery{Query: "golang", PageNo: 1, TimeRange: "year"}, first: "1"},
		{name: "beyond max page", query: models.SearchQuery{Query: "golang", PageNo: 99}, skip: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := eng.Request(ctx, &tc.query)
			if err != nil {
				t.Fatalf("Request: %v", err)
			}
			if tc.skip {
				if req != nil {
					t.Fatalf("Request = %v, want nil beyond MaxPage", req.URL)
				}
				return
			}
			if req == nil {
				t.Fatal("Request = nil")
			}
			if !strings.HasPrefix(req.URL, "https://www.bing.com/news/search?") {
				t.Errorf("url = %q, want the news/search endpoint", req.URL)
			}
			u, err := url.Parse(req.URL)
			if err != nil {
				t.Fatalf("url.Parse(%q): %v", req.URL, err)
			}
			if got := u.Query().Get("first"); got != tc.first {
				t.Errorf("first = %q, want %q", got, tc.first)
			}
			if got := u.Query().Get("qft"); got != tc.qft {
				t.Errorf("qft = %q, want %q", got, tc.qft)
			}
		})
	}
}

func TestBingNewsResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/bing_news.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := newBingNewsEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: body, URL: bingNewsFixtureEndpoint}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}

	dated := 0
	years := map[int]bool{}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("results[%d] (%s): empty title", i, res.URL)
		}
		if res.URL == "" {
			t.Errorf("results[%d] %q: empty URL", i, res.Title)
			continue
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("results[%d] URL = %q, want an absolute http(s) URL", i, res.URL)
		}
		if res.Engine != "bing news" {
			t.Errorf("results[%d] Engine = %q, want %q", i, res.Engine, "bing news")
		}
		if res.Content == "" {
			t.Errorf("results[%d] Content is empty, want the card snippet", i)
		}
		if res.PublishedDate != nil {
			dated++
			years[res.PublishedDate.Year()] = true
			if res.PublishedDate.After(time.Now().Add(24 * time.Hour)) {
				t.Errorf("results[%d] PublishedDate = %v is in the future", i, res.PublishedDate)
			}
		}
	}

	// The fixture holds two cards with an absolute date and three with a
	// relative age only; the parser must read the first and skip the latter.
	if dated != 2 {
		t.Errorf("dated results = %d, want 2 (relative ages must stay nil)", dated)
	}
	if !years[2021] || !years[2019] {
		t.Errorf("published years = %v, want 2019 and 2021 from the aria-label dates", years)
	}
}

// TestBingNewsNoInventedDate checks that a card without any machine readable
// date keeps PublishedDate nil instead of guessing from "5y".
func TestBingNewsNoInventedDate(t *testing.T) {
	const markup = `<div class="algocore" id="algocore">` +
		`<div class="news-card newsitem cardcommon" data-url="https://example.com/story" data-title="Example story">` +
		`<div class="news-card-body"><div class="caption"><div class="t_s"><div class="t_t">` +
		`<div class="source set_top"><a href="/news/search?q=site%3aexample.com">example.com</a>` +
		`<span aria-label="5 years ago"><div class="ns_sc_tm" aria-hidden="true">5y</div></span></div>` +
		`<a class="title" href="https://example.com/story"><h2 class=" ns_hd_h2">Example story</h2></a>` +
		`</div><div class="snippet">A snippet about nothing.</div></div></div></div>` +
		`</div>`

	eng := newBingNewsEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: []byte(markup), URL: bingNewsFixtureEndpoint}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(out.Results))
	}
	res := out.Results[0]
	if res.PublishedDate != nil {
		t.Errorf("PublishedDate = %v, want nil for a relative-only timestamp", res.PublishedDate)
	}
	if res.Title != "Example story" {
		t.Errorf("Title = %q", res.Title)
	}
	if res.URL != "https://example.com/story" {
		t.Errorf("URL = %q", res.URL)
	}
	if res.Content != "A snippet about nothing." {
		t.Errorf("Content = %q", res.Content)
	}
}
