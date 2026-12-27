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

// figshareFixture loads the saved live answer of the figshare search API: the
// untouched body of a POST with {"search_for":"quantum computing",
// "page_size":10}, captured 2026-12-27.
func figshareFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "figshare.json"))
	if err != nil {
		t.Fatalf("read fixture figshare.json: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture figshare.json is empty")
	}
	return body
}

func newFigshare(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "figshare", Engine: "figshare"})
	if err != nil {
		t.Fatalf("engine.New(figshare): %v", err)
	}
	return eng
}

func TestFigshareInfo(t *testing.T) {
	info := newFigshare(t).Info()
	if info.Key != "figshare" {
		t.Errorf("key = %q, want figshare", info.Key)
	}
	if info.Shortcut != "fig" {
		t.Errorf("shortcut = %q, want fig", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != figshareMaxPage {
		t.Errorf("max page = %d, want %d", info.MaxPage, figshareMaxPage)
	}
	if info.Timeout != figshareTimeout {
		t.Errorf("timeout = %v, want the engine's %v", info.Timeout, figshareTimeout)
	}
	want := map[string]bool{"science": true, "scientific publications": true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v miss %v", info.Categories, want)
	}
}

func TestFigshareRequest(t *testing.T) {
	eng := newFigshare(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "quantum computing", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "POST" {
		t.Errorf("method = %q, want POST", req.Method)
	}
	if req.URL != figshareSearchURL {
		t.Errorf("url = %q, want %q", req.URL, figshareSearchURL)
	}
	// netx only fills Content-Type for form posts, so a JSON body has to carry
	// its own.
	if got := req.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("content type = %q, want application/json", got)
	}

	var body figshareQuery
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	if body.SearchFor != "quantum computing" {
		t.Errorf("search_for = %q", body.SearchFor)
	}
	if body.PageSize != figsharePerPage {
		t.Errorf("page_size = %d, want %d", body.PageSize, figsharePerPage)
	}
	if body.Page != 2 {
		t.Errorf("page = %d, want 2", body.Page)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "quantum computing"})
	if err != nil {
		t.Fatalf("Request page 1: %v", err)
	}
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatalf("decode page 1 body: %v", err)
	}
	if body.Page != 1 {
		t.Errorf("page = %d on page 1, want 1", body.Page)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "quantum", PageNo: eng.Info().MaxPage + 1})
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

func TestFigshareResponse(t *testing.T) {
	eng := newFigshare(t)
	resp := &netx.Response{StatusCode: 200, URL: figshareSearchURL, Body: figshareFixture(t)}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "quantum computing"})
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
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q is not absolute", i, res.URL)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
		if strings.ContainsAny(res.Title, "<>\n") {
			t.Errorf("result %d: title %q keeps markup or line breaks", i, res.Title)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d: PublishedDate not parsed from published_date", i)
		}
	}

	first := out.Results[0]
	if !strings.HasPrefix(first.Title, "Finite Lorentzian Staircases, Silver-Ratio Cascades") {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://figshare.com/articles/preprint/Untitled_Item/35496334" {
		t.Errorf("first url = %q, want url_public_html", first.URL)
	}
	if first.Content != "Preprint · DOI 10.6084/m9.figshare.35496334.v1" {
		t.Errorf("first content = %q", first.Content)
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-12-26" {
		t.Errorf("first published date = %q, want 2026-12-26", got)
	}

	// The third deposit is a journal contribution whose title carries the line
	// breaks of the upload form; it has to arrive as one clean line.
	third := out.Results[2]
	if !strings.HasPrefix(third.Content, "Journal contribution") {
		t.Errorf("third content = %q, want the type name capitalised", third.Content)
	}
	if !strings.HasPrefix(third.Title, "Computational Modeling of Functionalized Graphene Quantum Dots") {
		t.Errorf("third title = %q, want the line breaks collapsed into spaces", third.Title)
	}
}

// TestFigshareHelpers covers the record variants the fixture does not hold: a
// deposit page missing, an uploader's own markup, and an unknown id.
func TestFigshareHelpers(t *testing.T) {
	record := figshareRecord{ID: 7, DOI: "10.6084/m9.figshare.7"}
	if got := figshareURL(record); got != "https://doi.org/10.6084/m9.figshare.7" {
		t.Errorf("url = %q, want the DOI resolver", got)
	}

	record.DOI = ""
	if got := figshareURL(record); got != "https://figshare.com/articles/7" {
		t.Errorf("url = %q, want the article path", got)
	}
	if got := figshareURL(figshareRecord{}); got != "" {
		t.Errorf("url = %q, want empty for a record without id and DOI", got)
	}

	if got := figsharePlain("  <b>Ontogenesis,</b>\nPart&nbsp;4  "); got != "Ontogenesis, Part 4" {
		t.Errorf("plain = %q", got)
	}
	if got := figsharePlain("a &lt;b&gt; c"); got != "a <b> c" {
		t.Errorf("plain = %q, want the escaped markup kept as text", got)
	}
	if got := figshareUpperFirst("preprint"); got != "Preprint" {
		t.Errorf("upper first = %q", got)
	}
	if got := figshareUpperFirst(""); got != "" {
		t.Errorf("upper first = %q, want empty", got)
	}

	clipped := figshareClip(strings.Repeat("ö", figshareSnippetChars+5), figshareSnippetChars)
	if got := len([]rune(clipped)); got != figshareSnippetChars+1 {
		t.Errorf("clipped length = %d runes, want %d", got, figshareSnippetChars+1)
	}
}
