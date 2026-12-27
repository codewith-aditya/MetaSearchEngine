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

// plosFixture loads the saved live answer of the PLOS Solr API: the untouched
// body of a GET with q=CRISPR&rows=10&wt=json, captured 2026-12-27.
func plosFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "plos.json"))
	if err != nil {
		t.Fatalf("read fixture plos.json: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture plos.json is empty")
	}
	return body
}

func newPlos(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "plos", Engine: "plos"})
	if err != nil {
		t.Fatalf("engine.New(plos): %v", err)
	}
	return eng
}

func TestPlosInfo(t *testing.T) {
	info := newPlos(t).Info()
	if info.Key != "plos" {
		t.Errorf("key = %q, want plos", info.Key)
	}
	if info.Shortcut != "plos" {
		t.Errorf("shortcut = %q, want plos", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != plosMaxPage {
		t.Errorf("max page = %d, want %d", info.MaxPage, plosMaxPage)
	}
	if info.Timeout != plosTimeout {
		t.Errorf("timeout = %v, want the engine's %v", info.Timeout, plosTimeout)
	}
	want := map[string]bool{"science": true, "scientific publications": true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v miss %v", info.Categories, want)
	}
}

func TestPlosRequest(t *testing.T) {
	eng := newPlos(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "CRISPR", PageNo: 3})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 3")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, plosSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, plosSearchURL+"?")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":    "CRISPR",
		"rows": "10",
		// Solr pages with an offset, not with a page number.
		"start": "20",
		"wt":    "json",
		"fl":    plosFields,
	} {
		if got := parsed.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "CRISPR", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestPlosResponse(t *testing.T) {
	eng := newPlos(t)
	resp := &netx.Response{StatusCode: 200, URL: plosSearchURL, Body: plosFixture(t)}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "CRISPR"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 10 {
		t.Fatalf("results = %d, want the 10 docs of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || res.Content == "" {
			t.Errorf("result %d (%s): empty title or content", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "https://doi.org/10.1371/journal.") {
			t.Errorf("result %d: url %q is not a PLOS DOI", i, res.URL)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
		if runes := []rune(res.Content); len(runes) > plosSnippetChars+1 {
			t.Errorf("result %d: snippet is %d runes, want <= %d", i, len(runes), plosSnippetChars+1)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d: PublishedDate not parsed from publication_date", i)
		}
	}

	first := out.Results[0]
	if first.Title != "Diverse CRISPRs Evolving in Human Microbiomes" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://doi.org/10.1371/journal.pgen.1002441" {
		t.Errorf("first url = %q, want the DOI resolver", first.URL)
	}
	if !strings.HasPrefix(first.Content, "PLoS Genetics · Mina Rho, Yu-Wei Wu, Haixu Tang and 2 more — CRISPR (Clustered") {
		t.Errorf("first content = %q, want journal, authors and abstract", first.Content)
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2012-06-13" {
		t.Errorf("first published date = %q, want 2012-06-13", got)
	}
}

// TestPlosError covers the Solr error document: a malformed query is answered
// with a 200, so the parser has to turn it into an error itself.
func TestPlosError(t *testing.T) {
	eng := newPlos(t)
	body := []byte(`{"responseHeader":{"status":400},"error":{"msg":"org.apache.solr.search.SyntaxError: Cannot parse 'a:': Encountered \"<EOF>\"","code":400}}`)
	resp := &netx.Response{StatusCode: 200, URL: plosSearchURL, Body: body}
	if _, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "a:"}); err == nil {
		t.Fatal("Response accepted an error document")
	}
}

// TestPlosQuery covers the Solr escaping: a colon or a bracket would be read as
// syntax and fail the search.
func TestPlosQuery(t *testing.T) {
	cases := map[string]string{
		"CRISPR":             "CRISPR",
		"covid-19: a review": `covid\-19\: a review`,
		"[draft] (2020)":     `\[draft\] \(2020\)`,
		"a && b || c":        `a \&\& b \|\| c`,
		"what?":              `what\?`,
		"":                   "",
	}
	for in, want := range cases {
		if got := plosQuery(in); got != want {
			t.Errorf("plosQuery(%q) = %q, want %q", in, got, want)
		}
	}

	if got := plosStripTags("A <i>B</i> C<br/>D"); got != "A B CD" {
		t.Errorf("plosStripTags = %q", got)
	}
	clipped := plosClip(strings.Repeat("é", plosSnippetChars+5), plosSnippetChars)
	if got := len([]rune(clipped)); got != plosSnippetChars+1 {
		t.Errorf("clipped length = %d runes, want %d", got, plosSnippetChars+1)
	}
}
