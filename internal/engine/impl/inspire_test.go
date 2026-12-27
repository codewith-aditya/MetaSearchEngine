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

// inspireFixture loads the saved live answer of the INSPIRE-HEP literature API:
// the untouched body of a GET with q=higgs boson&size=10 and the field list the
// engine sends, captured 2026-12-27.
func inspireFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "inspire.json"))
	if err != nil {
		t.Fatalf("read fixture inspire.json: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture inspire.json is empty")
	}
	return body
}

func newInspire(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "inspire", Engine: "inspire"})
	if err != nil {
		t.Fatalf("engine.New(inspire): %v", err)
	}
	return eng
}

func TestInspireInfo(t *testing.T) {
	info := newInspire(t).Info()
	if info.Key != "inspire" {
		t.Errorf("key = %q, want inspire", info.Key)
	}
	if info.Shortcut != "inspire" {
		t.Errorf("shortcut = %q, want inspire", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != inspireMaxPage {
		t.Errorf("max page = %d, want %d", info.MaxPage, inspireMaxPage)
	}
	if info.Timeout != inspireTimeout {
		t.Errorf("timeout = %v, want the engine's %v", info.Timeout, inspireTimeout)
	}
	want := map[string]bool{"science": true, "scientific publications": true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v miss %v", info.Categories, want)
	}
}

func TestInspireRequest(t *testing.T) {
	eng := newInspire(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "higgs boson", PageNo: 3})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 3")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, inspireSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, inspireSearchURL+"?")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":    "higgs boson",
		"size": "10",
		"page": "3",
		// Without the field list the API answers with full records — two
		// megabytes for ten hits.
		"fields": inspireFields,
	} {
		if got := parsed.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "higgs", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "   "})
	if err != nil {
		t.Fatalf("Request empty query: %v", err)
	}
	if req != nil {
		t.Errorf("Request empty query = %q, want nil", req.URL)
	}
}

func TestInspireResponse(t *testing.T) {
	eng := newInspire(t)
	resp := &netx.Response{StatusCode: 200, URL: inspireSearchURL, Body: inspireFixture(t)}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "higgs boson"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 10 {
		t.Fatalf("results = %d, want the 10 hits of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || res.Content == "" {
			t.Errorf("result %d (%s): empty title or content", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q is not absolute", i, res.URL)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
		if runes := []rune(res.Content); len(runes) > inspireSnippetChars+1 {
			t.Errorf("result %d: snippet is %d runes, want <= %d", i, len(runes), inspireSnippetChars+1)
		}
	}

	first := out.Results[0]
	if first.Title != "The Higgs boson in the CP-violating NB-LSSM" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://doi.org/10.1140/epjc/s10052-026-15520-7" {
		t.Errorf("first url = %q, want the DOI resolver", first.URL)
	}
	if !strings.HasPrefix(first.Content, "Dong, Xing-Xing, Zhang, Wen-Hui, Guo, Cai and 2 more · Eur.Phys.J.C 86 (2026) 457 — This study investigates") {
		t.Errorf("first content = %q, want authors, journal reference and abstract", first.Content)
	}
	if got := first.Metadata["doi"]; got != "10.1140/epjc/s10052-026-15520-7" {
		t.Errorf("first metadata doi = %q", got)
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-03-06" {
		t.Errorf("first published date = %q, want 2026-03-06", got)
	}

	// The third record has neither a DOI nor an arXiv identifier, so it has to
	// fall back to the INSPIRE record page.
	third := out.Results[2]
	if third.URL != "https://inspirehep.net/literature/1655786" {
		t.Errorf("third url = %q, want the record page", third.URL)
	}
	if _, ok := third.Metadata["doi"]; ok {
		t.Errorf("third metadata carries a doi: %v", third.Metadata)
	}
}

// TestInspireHelpers covers the address preference and the journal reference
// renderer.
func TestInspireHelpers(t *testing.T) {
	withDoi := inspireMetadata{
		ControlNumber: 1,
		DOIs:          []inspireDOI{{Value: "10.1000/x"}},
		ArxivEprints:  []inspireArxiv{{Value: "2603.06162"}},
	}
	if got := inspireURL(withDoi); got != "https://doi.org/10.1000/x" {
		t.Errorf("url = %q, want the DOI first", got)
	}

	withArxiv := inspireMetadata{ControlNumber: 1, ArxivEprints: []inspireArxiv{{Value: "2603.06162"}}}
	if got := inspireURL(withArxiv); got != "https://arxiv.org/abs/2603.06162" {
		t.Errorf("url = %q, want the arXiv abstract page", got)
	}
	if got := inspireURL(inspireMetadata{}); got != "" {
		t.Errorf("url = %q, want empty without any identifier", got)
	}

	if got := inspireReference([]inspireJournalRef{{JournalTitle: "Phys.Rev.D", JournalVolume: "110", Year: 2024}}); got != "Phys.Rev.D 110 (2024)" {
		t.Errorf("reference = %q", got)
	}
	if got := inspireReference([]inspireJournalRef{{Artid: "x"}}); got != "" {
		t.Errorf("reference = %q, want empty without a journal title", got)
	}

	// Titles repeat across a record (translated, alternative); the first wins and
	// an empty one is skipped.
	titles := inspireMetadata{Titles: []inspireTitle{{}, {Title: "Second"}}}
	if got := inspireTitleOf(titles); got != "Second" {
		t.Errorf("title = %q", got)
	}

	clipped := inspireClip(strings.Repeat("π", inspireSnippetChars+5), inspireSnippetChars)
	if got := len([]rune(clipped)); got != inspireSnippetChars+1 {
		t.Errorf("clipped length = %d runes, want %d", got, inspireSnippetChars+1)
	}
}
