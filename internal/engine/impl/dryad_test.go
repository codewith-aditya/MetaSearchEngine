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

// dryadFixture loads the saved live answer of the Dryad search API: the
// untouched body of a GET with q=RNA sequencing&per_page=10, captured
// 2026-12-27.
func dryadFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "dryad.json"))
	if err != nil {
		t.Fatalf("read fixture dryad.json: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture dryad.json is empty")
	}
	return body
}

func newDryad(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "dryad", Engine: "dryad"})
	if err != nil {
		t.Fatalf("engine.New(dryad): %v", err)
	}
	return eng
}

func TestDryadInfo(t *testing.T) {
	info := newDryad(t).Info()
	if info.Key != "dryad" {
		t.Errorf("key = %q, want dryad", info.Key)
	}
	if info.Shortcut != "dryad" {
		t.Errorf("shortcut = %q, want dryad", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != dryadMaxPage {
		t.Errorf("max page = %d, want %d", info.MaxPage, dryadMaxPage)
	}
	if info.Timeout != dryadTimeout {
		t.Errorf("timeout = %v, want the engine's %v", info.Timeout, dryadTimeout)
	}
	want := map[string]bool{"science": true, "scientific publications": true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v miss %v", info.Categories, want)
	}
}

func TestDryadRequest(t *testing.T) {
	eng := newDryad(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "RNA sequencing", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, dryadSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, dryadSearchURL+"?")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":        "RNA sequencing",
		"per_page": "10",
		"page":     "2",
	} {
		if got := parsed.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "RNA", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "\t"})
	if err != nil {
		t.Fatalf("Request empty query: %v", err)
	}
	if req != nil {
		t.Errorf("Request empty query = %q, want nil", req.URL)
	}
}

func TestDryadResponse(t *testing.T) {
	eng := newDryad(t)
	resp := &netx.Response{StatusCode: 200, URL: dryadSearchURL, Body: dryadFixture(t)}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "RNA sequencing"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 10 {
		t.Fatalf("results = %d, want the 10 datasets of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || res.Content == "" {
			t.Errorf("result %d (%s): empty title or content", i, res.URL)
		}
		// Dryad registers most datasets under its own prefix, but a dataset that
		// was deposited through an institutional repository keeps that DOI.
		if !strings.HasPrefix(res.URL, "https://doi.org/10.") {
			t.Errorf("result %d: url %q is not a DOI resolver link", i, res.URL)
		}
		if strings.Contains(res.URL, "doi:") {
			t.Errorf("result %d: url %q keeps the doi: prefix", i, res.URL)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
		// The abstract arrives as HTML; no tag may survive into the snippet.
		if strings.ContainsAny(res.Content, "<>") {
			t.Errorf("result %d: markup survived in the snippet: %q", i, res.Content)
		}
		if runes := []rune(res.Content); len(runes) > dryadSnippetChars+1 {
			t.Errorf("result %d: snippet is %d runes, want <= %d", i, len(runes), dryadSnippetChars+1)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d: PublishedDate not parsed from publicationDate", i)
		}
	}

	first := out.Results[0]
	if first.Title != "RNA-sequencing of endometrial explants" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://doi.org/10.5061/dryad.ns1rn8prn" {
		t.Errorf("first url = %q, want the doi: prefix stripped", first.URL)
	}
	if !strings.HasPrefix(first.Content, "Sandra Recuero, José María Sánchez, Sandra Bagés-Arnal and 6 more — Seminal plasma (SP)") {
		t.Errorf("first content = %q, want the author list and the abstract", first.Content)
	}
	if got := first.Metadata["doi"]; got != "10.5061/dryad.ns1rn8prn" {
		t.Errorf("first metadata doi = %q", got)
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2021-01-15" {
		t.Errorf("first published date = %q, want 2021-01-15", got)
	}
}

// TestDryadHelpers covers the shapes the fixture does not hold: a record without
// an identifier, an author list below the limit and an abstract with emphasis.
func TestDryadHelpers(t *testing.T) {
	if got := dryadURL(dryadDataset{ID: 99}); got != "" {
		t.Errorf("url = %q, want empty without an identifier", got)
	}
	if got := dryadDOI(dryadDataset{Identifier: "doi:10.5061/dryad.x"}); got != "10.5061/dryad.x" {
		t.Errorf("doi = %q", got)
	}
	if got := dryadDOI(dryadDataset{Identifier: "10.5061/dryad.y"}); got != "10.5061/dryad.y" {
		t.Errorf("doi = %q, want the bare identifier kept", got)
	}

	dataset := dryadDataset{
		Identifier: "doi:10.5061/dryad.z",
		Authors:    []dryadAuthor{{FirstName: "Ada", LastName: "Lovelace"}},
		Abstract:   "<p>Two <b>measles</b> samples.</p>",
	}
	if got := dryadContent(dataset); got != "Ada Lovelace — Two measles samples." {
		t.Errorf("content = %q", got)
	}

	// A dataset without authors and without an abstract keeps whatever the API
	// gives: nothing. The parser must not invent a snippet.
	if got := dryadContent(dryadDataset{Identifier: "doi:10.5061/dryad.q"}); got != "" {
		t.Errorf("content = %q, want empty", got)
	}

	clipped := dryadClip(strings.Repeat("ç", dryadSnippetChars+5), dryadSnippetChars)
	if got := len([]rune(clipped)); got != dryadSnippetChars+1 {
		t.Errorf("clipped length = %d runes, want %d", got, dryadSnippetChars+1)
	}
}
