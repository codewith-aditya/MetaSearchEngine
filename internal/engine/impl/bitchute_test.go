package impl

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// newBitchuteEngine builds the engine through the registry.
func newBitchuteEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "bitchute", Engine: "bitchute"})
	if err != nil {
		t.Fatalf("engine.New(bitchute): %v", err)
	}
	return eng
}

// TestBitchuteResponse runs the captured answer through Response and asserts
// the invariants every engine owes the orchestrator.
func TestBitchuteResponse(t *testing.T) {
	eng := newBitchuteEngine(t)
	body, err := os.ReadFile(filepath.Join("testdata", "bitchute.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        bitchuteSearchURL,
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
		if !strings.HasPrefix(res.URL, "https://www.bitchute.com/video/") {
			t.Errorf("result %d: url = %q, want an absolute video page", i, res.URL)
		}
		if strings.Contains(res.Title, "<") {
			t.Errorf("result %d: title %q still carries markup", i, res.Title)
		}
		if n := utf8.RuneCountInString(res.Content); n > 300 {
			t.Errorf("result %d: content is %d runes, want <= 300", i, n)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	// The capture is "json" on a BitChute search: the first hit is the C#
	// lecture, its relative video_url is resolved, the pre-rendered duration
	// and the RFC 3339 date are kept, and the category is decoded.
	first := out.Results[0]
	if first.URL != "https://www.bitchute.com/video/qIiF3H7Ci61h/" {
		t.Errorf("first url = %q, want the resolved video page", first.URL)
	}
	if !strings.Contains(first.Title, "C# Expert OOP") {
		t.Errorf("first title = %q, want the lecture title", first.Title)
	}
	if first.ThumbnailSrc != "https://static-3.bitchute.com/live/cover_images/z830LhYkI9oV/qIiF3H7Ci61h_640x360.jpg" {
		t.Errorf("first thumbnail = %q, want the CDN still", first.ThumbnailSrc)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result has no published date, want 2026-11-17")
	}
	if got := first.PublishedDate.Format("2006-01-02"); got != "2026-11-17" {
		t.Errorf("first published date = %q, want 2026-11-17", got)
	}
	for key, want := range map[string]string{
		"channel":  "SECourses",
		"length":   "1:56:02",
		"views":    "1",
		"category": "Science & Technology",
	} {
		if got := first.Metadata[key]; got != want {
			t.Errorf("first metadata %s = %q, want %q", key, got, want)
		}
	}
	if want := "SECourses · 1:56:02 · 1 view · Science & Technology"; first.Content != want {
		t.Errorf("first content = %q, want %q", first.Content, want)
	}
}

// TestBitchuteResponseRejects covers the shapes the capture does not contain:
// the validator's error array, a hit without an id or a name, a hit whose link
// is not absolute, and a body that is not JSON.
func TestBitchuteResponseRejects(t *testing.T) {
	eng := newBitchuteEngine(t)

	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 400,
		Body:       []byte(`{"errors":[{"context":"selection","message":"Required field missing"}]}`),
	}, &models.SearchQuery{Query: "x"})
	if err == nil || !strings.Contains(err.Error(), "Required field missing") {
		t.Errorf("error = %v, want the validator message", err)
	}

	// The id alone is not what makes a row usable - the link is. So a row
	// without a name and a row without video_url are dropped, while a row
	// whose duration is a number and whose date is malformed still renders.
	body := []byte(`{"video_count": 3, "videos": [
	  {"video_id": "abc", "video_name": "", "video_url": "/video/abc/"},
	  {"video_id": "def", "video_name": "No link", "video_url": ""},
	  {"video_id": "ghi", "video_name": "Tom &amp; Jerry on JSON", "video_url": "/video/ghi/",
	   "duration": 116, "view_count": 0, "date_published": "not-a-date",
	   "channel": {"channel_name": "Cartoons"}}
	]}`)
	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1 (the nameless and the link-less hits are dropped)", len(out.Results))
	}
	only := out.Results[0]
	if only.Title != "Tom & Jerry on JSON" {
		t.Errorf("title = %q, want the entity decoded", only.Title)
	}
	if only.URL != "https://www.bitchute.com/video/ghi/" {
		t.Errorf("url = %q, want the resolved video page", only.URL)
	}
	if only.Content != "Cartoons · 1:56 · 0 views" {
		t.Errorf("content = %q, want the numeric duration rendered as m:ss", only.Content)
	}
	if only.PublishedDate != nil {
		t.Errorf("published date = %v, want none for a malformed stamp", only.PublishedDate)
	}
	if only.Metadata["views"] != "" {
		t.Errorf("views metadata = %q, want it omitted for 0", only.Metadata["views"])
	}

	if _, err := eng.Response(context.Background(), &netx.Response{Body: []byte(`<html>`)}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("Response accepted a non JSON body, want an error")
	}

	empty, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"videos": [], "video_count": 0, "duration": 0.1}`),
	}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("empty answer: %v", err)
	}
	if len(empty.Results) != 0 {
		t.Errorf("empty answer returned %d results, want 0", len(empty.Results))
	}
}

func TestBitchuteRequest(t *testing.T) {
	eng := newBitchuteEngine(t)
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json & xml", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req.Method != "POST" {
		t.Errorf("method = %q, want POST (the endpoint answers 405 to GET)", req.Method)
	}
	if req.URL != bitchuteSearchURL {
		t.Errorf("url = %q, want the search endpoint", req.URL)
	}
	if got := req.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if got := req.Header.Get("Referer"); !strings.HasPrefix(got, "https://www.bitchute.com/search/?query=") {
		t.Errorf("Referer = %q, want the search page", got)
	}

	var sent bitchuteSearchQuery
	if err := json.Unmarshal(req.Body, &sent); err != nil {
		t.Fatalf("request body is not JSON: %v", err)
	}
	if sent.Query != "json & xml" || sent.Offset != 0 || sent.Limit != bitchutePageSize {
		t.Errorf("body = %+v, want the query and the first page", sent)
	}

	// Page 2 is a plain offset on the same endpoint.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if err := json.Unmarshal(req.Body, &sent); err != nil {
		t.Fatalf("page 2 body is not JSON: %v", err)
	}
	if sent.Offset != bitchutePageSize {
		t.Errorf("page 2 offset = %d, want %d", sent.Offset, bitchutePageSize)
	}

	// Past MaxPage the engine opts out instead of guessing an offset.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request beyond MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("request beyond MaxPage = %+v, want nil", req)
	}
}

func TestBitchuteLink(t *testing.T) {
	cases := map[string]string{
		"/video/qIiF3H7Ci61h/":              "https://www.bitchute.com/video/qIiF3H7Ci61h/",
		"https://www.bitchute.com/video/x/": "https://www.bitchute.com/video/x/",
		"http://www.bitchute.com/video/x/":  "https://www.bitchute.com/video/x/",
		"video/x/":                          "",
		"":                                  "",
	}
	for raw, want := range cases {
		if got := bitchuteLink(raw); got != want {
			t.Errorf("bitchuteLink(%q) = %q, want %q", raw, got, want)
		}
	}
}

// TestBitchuteFixtureStillDecodes guards against a truncated capture: the
// fixture has to carry the 20 videos of the answer, not an error body.
func TestBitchuteFixtureStillDecodes(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "bitchute.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var answer bitchuteAnswer
	if err := json.Unmarshal(body, &answer); err != nil {
		t.Fatalf("fixture is not the expected JSON: %v", err)
	}
	if len(answer.Videos) != 20 {
		t.Fatalf("fixture holds %d videos, want the captured 20", len(answer.Videos))
	}
	if answer.VideoCount < 20 || len(answer.Errors) != 0 {
		t.Fatalf("fixture holds video_count %d and %d errors, want a full answer", answer.VideoCount, len(answer.Errors))
	}
}

// TestBitchuteInfo pins the contract entry: key, shortcut, category and the
// offset paging the API supports.
func TestBitchuteInfo(t *testing.T) {
	info := newBitchuteEngine(t).Info()
	if info.Key != "bitchute" || info.Shortcut != "bit" {
		t.Fatalf("bitchute: key/shortcut = %q/%q, want bitchute/bit", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryVideos {
		t.Fatalf("bitchute: categories = %v, want [videos]", info.Categories)
	}
	if !info.Paging || info.MaxPage != 5 {
		t.Fatalf("bitchute: paging = %v, max page = %d, want on/5", info.Paging, info.MaxPage)
	}
	if info.Timeout != bitchuteTimeout {
		t.Fatalf("bitchute: timeout = %v, want %v", info.Timeout, bitchuteTimeout)
	}
}
