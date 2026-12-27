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

// newSepiaEngine builds the engine through the registry, with an optional
// base_url override.
func newSepiaEngine(t *testing.T, baseURL string) engine.Engine {
	t.Helper()
	cfg := config.EngineConfig{Name: "sepiasearch", Engine: "sepiasearch"}
	if baseURL != "" {
		cfg.Extra = map[string]any{"base_url": baseURL}
	}
	eng, err := engine.New(cfg)
	if err != nil {
		t.Fatalf("engine.New(sepiasearch): %v", err)
	}
	return eng
}

// sepiaResults runs the captured index answer through Response and asserts the
// invariants every engine owes the orchestrator.
func sepiaResults(t *testing.T, eng engine.Engine, fixture, endpoint string) *engine.Results {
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
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}
	return out
}

func TestSepiaSearchInfo(t *testing.T) {
	info := newSepiaEngine(t, "").Info()
	if info.Key != "sepiasearch" {
		t.Errorf("key = %q, want sepiasearch", info.Key)
	}
	if info.Shortcut != "sps" {
		t.Errorf("shortcut = %q, want sps", info.Shortcut)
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
	// The index and the single instance must stay distinguishable in the UI
	// and in the bang table.
	if peerTube := newPeerTubeEngine(t, "").Info(); peerTube.Shortcut == info.Shortcut || peerTube.Name == info.Name {
		t.Errorf("sepiasearch collides with peertube: %q / %q", info.Name, info.Shortcut)
	}
}

func TestSepiaSearchRequest(t *testing.T) {
	eng := newSepiaEngine(t, "")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, sepiaDefaultBase+"/api/v1/search/videos?") {
		t.Errorf("url = %q, want the default index", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"search": "json parser",
		"count":  "20",
		"start":  "20",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	// base_url moves the engine to a mirror.
	eng = newSepiaEngine(t, "https://sepia.example.org/")
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json"})
	if err != nil {
		t.Fatalf("Request with base_url: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://sepia.example.org/api/v1/search/videos?") {
		t.Errorf("url = %q, want the configured mirror", req.URL)
	}
}

func TestSepiaSearchResponse(t *testing.T) {
	eng := newSepiaEngine(t, "")
	out := sepiaResults(t, eng, "sepiasearch.json", sepiaDefaultBase+"/api/v1/search/videos?search=json&count=20&start=0")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 videos of the fixture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "`jq`: deal with `JSON` like a boss - Pamplemousse - JdLL2026" {
		t.Errorf("first title = %q", first.Title)
	}
	// Every hit of the index lives on another instance.
	if first.URL != "https://videos-libr.es/videos/watch/d56be14b-2fe1-40c5-a9fe-b7227906db1a" {
		t.Errorf("first url = %q, want the hosting instance page", first.URL)
	}
	for _, want := range []string{"JdLL", "56:37", "72 views", "French", "JSON est un format"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want %q", first.Content, want)
		}
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from publishedAt")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-06-04" {
		t.Errorf("first published date = %q, want 2026-06-04", got)
	}
	// The index rewrites every still through its own image proxy, with the
	// origin host base64 encoded into the path; the 480 px variant is picked.
	if first.ThumbnailSrc != "https://sepiasearch.org/images-proxy/Irxk8NZ2dZi_9tyNGZN74Q/dmlkZW9zLWxpYnIuZXM/aHR0cHM6Ly92aWRlb3MtbGlici5lcy9sYXp5LXN0YXRpYy90aHVtYm5haWxzL2QxZTEyNTQyLTZiMTMtNDA2MC04NGY2LWMzOTk5YmFkZmJmYS5wbmc" {
		t.Errorf("first thumbnail = %q, want the 480 px proxy URL", first.ThumbnailSrc)
	}
	for key, want := range map[string]string{
		"channel": "JdLL",
		"length":  "56:37",
		"views":   "72",
	} {
		if got := first.Metadata[key]; got != want {
			t.Errorf("first metadata %s = %q, want %q", key, got, want)
		}
	}

	// Different hosts on one page: the index is not a single instance.
	if out.Results[1].URL != "https://video.mateuaguilo.com/videos/watch/b8983e11-48a2-44e3-a760-5f487cd1e590" {
		t.Errorf("second url = %q, want the second host", out.Results[1].URL)
	}
}

// TestSepiaSearchResponseEmpty covers the empty index answer: a valid envelope
// with no hits is not an error, it is an empty page.
func TestSepiaSearchResponseEmpty(t *testing.T) {
	eng := newSepiaEngine(t, "")
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"total": 0, "data": []}`),
	}, &models.SearchQuery{Query: "zzzz"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("results = %d, want 0", len(out.Results))
	}

	if _, err := eng.Response(context.Background(), &netx.Response{Body: []byte(`not json`)}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("Response accepted a non JSON body, want an error")
	}
}
