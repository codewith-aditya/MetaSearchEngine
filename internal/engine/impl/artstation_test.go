package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// artstationFixtureEndpoint is the URL the saved fixture was fetched from.
const artstationFixtureEndpoint = "https://www.artstation.com/api/v2/search/projects.json?query=castle&page=1&per_page=30"

func newArtstationTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "artstation",
		Engine:     "artstation",
		Shortcut:   "as",
		Categories: []string{"images"},
	})
	if err != nil {
		t.Fatalf("engine.New(artstation): %v", err)
	}
	return eng
}

func TestArtstationInfo(t *testing.T) {
	info := newArtstationTestEngine(t).Info()
	if info.Key != "artstation" || info.Shortcut != "as" {
		t.Errorf("info = %q/%q, want artstation/as", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryImages {
		t.Errorf("categories = %v, want [images]", info.Categories)
	}
	if !info.Paging || info.MaxPage != artstationMaxPage {
		t.Errorf("paging/maxpage = %v/%d, want true/%d", info.Paging, info.MaxPage, artstationMaxPage)
	}
}

func TestArtstationRequest(t *testing.T) {
	eng := newArtstationTestEngine(t)
	ctx := context.Background()

	cases := []struct {
		name      string
		query     models.SearchQuery
		wantPage  string
		wantQuery string
		skip      bool
	}{
		{name: "page 1", query: models.SearchQuery{Query: "castle", PageNo: 1}, wantPage: "1", wantQuery: "castle"},
		{name: "page 2", query: models.SearchQuery{Query: "castle", PageNo: 2}, wantPage: "2", wantQuery: "castle"},
		{name: "space in query", query: models.SearchQuery{Query: "dark souls", PageNo: 1}, wantPage: "1", wantQuery: "dark souls"},
		{name: "beyond max page", query: models.SearchQuery{Query: "castle", PageNo: 9}, skip: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := eng.Request(ctx, &tc.query)
			if err != nil {
				t.Fatalf("Request: %v", err)
			}
			if tc.skip {
				if req != nil {
					t.Fatalf("Request = %v, want nil beyond MaxPage", req.URL)
				}
				return
			}
			if req == nil {
				t.Fatal("Request = nil")
			}
			if !strings.HasPrefix(req.URL, "https://www.artstation.com/api/v2/search/projects.json?") {
				t.Errorf("url = %q, want the artstation search endpoint", req.URL)
			}
			u, err := url.Parse(req.URL)
			if err != nil {
				t.Fatalf("url.Parse(%q): %v", req.URL, err)
			}
			if got := u.Query().Get("page"); got != tc.wantPage {
				t.Errorf("page = %q, want %q", got, tc.wantPage)
			}
			if got := u.Query().Get("query"); got != tc.wantQuery {
				t.Errorf("query = %q, want %q", got, tc.wantQuery)
			}
			// per_page is mandatory; the endpoint answers 400 without it.
			if got := u.Query().Get("per_page"); got != "30" {
				t.Errorf("per_page = %q, want %q", got, "30")
			}
		})
	}
}

func TestArtstationResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/artstation.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := newArtstationTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: body, URL: artstationFixtureEndpoint}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "castle"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	// The fixture holds 30 projects; a parser that only reads the first one
	// would still pass the assertions above.
	if len(out.Results) < 25 {
		t.Errorf("results = %d, want the whole page (>= 25)", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("results[%d] (%s): empty title", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "https://www.artstation.com/artwork/") {
			t.Errorf("results[%d] URL = %q, want the artwork page", i, res.URL)
		}
		if !strings.HasPrefix(res.ImgSrc, "http") {
			t.Errorf("results[%d] ImgSrc = %q, want an absolute image URL", i, res.ImgSrc)
		}
		if !strings.HasPrefix(res.ThumbnailSrc, "http") {
			t.Errorf("results[%d] ThumbnailSrc = %q, want an absolute thumbnail URL", i, res.ThumbnailSrc)
		}
		if res.Content == "" {
			t.Errorf("results[%d] (%s): empty content", i, res.URL)
		}
		if res.Engine != "artstation" {
			t.Errorf("results[%d] Engine = %q, want %q", i, res.Engine, "artstation")
		}
		if got := res.Metadata["kind"]; got == "" {
			t.Errorf("results[%d] metadata = %v, want a media kind", i, res.Metadata)
		}
	}

	first := out.Results[0]
	if !strings.HasPrefix(first.Content, "by ") {
		t.Errorf("content = %q, want the artist credit", first.Content)
	}
	if !strings.Contains(first.Content, "·") {
		t.Errorf("content = %q, want the media kind after the credit", first.Content)
	}

	// The cap is a hard budget: the ellipsis is part of the 300 runes.
	clipped := artstationClip(strings.Repeat("é", 400), artstationSnippetRunes)
	if got := len([]rune(clipped)); got != artstationSnippetRunes {
		t.Errorf("clipped content = %d runes, want %d", got, artstationSnippetRunes)
	}
}

// TestArtstationSkipsAdult proves the adult flag is honoured: the search index
// is mixed and the images category is served to every client.
func TestArtstationSkipsAdult(t *testing.T) {
	const payload = `{"total_count":3,"data":[` +
		`{"id":1,"hash_id":"a1","url":"https://www.artstation.com/artwork/a1","title":"Castle study",` +
		`"smaller_square_cover_url":"https://cdna.artstation.com/a1.jpg","is_adult_content":false,` +
		`"icons":{"image":true},"user":{"username":"ana","full_name":"Ana Lopez"}},` +
		`{"id":2,"hash_id":"a2","url":"https://www.artstation.com/artwork/a2","title":"Not safe",` +
		`"smaller_square_cover_url":"https://cdna.artstation.com/a2.jpg","is_adult_content":true,` +
		`"icons":{"image":true},"user":{"username":"bo","full_name":"Bo"}},` +
		`{"id":3,"hash_id":"a3","url":"https://www.artstation.com/artwork/a3","title":"","smaller_square_cover_url":"https://cdna.artstation.com/a3.jpg",` +
		`"icons":{"model3d":true},"user":{"username":"cy","full_name":""}}` +
		`]}`

	eng := newArtstationTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: []byte(payload)}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "castle"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("results = %d, want 2 (the adult record is dropped)", len(out.Results))
	}
	if got := out.Results[0].Content; got != "by Ana Lopez · illustration" {
		t.Errorf("content = %q, want the credit and kind", got)
	}
	// An empty title falls back to "<author> · <kind>" rather than a blank card.
	if got := out.Results[1].Title; got != "cy · 3D model" {
		t.Errorf("title = %q, want the author fallback", got)
	}
}
