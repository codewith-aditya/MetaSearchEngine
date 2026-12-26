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

// testDeezer builds the engine through its registry factory so the test
// asserts against the same default metadata the instance uses.
func testDeezer() *deezer {
	return newDeezerEngine(config.EngineConfig{Name: "deezer", Engine: "deezer"})
}

// TestDeezerInfo pins the contract entry: key, shortcut, category, no paging.
func TestDeezerInfo(t *testing.T) {
	info := testDeezer().Info()
	if info.Key != "deezer" || info.Shortcut != "dz" {
		t.Fatalf("deezer: key/shortcut = %q/%q, want deezer/dz", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryMusic {
		t.Fatalf("deezer: categories = %v, want [music]", info.Categories)
	}
	if info.Paging {
		t.Fatal("deezer: paging must be disabled")
	}
}

// TestDeezerRequest checks q/limit/index, and that pageno is ignored while
// paging is off but honoured once the settings entry turns it on.
func TestDeezerRequest(t *testing.T) {
	eng := testDeezer()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "daft punk", PageNo: 1})
	if err != nil {
		t.Fatalf("deezer: Request: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://api.deezer.com/search?") {
		t.Fatalf("deezer: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("deezer: parse request URL: %v", err)
	}
	if got := u.Query().Get("q"); got != "daft punk" {
		t.Errorf("deezer: q = %q, want %q", got, "daft punk")
	}
	if got := u.Query().Get("limit"); got != "25" {
		t.Errorf("deezer: limit = %q, want 25", got)
	}
	if got := u.Query().Get("index"); got != "0" {
		t.Errorf("deezer: index = %q, want 0", got)
	}

	// Page 3 must still ask for the first page: the Info flag forbids paging.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "daft punk", PageNo: 3})
	if err != nil {
		t.Fatalf("deezer: Request page 3: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("deezer: parse request URL: %v", err)
	}
	if got := u.Query().Get("index"); got != "0" {
		t.Errorf("deezer: index = %q with paging off, want 0", got)
	}

	// A settings entry may opt into paging explicitly; then pageno counts.
	paging := true
	paged := newDeezerEngine(config.EngineConfig{Name: "deezer", Engine: "deezer", Paging: &paging})
	req, err = paged.Request(context.Background(), &models.SearchQuery{Query: "daft punk", PageNo: 3})
	if err != nil {
		t.Fatalf("deezer: Request paged: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("deezer: parse request URL: %v", err)
	}
	if got := u.Query().Get("index"); got != "50" {
		t.Errorf("deezer: index = %q with paging on, want 50", got)
	}
}

// TestDeezerResponse parses a saved Deezer answer in the shape of
// https://api.deezer.com/search?q=...&limit=25&index=0
//
// Provenance note: on the day the fixture was captured, /search answered 200
// with {"data":[],"total":285} from this host (Deezer strips track hits for
// some regions while still reporting a total), so the data array holds the
// verbatim track objects Deezer returned from
// https://api.deezer.com/playlist/908622995/tracks?limit=25 — the same item
// schema /search uses, including artist.name and album.cover_medium — wrapped
// in the search envelope.
func TestDeezerResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/deezer.json")
	if err != nil {
		t.Fatalf("deezer: read fixture: %v", err)
	}

	eng := testDeezer()
	resp := &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://api.deezer.com/search?q=daft%20punk&limit=25&index=0",
	}
	res, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "daft punk", PageNo: 1})
	if err != nil {
		t.Fatalf("deezer: Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("deezer: got %d results, want >= 3", len(res.Results))
	}

	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("deezer: result %d has an empty title", i)
		}
		if r.URL == "" {
			t.Errorf("deezer: result %d has an empty URL", i)
		}
		if !strings.HasPrefix(r.URL, "http") {
			t.Errorf("deezer: result %d URL %q is not absolute", i, r.URL)
		}
		if r.Engine != "deezer" {
			t.Errorf("deezer: result %d engine = %q, want deezer", i, r.Engine)
		}
		if !strings.HasPrefix(r.URL, "https://www.deezer.com/track/") {
			t.Errorf("deezer: result %d URL %q is not a track page", i, r.URL)
		}
		if !strings.HasPrefix(r.ImgSrc, "http") || !strings.HasPrefix(r.ThumbnailSrc, "http") {
			t.Errorf("deezer: result %d image fields = %q/%q", i, r.ImgSrc, r.ThumbnailSrc)
		}
		// Content is "artist · album · m:ss".
		if strings.Count(r.Content, "·") < 2 {
			t.Errorf("deezer: result %d content = %q, want artist, album and duration", i, r.Content)
		}
		if r.Metadata["artist"] == "" || r.Metadata["album"] == "" {
			t.Errorf("deezer: result %d metadata = %v", i, r.Metadata)
		}
	}

	if !strings.Contains(res.Results[0].Content, "The Beatles") {
		t.Errorf("deezer: first content = %q, want the artist name", res.Results[0].Content)
	}
}

// TestDeezerEmptyAndError covers the two statuses the list endpoint never
// gives a proper HTTP error for: a depleted page and a quota error object.
func TestDeezerEmptyAndError(t *testing.T) {
	eng := testDeezer()

	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"data":[],"total":285,"next":"https://api.deezer.com/search?q=x&limit=25&index=25"}`),
	}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("deezer: Response on empty page: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("deezer: empty page produced %d results", len(res.Results))
	}

	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"error":{"type":"Exception","message":"Quota limit exceeded","code":4}}`),
	}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("deezer: quota error object was not reported as an error")
	}
}
