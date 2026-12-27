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

// x1337Fixture loads the saved result page from testdata. The file is a real
// capture: the Wayback Machine's 2024-12-24 snapshot of
// https://1337x.to/search/ubuntu/1/, with the /web/<timestamp>/ href prefix
// stripped so the links are the ones the site served.
func x1337Fixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	if len(body) == 0 {
		t.Fatalf("fixture %s is empty", name)
	}
	return body
}

// testX1337Engine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func testX1337Engine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "1337x",
		Engine:     "1337x",
		Shortcut:   "1337x",
		Categories: []string{"files"},
	})
	if err != nil {
		t.Fatalf("engine.New(1337x): %v", err)
	}
	return eng
}

func TestX1337Info(t *testing.T) {
	info := testX1337Engine(t).Info()
	if info.Key != "1337x" {
		t.Errorf("key = %q, want %q", info.Key, "1337x")
	}
	if info.Shortcut != "1337x" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "1337x")
	}
	// The search URL carries the page number as a path segment, so paging is real.
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != x1337MaxPage {
		t.Errorf("MaxPage = %d, want %d", info.MaxPage, x1337MaxPage)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryFiles {
		t.Errorf("categories = %v, want [files]", info.Categories)
	}
}

func TestX1337Request(t *testing.T) {
	eng := testX1337Engine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "ubuntu"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.URL != "https://1337x.to/search/ubuntu/1/" {
		t.Errorf("url = %q, want the page-1 search path", req.URL)
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "ubuntu", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req.URL != "https://1337x.to/search/ubuntu/2/" {
		t.Errorf("url = %q, want the page-2 search path", req.URL)
	}

	// A slash in the query must not turn into a second path segment.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "nc/ubuntu"})
	if err != nil {
		t.Fatalf("Request with slash: %v", err)
	}
	if req.URL != "https://1337x.to/search/nc%2Fubuntu/1/" {
		t.Errorf("url = %q, want the slash escaped", req.URL)
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "ubuntu", PageNo: x1337MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	// An empty query never leaves the process.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "   "})
	if err != nil || req != nil {
		t.Errorf("Request(blank) = (%v, %v), want (nil, nil)", req, err)
	}
}

func TestX1337Response(t *testing.T) {
	eng := testX1337Engine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        "https://1337x.to/search/ubuntu/1/",
		Body:       x1337Fixture(t, "1337x.html"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "ubuntu"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The capture is the real answer to q=ubuntu: 20 rows of the result table.
	if len(out.Results) != 20 {
		t.Fatalf("results = %d, want the 20 rows of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://1337x.to/torrent/") {
			t.Errorf("result %d: url = %q, want the absolute torrent page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > x1337SnippetRunes {
			t.Errorf("result %d: content = %d runes, want <= %d", i, got, x1337SnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	first := out.Results[0]
	if first.Title != "Ubuntu MATE 16.04.2 [MATE][armhf][img.xz][Uzerus]" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://1337x.to/torrent/2099267/Ubuntu-MATE-16-04-2-MATE-armhf-img-xz-Uzerus/" {
		t.Errorf("first url = %q", first.URL)
	}
	if first.Metadata["seeders"] != "260" {
		t.Errorf("first seeders = %q, want 260", first.Metadata["seeders"])
	}
	if first.Metadata["leechers"] != "2" {
		t.Errorf("first leechers = %q, want 2", first.Metadata["leechers"])
	}
	// The size cell repeats the seeder count in a child span; it must not leak in.
	if first.Metadata["size"] != "1.1 GB" {
		t.Errorf("first size = %q, want 1.1 GB", first.Metadata["size"])
	}
	if first.Content != "S 260 · L 2 · 1.1 GB · Mar. 7th '17" {
		t.Errorf("first content = %q", first.Content)
	}
}

// TestX1337ResponseSkipsUnusableRows pins the two ways a row is dropped: no
// title anchor, and a title anchor whose href is not an absolute page.
func TestX1337ResponseSkipsUnusableRows(t *testing.T) {
	doc := `<html><body><table class="table-list"><tbody>
	  <tr><td class="coll-1 name"><a class="icon" href="/sub/20/0/"></a></td>
	      <td class="coll-2 seeds">1</td><td class="coll-3 leeches">0</td>
	      <td class="coll-date">x</td><td class="coll-4 size">1 GB</td></tr>
	  <tr><td class="coll-1 name"><a class="icon" href="/sub/20/0/"></a><a href="">Empty</a></td>
	      <td class="coll-2 seeds">1</td><td class="coll-3 leeches">0</td>
	      <td class="coll-date">x</td><td class="coll-4 size">1 GB</td></tr>
	  <tr><td class="coll-1 name"><a href="/torrent/1/Good/">Good</a></td>
	      <td class="coll-2 seeds">7</td><td class="coll-3 leeches">3</td>
	      <td class="coll-date">Jan. 1st '26</td><td class="coll-4 size">2 MB<span class="seeds">7</span></td></tr>
	</tbody></table></body></html>`
	eng := testX1337Engine(t)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://1337x.to/search/x/1/",
		Body:       []byte(doc),
	}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1 usable row", len(out.Results))
	}
	if out.Results[0].Title != "Good" || out.Results[0].URL != "https://1337x.to/torrent/1/Good/" {
		t.Errorf("result = %+v, want the Good row", out.Results[0])
	}
	if out.Results[0].Metadata["size"] != "2 MB" {
		t.Errorf("size = %q, want 2 MB", out.Results[0].Metadata["size"])
	}
}

// TestX1337ResponseWithoutTableIsEmpty keeps an unrelated page (a block page, an
// error) from turning into a parse error: it simply has no results.
func TestX1337ResponseWithoutTableIsEmpty(t *testing.T) {
	eng := testX1337Engine(t)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://1337x.to/search/x/1/",
		Body:       []byte(`<html><body><h1>Nothing here</h1></body></html>`),
	}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("results = %d, want 0", len(out.Results))
	}
}
