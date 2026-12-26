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

// gdeltFixture loads the saved live answer to query=climate (2026-12-26).
func gdeltFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "gdelt.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

func TestGdeltInfo(t *testing.T) {
	info := newGdeltEngine(config.EngineConfig{Name: "gdelt", Engine: "gdelt"}).Info()
	if info.Key != "gdelt" || info.Shortcut != "gd" {
		t.Fatalf("key/shortcut = %q/%q, want gdelt/gd", info.Key, info.Shortcut)
	}
	want := map[string]bool{models.CategoryNews: true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
	// artlist selects by record count, so there is no second page to ask for.
	if info.Paging {
		t.Error("paging = true, want false (maxrecords has no offset)")
	}
	if info.MaxPage != 1 {
		t.Errorf("max_page = %d, want 1", info.MaxPage)
	}
	if !info.TimeRange {
		t.Error("time range = false, want true (timespan=1d/1w/1m/1y)")
	}

	// The key has to be registered, or settings.yml could not enable it.
	if _, err := engine.New(config.EngineConfig{Name: "gdelt", Engine: "gdelt"}); err != nil {
		t.Fatalf("engine.New(gdelt): %v", err)
	}
}

func TestGdeltRequest(t *testing.T) {
	eng := newGdeltEngine(config.EngineConfig{Name: "gdelt", Engine: "gdelt"})

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "climate"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, gdeltSearchURL+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, gdeltSearchURL+"?")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"query":      "climate",
		"mode":       "artlist",
		"format":     "json",
		"maxrecords": "20",
	} {
		if got := parsed.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if span := parsed.Query().Get("timespan"); span != "" {
		t.Errorf("timespan = %q without a time range, want none", span)
	}
	if accept := req.Header.Get("Accept"); accept != "application/json" {
		t.Errorf("Accept = %q, want application/json", accept)
	}

	// A time range becomes the matching timespan window.
	for rangeValue, want := range map[string]string{
		"day":   "1d",
		"week":  "1w",
		"month": "1m",
		"year":  "1y",
	} {
		req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "climate", TimeRange: rangeValue})
		if err != nil {
			t.Fatalf("Request with time_range=%s: %v", rangeValue, err)
		}
		if req == nil {
			t.Fatalf("Request with time_range=%s returned nil", rangeValue)
		}
		parsed, err = url.Parse(req.URL)
		if err != nil {
			t.Fatalf("parse request url: %v", err)
		}
		if got := parsed.Query().Get("timespan"); got != want {
			t.Errorf("timespan with time_range=%s = %q, want %q", rangeValue, got, want)
		}
	}

	// DOC 2.0 syntax characters never reach the endpoint.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: `climate ("change") [2026] | report;`})
	if err != nil {
		t.Fatalf("Request with operators: %v", err)
	}
	parsed, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := parsed.Query().Get("query"); got != "climate change 2026 report" {
		t.Errorf("query = %q, want the operators stripped", got)
	}

	// Nothing searchable left, or a page artlist cannot serve: opt out.
	for _, query := range []*models.SearchQuery{
		{Query: `"()"`},
		{Query: "climate", PageNo: 2},
	} {
		req, err = eng.Request(context.Background(), query)
		if err != nil {
			t.Fatalf("Request(%q, page %d): %v", query.Query, query.PageNo, err)
		}
		if req != nil {
			t.Errorf("Request(%q, page %d) = %q, want nil", query.Query, query.PageNo, req.URL)
		}
	}
}

func TestGdeltResponse(t *testing.T) {
	eng := newGdeltEngine(config.EngineConfig{Name: "gdelt", Engine: "gdelt"})
	resp := &netx.Response{
		StatusCode: 200,
		URL:        gdeltSearchURL + "?query=climate&mode=artlist&format=json&maxrecords=20",
		Body:       gdeltFixture(t),
	}

	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "climate"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 records of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q is not absolute", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if runes := len([]rune(res.Content)); runes > gdeltSnippetRunes {
			t.Errorf("result %d: snippet is %d runes, want at most %d", i, runes, gdeltSnippetRunes)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d (%s): published date not parsed from seendate", i, res.URL)
		}
		if res.Engine != "gdelt" {
			t.Errorf("result %d: engine = %q, want gdelt", i, res.Engine)
		}
	}

	// Pinning the top hit catches a renamed JSON field.
	first := out.Results[0]
	if first.URL != "https://www.ammonnews.net/article/1053882" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.HasPrefix(first.Title, "الأردن") {
		t.Errorf("first title = %q, want the Arabic headline", first.Title)
	}
	if first.Content != "ammonnews.net · Arabic · Jordan" {
		t.Errorf("first content = %q, want domain · language · country", first.Content)
	}
	if got := first.PublishedDate.UTC().Format(time.RFC3339); got != "2026-12-20T12:15:00Z" {
		t.Errorf("first published = %q, want 2026-12-20T12:15:00Z", got)
	}
	if !strings.HasPrefix(first.ThumbnailSrc, "https://www.ammonnews.net/image.php") {
		t.Errorf("first thumbnail = %q, want the socialimage", first.ThumbnailSrc)
	}
	if first.Metadata["domain"] != "ammonnews.net" || first.Metadata["language"] != "Arabic" {
		t.Errorf("first metadata = %v", first.Metadata)
	}

	// A hit outside the United States still resolves with its own country.
	var english *models.Result
	for i := range out.Results {
		if out.Results[i].Metadata["country"] == "Nigeria" {
			english = &out.Results[i]
			break
		}
	}
	if english == nil {
		t.Fatal("no Nigerian record in the fixture")
	}
	if english.Content != "vanguardngr.com · English · Nigeria" {
		t.Errorf("Nigerian content = %q", english.Content)
	}
}

func TestGdeltResponseEmpty(t *testing.T) {
	eng := newGdeltEngine(config.EngineConfig{Name: "gdelt", Engine: "gdelt"})

	// No match is an empty articles array, not an error.
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        gdeltSearchURL,
		Body:       []byte(`{"articles": []}`),
	}, &models.SearchQuery{Query: "zqxjvbnmplokij"})
	if err != nil {
		t.Fatalf("Response on empty answer: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("results = %d, want 0", len(out.Results))
	}

	// A throttled or malformed answer must surface, not pass silently.
	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        gdeltSearchURL,
		Body:       []byte("Please limit requests to one every 5 seconds"),
	}, &models.SearchQuery{Query: "climate"}); err == nil {
		t.Error("Response on non-JSON body: err = nil, want a parse error")
	}
}
