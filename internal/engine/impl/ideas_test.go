package impl

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// ideasFixture loads the saved live answer of the IDEAS search form: the
// untouched body of a POST to /cgi-bin/htsearch2 with
// q=monetary+policy&cmd=Search&np=0, captured 2026-12-27.
func ideasFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "ideas.html"))
	if err != nil {
		t.Fatalf("read fixture ideas.html: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture ideas.html is empty")
	}
	return body
}

func newIdeas(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "ideas", Engine: "ideas"})
	if err != nil {
		t.Fatalf("engine.New(ideas): %v", err)
	}
	return eng
}

func TestIdeasInfo(t *testing.T) {
	info := newIdeas(t).Info()
	if info.Key != "ideas" {
		t.Errorf("key = %q, want ideas", info.Key)
	}
	if info.Shortcut != "ideas" {
		t.Errorf("shortcut = %q, want ideas", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != ideasMaxPage {
		t.Errorf("max page = %d, want %d", info.MaxPage, ideasMaxPage)
	}
	if info.Timeout != ideasTimeout {
		t.Errorf("timeout = %v, want the engine's %v", info.Timeout, ideasTimeout)
	}
	want := map[string]bool{"science": true, "scientific publications": true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v miss %v", info.Categories, want)
	}
}

func TestIdeasRequest(t *testing.T) {
	eng := newIdeas(t)

	// The site's GET endpoint answers with the page chrome only, so the search
	// has to be the form post its own search box sends.
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "monetary policy", PageNo: 3})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 3")
	}
	if req.Method != "POST" {
		t.Errorf("method = %q, want POST", req.Method)
	}
	if req.URL != ideasSearchURL {
		t.Errorf("url = %q, want %q", req.URL, ideasSearchURL)
	}
	for key, want := range map[string]string{
		"q":   "monetary policy",
		"cmd": "Search",
		// np is zero-based: page 3 is the third window of ten hits.
		"np": "2",
	} {
		if got := req.Form.Get(key); got != want {
			t.Errorf("form %s = %q, want %q", key, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "monetary policy"})
	if err != nil {
		t.Fatalf("Request page 1: %v", err)
	}
	if got := req.Form.Get("np"); got != "0" {
		t.Errorf("np = %q on page 1, want 0", got)
	}

	// Past the last page the engine opts out instead of paging a backend that
	// would rather not be walked that deep.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "monetary policy", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	// An empty query has nothing to search for.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "   "})
	if err != nil {
		t.Fatalf("Request empty query: %v", err)
	}
	if req != nil {
		t.Errorf("Request empty query = %q, want nil", req.URL)
	}
}

func TestIdeasResponse(t *testing.T) {
	eng := newIdeas(t)
	resp := &netx.Response{StatusCode: 200, URL: ideasSearchURL, Body: ideasFixture(t)}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "monetary policy"})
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
		if !strings.HasPrefix(res.URL, "https://ideas.repec.org/") {
			t.Errorf("result %d: url %q is not an IDEAS page", i, res.URL)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
		// The site bolds matched terms, so titles and abstracts must arrive as
		// text, not as markup.
		if strings.ContainsAny(res.Title, "<>") || strings.ContainsAny(res.Content, "<>") {
			t.Errorf("result %d: markup survived in %q / %q", i, res.Title, res.Content)
		}
		if runes := []rune(res.Content); len(runes) > ideasSnippetChars+1 {
			t.Errorf("result %d: snippet is %d runes, want <= %d", i, len(runes), ideasSnippetChars+1)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d: PublishedDate not parsed from the citation line", i)
		}
	}

	// Pin the first hit: title and link come from the <a> inside the item, the
	// citation line and the abstract from around it.
	first := out.Results[0]
	if first.Title != "Cross-Country and Cross-Sector Analysis of Transparency of Monetary and Financial Policies" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://ideas.repec.org/p/imf/imfwpa/2003-094.html" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.HasPrefix(first.Content, "International monetary Fund (2003) — In this paper we construct indices") {
		t.Errorf("first content = %q, want the citation line and the abstract", first.Content)
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2003-01-01" {
		t.Errorf("first published date = %q, want 2003-01-01", got)
	}

	// The citation counter and the RePEc handle that follow the abstract must
	// not leak into the snippet.
	if strings.Contains(first.Content, "citations)") || strings.Contains(first.Content, "MyIDEAS") {
		t.Errorf("first content leaks the tail of the item: %q", first.Content)
	}
}

// TestIdeasHelpers covers the string work the markup does not: the year of a
// citation line and the rune safe clip.
func TestIdeasHelpers(t *testing.T) {
	if date := ideasDate("Bordo, Michael D. (2003):"); date == nil {
		t.Fatal("ideasDate returned nil for a citation with a year")
	} else if got := date.Format("2006-01-02"); got != "2003-01-01" {
		t.Errorf("ideasDate = %q, want 2003-01-01", got)
	}
	if date := ideasDate("No year here"); date != nil {
		t.Errorf("ideasDate = %v, want nil without a year", date)
	}
	if date := ideasDate("Institution (1234):"); date != nil {
		t.Errorf("ideasDate = %v, want nil for an implausible year", date)
	}

	clipped := ideasClip(strings.Repeat("ä", ideasSnippetChars+20), ideasSnippetChars)
	if got := len([]rune(clipped)); got != ideasSnippetChars+1 {
		t.Errorf("clipped length = %d runes, want %d", got, ideasSnippetChars+1)
	}
	if !strings.HasSuffix(clipped, "…") {
		t.Errorf("clipped = %q, want an ellipsis", clipped[len(clipped)-3:])
	}

	// The inline emphasis of the abstract belongs to the snippet; the citation
	// counter and the RePEc handle that follow it do not.
	fragment := []byte(`<ol class="list-group"><li class="list-group-item">
		Bordo, Michael D. (2003):
		<a href="/p/x.html" target="_blank">Title</a>
		<hr>First <b>bold</b> sentence.<font color="green">(3&nbsp;citations)</font>
		<br><i>RePEc:x:y</i><span>Save to MyIDEAS</span></li></ol>`)
	doc := engine.ParseHTML(fragment)
	item := engine.FindOne(doc, "//li")
	if item == nil {
		t.Fatal("synthetic item not parsed")
	}
	if got := ideasAbstract(item); got != "First bold sentence." {
		t.Errorf("ideasAbstract = %q, want the abstract without the trailing markup", got)
	}
	if got := ideasCitation(item); got != "Bordo, Michael D. (2003):" {
		t.Errorf("ideasCitation = %q", got)
	}
}
