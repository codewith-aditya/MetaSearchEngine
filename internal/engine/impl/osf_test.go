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

// osfFixture loads the saved live answer of the OSF node listing: the untouched
// body of a GET with filter[title]=memory&page[size]=10, captured 2026-12-27.
func osfFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "osf.json"))
	if err != nil {
		t.Fatalf("read fixture osf.json: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture osf.json is empty")
	}
	return body
}

func newOsf(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "osf", Engine: "osf"})
	if err != nil {
		t.Fatalf("engine.New(osf): %v", err)
	}
	return eng
}

func TestOsfInfo(t *testing.T) {
	info := newOsf(t).Info()
	if info.Key != "osf" {
		t.Errorf("key = %q, want osf", info.Key)
	}
	if info.Shortcut != "osf" {
		t.Errorf("shortcut = %q, want osf", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != osfMaxPage {
		t.Errorf("max page = %d, want %d", info.MaxPage, osfMaxPage)
	}
	if info.Timeout != osfTimeout {
		t.Errorf("timeout = %v, want the engine's %v", info.Timeout, osfTimeout)
	}
	want := map[string]bool{"science": true, "scientific publications": true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v miss %v", info.Categories, want)
	}
}

func TestOsfRequest(t *testing.T) {
	eng := newOsf(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "working memory", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, osfSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, osfSearchURL+"?")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	// The brackets are documented as filter[title] and page[size]; url.Values
	// percent-encodes them, which the API accepts.
	for key, want := range map[string]string{
		"filter[title]": "working memory",
		"page[size]":    "10",
		"page":          "2",
	} {
		if got := parsed.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "working memory", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: " "})
	if err != nil {
		t.Fatalf("Request empty query: %v", err)
	}
	if req != nil {
		t.Errorf("Request empty query = %q, want nil", req.URL)
	}
}

func TestOsfResponse(t *testing.T) {
	eng := newOsf(t)
	resp := &netx.Response{StatusCode: 200, URL: osfSearchURL, Body: osfFixture(t)}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "memory"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 10 {
		t.Fatalf("results = %d, want the 10 nodes of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || res.Content == "" {
			t.Errorf("result %d (%s): empty title or content", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "https://osf.io/") {
			t.Errorf("result %d: url %q is not an OSF page", i, res.URL)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d: PublishedDate not parsed from date_created", i)
		}
	}

	first := out.Results[0]
	if first.Title != "Working Memory Capacity and the Interleaving Effect in L2 French Pronunciation Learning" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://osf.io/v2fwc/" {
		t.Errorf("first url = %q, want links.html", first.URL)
	}
	// This node has no description at all: the snippet has to fall back to the
	// node type and the creation date instead of staying empty.
	if first.Content != "OSF project · added 2026-05-04" {
		t.Errorf("first content = %q, want the fallback line", first.Content)
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-05-04" {
		t.Errorf("first published date = %q, want 2026-05-04", got)
	}

	// The fifth node carries a description, which wins over the fallback.
	fifth := out.Results[4]
	if fifth.URL != "https://osf.io/92bq4/" {
		t.Fatalf("fifth url = %q, want https://osf.io/92bq4/", fifth.URL)
	}
	if !strings.HasPrefix(fifth.Content, "This project examines whether visual working memory") {
		t.Errorf("fifth content = %q, want the description", fifth.Content)
	}
}

// TestOsfHelpers covers the pieces the fixture does not exercise: a node that
// answers without a html link and the timestamp layout.
func TestOsfHelpers(t *testing.T) {
	node := osfNode{ID: "abcde"}
	if got := osfURL(node); got != "https://osf.io/abcde/" {
		t.Errorf("url = %q, want the id derived page", got)
	}
	if got := osfURL(osfNode{}); got != "" {
		t.Errorf("url = %q, want empty without id", got)
	}

	for _, value := range []string{"2026-05-04T06:06:06.068786", "2026-05-04T06:06:06", "2026-05-04"} {
		date := osfDate(value)
		if date == nil {
			t.Errorf("osfDate(%q) = nil", value)
			continue
		}
		if got := date.Format("2006-01-02"); got != "2026-05-04" {
			t.Errorf("osfDate(%q) = %q, want 2026-05-04", value, got)
		}
	}
	if date := osfDate(""); date != nil {
		t.Errorf("osfDate(%q) = %v, want nil", "", date)
	}

	clipped := osfClip(strings.Repeat("ß", osfSnippetChars+5), osfSnippetChars)
	if got := len([]rune(clipped)); got != osfSnippetChars+1 {
		t.Errorf("clipped length = %d runes, want %d", got, osfSnippetChars+1)
	}
}
