package impl

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// ntrsFixture loads the saved live answer of the NTRS search API: the untouched
// body of a POST with {"q":"moon landing","page":{"size":10,"from":0}}, captured
// 2026-12-27.
func ntrsFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "ntrs.json"))
	if err != nil {
		t.Fatalf("read fixture ntrs.json: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture ntrs.json is empty")
	}
	return body
}

func newNtrs(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "ntrs", Engine: "ntrs"})
	if err != nil {
		t.Fatalf("engine.New(ntrs): %v", err)
	}
	return eng
}

func TestNtrsInfo(t *testing.T) {
	info := newNtrs(t).Info()
	if info.Key != "ntrs" {
		t.Errorf("key = %q, want ntrs", info.Key)
	}
	if info.Shortcut != "ntrs" {
		t.Errorf("shortcut = %q, want ntrs", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != ntrsMaxPage {
		t.Errorf("max page = %d, want %d", info.MaxPage, ntrsMaxPage)
	}
	if info.Timeout != ntrsTimeout {
		t.Errorf("timeout = %v, want the engine's %v", info.Timeout, ntrsTimeout)
	}
	want := map[string]bool{"science": true, "scientific publications": true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v miss %v", info.Categories, want)
	}
}

func TestNtrsRequest(t *testing.T) {
	eng := newNtrs(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "moon landing", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "POST" {
		t.Errorf("method = %q, want POST", req.Method)
	}
	if req.URL != ntrsSearchURL {
		t.Errorf("url = %q, want %q", req.URL, ntrsSearchURL)
	}
	if got := req.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("content type = %q, want application/json", got)
	}

	var body ntrsQuery
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	if body.Query != "moon landing" {
		t.Errorf("q = %q", body.Query)
	}
	if body.Page.Size != ntrsPerPage {
		t.Errorf("page.size = %d, want %d", body.Page.Size, ntrsPerPage)
	}
	// The API pages with an offset: page 2 starts at hit 10.
	if body.Page.From != 10 {
		t.Errorf("page.from = %d, want 10", body.Page.From)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "moon landing", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: ""})
	if err != nil {
		t.Fatalf("Request empty query: %v", err)
	}
	if req != nil {
		t.Errorf("Request empty query = %q, want nil", req.URL)
	}
}

func TestNtrsResponse(t *testing.T) {
	eng := newNtrs(t)
	resp := &netx.Response{StatusCode: 200, URL: ntrsSearchURL, Body: ntrsFixture(t)}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "moon landing"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 10 {
		t.Fatalf("results = %d, want the 10 records of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || res.Content == "" {
			t.Errorf("result %d (%s): empty title or content", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, ntrsSiteURL) {
			t.Errorf("result %d: url %q is not a NTRS citation page", i, res.URL)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
		if runes := []rune(res.Content); len(runes) > ntrsSnippetChars+1 {
			t.Errorf("result %d: snippet is %d runes, want <= %d", i, len(runes), ntrsSnippetChars+1)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d: PublishedDate not parsed from distributionDate", i)
		}
	}

	first := out.Results[0]
	if first.Title != "Reconstruction of the Apollo 11 Moon Landing Final Descent Trajectory" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://ntrs.nasa.gov/citations/20220007267" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.HasPrefix(first.Content, "Technical Memorandum — Relatively limited data on the Apollo 11") {
		t.Errorf("first content = %q, want the readable type and the abstract", first.Content)
	}
	if got := first.Metadata["type"]; got != "Technical Memorandum" {
		t.Errorf("first metadata type = %q", got)
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2022-08-24" {
		t.Errorf("first published date = %q, want 2022-08-24", got)
	}
}

// TestNtrsHelpers covers the two conversions the fixture cannot show for every
// record: the STI type codes and the seven-digit timestamps.
func TestNtrsHelpers(t *testing.T) {
	for in, want := range map[string]string{
		"TECHNICAL_MEMORANDUM": "Technical Memorandum",
		"CONFERENCE_PAPER":     "Conference Paper",
		"OTHER":                "Other",
		"":                     "",
	} {
		if got := ntrsLabel(in); got != want {
			t.Errorf("ntrsLabel(%q) = %q, want %q", in, got, want)
		}
	}

	// distributionDate carries seven fractional digits; created and modified the
	// same.
	date := ntrsDate("2022-08-24T04:00:00.0000000+00:00")
	if date == nil {
		t.Fatal("ntrsDate returned nil for a seven-digit timestamp")
	}
	if got := date.UTC().Format("2006-01-02"); got != "2022-08-24" {
		t.Errorf("ntrsDate = %q, want 2022-08-24", got)
	}
	if date := ntrsDate("2022-08-24"); date == nil {
		t.Error("ntrsDate returned nil for a plain date")
	}
	if date := ntrsDate("not a date"); date != nil {
		t.Errorf("ntrsDate = %v, want nil", date)
	}

	clipped := ntrsClip(strings.Repeat("ü", ntrsSnippetChars+5), ntrsSnippetChars)
	if got := len([]rune(clipped)); got != ntrsSnippetChars+1 {
		t.Errorf("clipped length = %d runes, want %d", got, ntrsSnippetChars+1)
	}
}
