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

// coreFixture loads the saved live answer of the CORE v3 search API.
func coreFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "core.json"))
	if err != nil {
		t.Fatalf("read fixture core.json: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture core.json is empty")
	}
	return body
}

func newCore(t *testing.T, extra map[string]any) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "core", Engine: "core", Extra: extra})
	if err != nil {
		t.Fatalf("engine.New(core): %v", err)
	}
	return eng
}

func TestCoreInfo(t *testing.T) {
	info := newCore(t, nil).Info()
	if info.Key != "core" {
		t.Errorf("key = %q, want core", info.Key)
	}
	if info.Shortcut != "core" {
		t.Errorf("shortcut = %q, want core", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != coreMaxPage {
		t.Errorf("max page = %d, want %d", info.MaxPage, coreMaxPage)
	}
	want := map[string]bool{"science": true, "scientific publications": true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v miss %v", info.Categories, want)
	}
}

func TestCoreRequest(t *testing.T) {
	eng := newCore(t, nil)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "graph neural network", PageNo: 3})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 3")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	// The trailing slash is deliberate: without it the API answers a 301, and
	// the redirect counts against the anonymous request quota.
	if !strings.HasPrefix(req.URL, coreSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, coreSearchURL+"?")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":     "graph neural network",
		"limit": "10",
		// CORE pages with an offset: page 3 starts at hit 20.
		"offset": "20",
	} {
		if got := parsed.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if got := req.Header.Get("Authorization"); got != "" {
		t.Errorf("authorization = %q, want none without an api_key", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "graph", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

// TestCoreRequestAPIKey covers the optional key: the anonymous quota is ten
// requests, so an operator can raise it in settings.yml.
func TestCoreRequestAPIKey(t *testing.T) {
	eng := newCore(t, map[string]any{"api_key": "secret-token"})
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "graph neural network"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer secret-token" {
		t.Errorf("authorization = %q, want the bearer token", got)
	}
}

func TestCoreResponse(t *testing.T) {
	eng := newCore(t, nil)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        coreSearchURL,
		Body:       coreFixture(t),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "graph neural network"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 10 {
		t.Fatalf("results = %d, want the 10 records of the fixture", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" || res.URL == "" || res.Content == "" {
			t.Errorf("result %d (%s): empty field %+v", i, res.URL, res)
		}
		if !strings.HasPrefix(res.URL, "https://core.ac.uk/") {
			t.Errorf("result %d: url %q is not a CORE page", i, res.URL)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
		if runes := []rune(res.Content); len(runes) > coreSnippet+1 {
			t.Errorf("result %d: snippet is %d runes, want <= %d", i, len(runes), coreSnippet+1)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d: PublishedDate not parsed from publishedDate", i)
		}
	}

	first := out.Results[0]
	if first.Title != "A predictive model for secondary RNA structure using graph theory and a neural network" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://core.ac.uk/works/3888980" {
		t.Errorf("first url = %q, want the display link", first.URL)
	}
	if !strings.HasPrefix(first.Content, "Background Determining the secondary structure") {
		t.Errorf("first content = %q", first.Content)
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2010-01-01" {
		t.Errorf("first published date = %q, want 2010-01-01", got)
	}
	if got := first.Metadata["doi"]; got != "10.1186/1471-2105-11-s6-s21" {
		t.Errorf("first metadata doi = %q", got)
	}
	if got := first.Metadata["type"]; got != "research article" {
		t.Errorf("first metadata type = %q", got)
	}
	if got := first.Metadata["field"]; got != "computer science" {
		t.Errorf("first metadata field = %q", got)
	}
	if got := first.Metadata["language"]; got != "English" {
		t.Errorf("first metadata language = %q", got)
	}
}

// TestCoreFallbacks covers a record without a display link (the work page is
// built from the id) and the citation line used when the abstract is missing.
func TestCoreFallbacks(t *testing.T) {
	entry := coreEntry{
		ID:            42,
		Title:         "A work without links",
		Authors:       []coreName{{Name: "Ada Lovelace"}, {Name: "Grace Hopper"}, {Name: "Alan Turing"}, {Name: "Edsger Dijkstra"}},
		DocumentType:  "thesis",
		YearPublished: 1998,
	}
	if got := coreURL(entry); got != "https://core.ac.uk/works/42" {
		t.Errorf("url = %q, want the work page built from the id", got)
	}
	if got := coreCitation(entry); got != "Ada Lovelace, Grace Hopper, Alan Turing et al. · thesis · 1998" {
		t.Errorf("citation = %q", got)
	}

	// Without an id the deposited PDF is still a usable target.
	entry.ID = 0
	entry.DownloadURL = "https://core.ac.uk/download/1.pdf"
	if got := coreURL(entry); got != "https://core.ac.uk/download/1.pdf" {
		t.Errorf("url = %q, want the download link", got)
	}
}

// TestCoreLive queries the real API. It is skipped unless METASUCHERENGINE_LIVE_TESTS=1 so
// that `go test ./...` stays offline and deterministic, and skipped again when
// the anonymous quota answers 429 instead of a page.
func TestCoreLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live CORE API")
	}
	eng := newCore(t, nil)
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
			t.Skipf("live CORE refused the request (anonymous quota): %v", err)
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
