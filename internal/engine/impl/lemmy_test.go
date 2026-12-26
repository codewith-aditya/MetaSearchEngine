package impl

import (
	"context"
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

// lemmyFixture loads testdata/lemmy.json, a live /api/v3/search answer from
// lemmy.world (q=rust, type_=Posts, sort=TopAll, limit=20, page=1).
func lemmyFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "lemmy.json"))
	if err != nil {
		t.Fatalf("read fixture lemmy.json: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture lemmy.json is empty")
	}
	return body
}

// newLemmy builds the engine through the registry, so registration and the
// settings mapping are covered too.
func newLemmy(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "lemmy",
		Engine:     "lemmy",
		Shortcut:   "ly",
		Categories: []string{"social media"},
	})
	if err != nil {
		t.Fatalf("engine.New(lemmy): %v", err)
	}
	return eng
}

func TestLemmyInfo(t *testing.T) {
	info := newLemmy(t).Info()
	if info.Key != "lemmy" {
		t.Errorf("key = %q, want lemmy", info.Key)
	}
	if info.Shortcut != "ly" {
		t.Errorf("shortcut = %q, want ly", info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != "social media" {
		t.Errorf("categories = %v, want [social media]", info.Categories)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if !info.TimeRange {
		t.Error("time range = false, want true (sort=TopDay/TopWeek/TopMonth/TopYear)")
	}
}

func TestLemmyRequest(t *testing.T) {
	eng := newLemmy(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "rust", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, lemmyDefaultInstance+"/api/v3/search?") {
		t.Errorf("url = %q, want prefix %q", req.URL, lemmyDefaultInstance+"/api/v3/search?")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":     "rust",
		"type_": "Posts",
		"sort":  "TopAll",
		"limit": "20",
		"page":  "2",
	} {
		if got := parsed.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if accept := req.Header.Get("Accept"); accept != "application/json" {
		t.Errorf("Accept = %q, want application/json", accept)
	}

	// A time range becomes the matching sort value, which is the only date
	// filter the API offers.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "rust", PageNo: 1, TimeRange: "week"})
	if err != nil {
		t.Fatalf("Request with time range: %v", err)
	}
	parsed, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := parsed.Query().Get("sort"); got != "TopWeek" {
		t.Errorf("sort with time_range=week = %q, want TopWeek", got)
	}
	if got := parsed.Query().Get("page"); got != "1" {
		t.Errorf("page with PageNo=0-or-1 = %q, want 1", got)
	}

	// The instance is configurable, because Lemmy is federated.
	other, err := engine.New(config.EngineConfig{
		Name:       "lemmy",
		Engine:     "lemmy",
		Shortcut:   "ly",
		Categories: []string{"social media"},
		Extra:      map[string]any{"base_url": "https://lemmy.ml/"},
	})
	if err != nil {
		t.Fatalf("engine.New(lemmy, base_url): %v", err)
	}
	req, err = other.Request(context.Background(), &models.SearchQuery{Query: "rust", PageNo: 1})
	if err != nil {
		t.Fatalf("Request with base_url: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://lemmy.ml/api/v3/search?") {
		t.Errorf("url with base_url = %q, want the configured instance", req.URL)
	}
}

func TestLemmyResponse(t *testing.T) {
	eng := newLemmy(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        lemmyDefaultInstance + "/api/v3/search?q=rust&type_=Posts&sort=TopAll&limit=20&page=1",
		Body:       lemmyFixture(t),
	}

	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "rust", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	dated, thumbed := 0, 0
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
		if res.Engine != "lemmy" {
			t.Errorf("result %d: engine = %q, want lemmy", i, res.Engine)
		}
		if res.PublishedDate != nil {
			dated++
		}
		if res.ThumbnailSrc != "" {
			thumbed++
		}
	}
	if dated == 0 {
		t.Error("no result carries a PublishedDate parsed from post.published")
	}
	if thumbed == 0 {
		t.Error("no result carries a thumbnail parsed from post.thumbnail_url")
	}

	// The fixture is the live answer to q=rust sorted by TopAll, so the top hit
	// is pinned: a regression in the JSON paths shows up as a wrong first result.
	first := out.Results[0]
	if first.Title != "Why Defederating from Facebook/Meta is So Important" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://ploum.net/2023-06-23-how-to-kill-decentralised-networks.html" {
		t.Errorf("first url = %q, want the submitted link", first.URL)
	}
	if !strings.Contains(first.Content, "defederate") {
		t.Errorf("first content = %q, want the post body", first.Content)
	}
	if first.Metadata["community"] != "fediverse" {
		t.Errorf("first metadata community = %q, want fediverse", first.Metadata["community"])
	}
	if first.Metadata["author"] != "sapient_cogbag" {
		t.Errorf("first metadata author = %q, want sapient_cogbag", first.Metadata["author"])
	}
	if first.PublishedDate == nil || first.PublishedDate.Year() != 2023 {
		t.Errorf("first published = %v, want 2023", first.PublishedDate)
	}
}

func TestLemmyResponseEmpty(t *testing.T) {
	eng := newLemmy(t)
	// A miss is a 200 with empty lists, not an error.
	body := []byte(`{"type_":"Posts","comments":[],"posts":[],"communities":[],"users":[]}`)
	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: lemmyDefaultInstance, Body: body}, &models.SearchQuery{Query: "zzzz"})
	if err != nil {
		t.Fatalf("Response on a miss: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("results = %d, want 0", len(out.Results))
	}
}

// TestLemmyLive runs the whole path — Request, netx, Response — against the
// real instance. Opt in with METASUCHERENGINE_LIVE_TESTS=1 so `go test` stays offline.
func TestLemmyLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to run live engine tests")
	}
	eng := newLemmy(t)
	query := &models.SearchQuery{Query: "rust", PageNo: 1}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, query)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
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
