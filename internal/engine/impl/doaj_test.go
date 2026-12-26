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

// doajFixtures keeps the saved live answers of this engine in one place.
func doajFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "doaj.json"))
	if err != nil {
		t.Fatalf("read fixture doaj.json: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture doaj.json is empty")
	}
	return body
}

// newDoaj builds the engine through the registry, so the test also covers
// registration and the settings mapping.
func newDoaj(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "doaj", Engine: "doaj"})
	if err != nil {
		t.Fatalf("engine.New(doaj): %v", err)
	}
	return eng
}

func TestDoajInfo(t *testing.T) {
	info := newDoaj(t).Info()
	if info.Key != "doaj" {
		t.Errorf("key = %q, want doaj", info.Key)
	}
	if info.Shortcut != "doaj" {
		t.Errorf("shortcut = %q, want doaj", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != doajMaxPage {
		t.Errorf("max page = %d, want %d", info.MaxPage, doajMaxPage)
	}
	want := map[string]bool{"science": true, "scientific publications": true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v miss %v", info.Categories, want)
	}
}

func TestDoajRequest(t *testing.T) {
	eng := newDoaj(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "graph neural network", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, doajSearchURL+"graph%20neural%20network?") {
		t.Errorf("url = %q, want the query as an escaped path segment", req.URL)
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := parsed.Query().Get("page"); got != "2" {
		t.Errorf("page = %q, want 2", got)
	}
	if got := parsed.Query().Get("pageSize"); got != "20" {
		t.Errorf("pageSize = %q, want 20", got)
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "graph", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	// An empty query is not sent.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "   "})
	if err != nil {
		t.Fatalf("Request empty query: %v", err)
	}
	if req != nil {
		t.Errorf("Request empty query = %q, want nil", req.URL)
	}
}

// TestDoajEscape covers the characters net/url leaves alone in a path segment
// but DOAJ would read as query syntax.
func TestDoajEscape(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"graph neural network", "graph%20neural%20network"},
		{"C++", "C%2B%2B"},
		{"R&D", "R%26D"},
		{"a=b", "a%3Db"},
		{"100%", "100%25"},
		{"naïve", "na%C3%AFve"},
		{"safe-._~", "safe-._~"},
	} {
		if got := doajEscape(tc.in); got != tc.want {
			t.Errorf("doajEscape(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDoajResponse(t *testing.T) {
	eng := newDoaj(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        doajSearchURL + "graph%20neural%20network?page=1&pageSize=20",
		Body:       doajFixture(t),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "graph neural network"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" || res.URL == "" || res.Content == "" {
			t.Errorf("result %d (%s): empty field %+v", i, res.URL, res)
		}
		if !strings.HasPrefix(res.URL, "https://") && !strings.HasPrefix(res.URL, "http://") {
			t.Errorf("result %d: url %q is not absolute", i, res.URL)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
		if runes := []rune(res.Content); len(runes) > doajSnippet+1 {
			t.Errorf("result %d: snippet is %d runes, want <= %d", i, len(runes), doajSnippet+1)
		}
	}

	// The fixture is the real answer to "graph neural network"; pinning the top
	// hit catches a renamed field (bibjson.link, bibjson.year, ...).
	first := out.Results[0]
	if first.Title != "A multi-branch network for cooperative spectrum sensing via attention-based and CNN feature fusion" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://doi.org/10.1038/s41598-026-36031-1" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.HasPrefix(first.Content, "In cognitive radio (CR) systems") {
		t.Errorf("first content = %q, want the abstract without its heading", first.Content)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from bibjson.year/month")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-01-01" {
		t.Errorf("first published date = %q, want 2026-01-01", got)
	}
	if got := first.Metadata["doi"]; got != "10.1038/s41598-026-36031-1" {
		t.Errorf("first metadata doi = %q", got)
	}
	if got := first.Metadata["journal"]; got != "Scientific Reports" {
		t.Errorf("first metadata journal = %q", got)
	}
}

// TestDoajDateFallbacks covers the citation fallback for records without an
// abstract and the article page used when a hit has no link and no DOI.
func TestDoajDateFallbacks(t *testing.T) {
	if date := doajDate(doajBib{Year: "2024", Month: "13"}); date == nil || date.Month() != time.January {
		t.Errorf("out of range month should fall back to January, got %v", date)
	}
	if date := doajDate(doajBib{Year: "unknown"}); date != nil {
		t.Errorf("unparsable year should not produce a date, got %v", date)
	}

	hit := doajHit{
		ID: "abc123",
		Bibjson: doajBib{
			Title: "A record without a link",
			Year:  "2020",
		},
	}
	if got := doajLink(hit); got != doajArticleURL+"abc123" {
		t.Errorf("link = %q, want the doaj.org article page", got)
	}
	if got := doajCitation(hit.Bibjson); got != "2020" {
		t.Errorf("citation = %q, want the year alone", got)
	}
}

// TestDoajLive queries the real API. It is skipped unless METASUCHERENGINE_LIVE_TESTS=1 so
// that `go test ./...` stays offline and deterministic.
func TestDoajLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live DOAJ API")
	}
	eng := newDoaj(t)
	q := &models.SearchQuery{Query: "graph neural network", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		if errors.Is(err, netx.ErrBlocked) {
			t.Skipf("live DOAJ refused the request: %v", err)
		}
		t.Fatalf("live GET %s: %v", req.URL, err)
	}

	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("live answer gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || res.URL == "" || res.Content == "" {
			t.Errorf("live result %d (%s): empty field", i, res.URL)
		}
	}
	t.Logf("live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
