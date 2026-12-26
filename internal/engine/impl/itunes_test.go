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

// testItunes builds the engine through its registry factory so the test
// asserts against the same default metadata the instance uses.
func testItunes() *itunes {
	return newItunesEngine(config.EngineConfig{Name: "itunes", Engine: "itunes"})
}

// TestItunesInfo pins the contract entry: key, shortcut, category, paging.
func TestItunesInfo(t *testing.T) {
	info := testItunes().Info()
	if info.Key != "itunes" || info.Shortcut != "it" {
		t.Fatalf("itunes: key/shortcut = %q/%q, want itunes/it", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryMusic {
		t.Fatalf("itunes: categories = %v, want [music]", info.Categories)
	}
	if !info.Paging {
		t.Fatal("itunes: paging must be enabled")
	}
}

// TestItunesRequest checks the query string the API documents, including the
// page -> offset conversion.
func TestItunesRequest(t *testing.T) {
	eng := testItunes()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "daft punk", PageNo: 1})
	if err != nil {
		t.Fatalf("itunes: Request: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://itunes.apple.com/search?") {
		t.Fatalf("itunes: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("itunes: parse request URL: %v", err)
	}
	if got := u.Query().Get("term"); got != "daft punk" {
		t.Errorf("itunes: term = %q, want %q", got, "daft punk")
	}
	if got := u.Query().Get("limit"); got != "25" {
		t.Errorf("itunes: limit = %q, want 25", got)
	}
	if got := u.Query().Get("offset"); got != "0" {
		t.Errorf("itunes: offset = %q, want 0", got)
	}
	if got := u.Query().Get("media"); got != "music" {
		t.Errorf("itunes: media = %q, want music", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "daft punk", PageNo: 2})
	if err != nil {
		t.Fatalf("itunes: Request page 2: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("itunes: parse request URL: %v", err)
	}
	if got := u.Query().Get("offset"); got != "25" {
		t.Errorf("itunes: offset = %q, want 25", got)
	}
}

// TestItunesResponse parses the saved live answer of
// https://itunes.apple.com/search?term=daft%20punk&limit=25&offset=0&media=music
func TestItunesResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/itunes.json")
	if err != nil {
		t.Fatalf("itunes: read fixture: %v", err)
	}

	eng := testItunes()
	resp := &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://itunes.apple.com/search?term=daft%20punk&limit=25&offset=0&media=music",
	}
	res, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "daft punk", PageNo: 1})
	if err != nil {
		t.Fatalf("itunes: Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("itunes: got %d results, want >= 3", len(res.Results))
	}

	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("itunes: result %d has an empty title", i)
		}
		if r.URL == "" {
			t.Errorf("itunes: result %d has an empty URL", i)
		}
		if !strings.HasPrefix(r.URL, "http") {
			t.Errorf("itunes: result %d URL %q is not absolute", i, r.URL)
		}
		if r.Engine != "itunes" {
			t.Errorf("itunes: result %d engine = %q, want itunes", i, r.Engine)
		}
		// Music hits are expected to carry a cover and a duration line.
		if !strings.HasPrefix(r.ImgSrc, "http") {
			t.Errorf("itunes: result %d ImgSrc %q is not absolute", i, r.ImgSrc)
		}
		if !strings.HasSuffix(r.ImgSrc, "600x600bb.jpg") {
			t.Errorf("itunes: result %d ImgSrc %q was not upscaled", i, r.ImgSrc)
		}
		if r.Content == "" {
			t.Errorf("itunes: result %d has an empty content line", i)
		}
		if r.PublishedDate == nil {
			t.Errorf("itunes: result %d has no published date", i)
		}
	}

	// The catalogue appends "&uo=4" to its store links; the parser keeps the
	// url intact but must not rewrite the host.
	if !strings.Contains(res.Results[0].URL, "music.apple.com") {
		t.Errorf("itunes: first URL = %q, want a music.apple.com link", res.Results[0].URL)
	}
	if res.Results[0].AudioSrc == "" {
		t.Error("itunes: first result lost its preview audio URL")
	}
}

// TestItunesSkipsUnusableEntries covers albums, artists and empty rows: only
// entries with a title and a link become results.
func TestItunesSkipsUnusableEntries(t *testing.T) {
	body := []byte(`{"resultCount":3,"results":[
		{"wrapperType":"collection","collectionName":"Discovery","artistName":"Daft Punk","collectionViewUrl":"https://music.apple.com/us/album/discovery/697194953","releaseDate":"2001-03-12T08:00:00Z"},
		{"wrapperType":"artist","artistName":"Daft Punk","artistViewUrl":"https://music.apple.com/us/artist/daft-punk/5468295"},
		{"wrapperType":"track","trackName":"","collectionName":"","artistName":"","trackViewUrl":""}
	]}`)

	res, err := testItunes().Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("itunes: Response: %v", err)
	}
	if len(res.Results) != 2 {
		t.Fatalf("itunes: kept %d results, want 2: %+v", len(res.Results), res.Results)
	}
	if res.Results[0].Title != "Discovery" || res.Results[0].URL != "https://music.apple.com/us/album/discovery/697194953" {
		t.Errorf("itunes: album fallback = %+v", res.Results[0])
	}
	if res.Results[1].Title != "Daft Punk" {
		t.Errorf("itunes: artist fallback title = %q", res.Results[1].Title)
	}
}
