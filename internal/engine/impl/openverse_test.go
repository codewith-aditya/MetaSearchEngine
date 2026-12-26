package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// testOpenverse builds the engine through its registry factory so the test
// asserts against the same default metadata the instance uses.
func testOpenverse() *openverse {
	return newOpenverseEngine(config.EngineConfig{Name: "openverse", Engine: "openverse"})
}

// TestOpenverseInfo pins the contract entry: key, shortcut, category, paging.
func TestOpenverseInfo(t *testing.T) {
	info := testOpenverse().Info()
	if info.Key != "openverse" || info.Shortcut != "opv" {
		t.Fatalf("openverse: key/shortcut = %q/%q, want openverse/opv", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryImages {
		t.Fatalf("openverse: categories = %v, want [images]", info.Categories)
	}
	if !info.Paging {
		t.Fatal("openverse: paging must be enabled")
	}
}

// TestOpenverseRequest checks the query string the API documents.
func TestOpenverseRequest(t *testing.T) {
	eng := testOpenverse()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "cat", PageNo: 1})
	if err != nil {
		t.Fatalf("openverse: Request: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://api.openverse.org/v1/images/?") {
		t.Fatalf("openverse: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("openverse: parse request URL: %v", err)
	}
	if got := u.Query().Get("q"); got != "cat" {
		t.Errorf("openverse: q = %q, want cat", got)
	}
	if got := u.Query().Get("page_size"); got != "20" {
		t.Errorf("openverse: page_size = %q, want 20", got)
	}
	if got := u.Query().Get("page"); got != "1" {
		t.Errorf("openverse: page = %q, want 1", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "cat", PageNo: 3})
	if err != nil {
		t.Fatalf("openverse: Request page 3: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("openverse: parse request URL: %v", err)
	}
	if got := u.Query().Get("page"); got != "3" {
		t.Errorf("openverse: page = %q, want 3", got)
	}
}

// TestOpenverseResponse parses the saved live answer of
// https://api.openverse.org/v1/images/?q=cat&page_size=20&page=1
func TestOpenverseResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/openverse.json")
	if err != nil {
		t.Fatalf("openverse: read fixture: %v", err)
	}

	eng := testOpenverse()
	resp := &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://api.openverse.org/v1/images/?q=cat&page_size=20&page=1",
	}
	res, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "cat", PageNo: 1})
	if err != nil {
		t.Fatalf("openverse: Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("openverse: got %d results, want >= 3", len(res.Results))
	}

	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("openverse: result %d has an empty title", i)
		}
		if r.URL == "" {
			t.Errorf("openverse: result %d has an empty URL", i)
		}
		if !strings.HasPrefix(r.URL, "http") {
			t.Errorf("openverse: result %d URL %q is not absolute", i, r.URL)
		}
		if r.Engine != "openverse" {
			t.Errorf("openverse: result %d engine = %q, want openverse", i, r.Engine)
		}
		// An image engine is useless without the picture itself.
		if !strings.HasPrefix(r.ImgSrc, "http") {
			t.Errorf("openverse: result %d ImgSrc %q is not absolute", i, r.ImgSrc)
		}
		if !strings.HasPrefix(r.ThumbnailSrc, "http") {
			t.Errorf("openverse: result %d ThumbnailSrc %q is not absolute", i, r.ThumbnailSrc)
		}
		if r.Content == "" {
			t.Errorf("openverse: result %d has an empty licence line", i)
		}
	}
}

// TestOpenverseSkipsUnusableEntries covers the guard the live data rarely
// exercises: an entry with no http URL must not become a result.
func TestOpenverseSkipsUnusableEntries(t *testing.T) {
	body := []byte(`{"results":[
		{"title":"ok","url":"https://example.org/a.jpg","foreign_landing_url":"https://example.org/a","thumbnail":"https://example.org/a-thumb.jpg","creator":"someone","license":"by","license_version":"4.0","source":"flickr"},
		{"title":"no link at all","url":"","foreign_landing_url":"","thumbnail":""},
		{"title":"bad scheme","url":"ftp://example.org/b.jpg","foreign_landing_url":"ftp://example.org/b"}
	]}`)

	res, err := testOpenverse().Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("openverse: Response: %v", err)
	}
	if len(res.Results) != 1 {
		t.Fatalf("openverse: kept %d results, want 1: %+v", len(res.Results), res.Results)
	}
	got := res.Results[0]
	if got.URL != "https://example.org/a" {
		t.Errorf("openverse: URL = %q, want the landing page", got.URL)
	}
	if got.ImgSrc != "https://example.org/a.jpg" || got.ThumbnailSrc != "https://example.org/a-thumb.jpg" {
		t.Errorf("openverse: image fields = %q/%q", got.ImgSrc, got.ThumbnailSrc)
	}
}
