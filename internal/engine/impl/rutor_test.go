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

// rutorFixture loads the saved search page from testdata. The file is a real
// capture: GET https://rutor.info/search/0/0/000/0/ubuntu taken 2026-12-27.
func rutorFixture(t *testing.T, name string) []byte {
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

// testRutorEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func testRutorEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "rutor",
		Engine:     "rutor",
		Shortcut:   "rut",
		Categories: []string{"files"},
	})
	if err != nil {
		t.Fatalf("engine.New(rutor): %v", err)
	}
	return eng
}

func TestRutorInfo(t *testing.T) {
	info := testRutorEngine(t).Info()
	if info.Key != "rutor" {
		t.Errorf("key = %q, want %q", info.Key, "rutor")
	}
	if info.Shortcut != "rut" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "rut")
	}
	if !info.Paging {
		t.Error("paging = false, want true: the search path carries the page number")
	}
	if info.MaxPage != rutorMaxPage {
		t.Errorf("MaxPage = %d, want %d", info.MaxPage, rutorMaxPage)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryFiles {
		t.Errorf("categories = %v, want [files]", info.Categories)
	}
}

func TestRutorRequest(t *testing.T) {
	eng := testRutorEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "ubuntu"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	// The first path segment is zero based: page 1 is segment 0.
	if req.URL != "https://rutor.info/search/0/0/000/0/ubuntu" {
		t.Errorf("url = %q, want the page-1 search path", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "ubuntu", PageNo: 3})
	if err != nil {
		t.Fatalf("Request page 3: %v", err)
	}
	if req.URL != "https://rutor.info/search/2/0/000/0/ubuntu" {
		t.Errorf("url = %q, want segment 2 for page 3", req.URL)
	}

	// A slash in the query must stay inside the last segment.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "nc/ubuntu"})
	if err != nil {
		t.Fatalf("Request with slash: %v", err)
	}
	if req.URL != "https://rutor.info/search/0/0/000/0/nc%2Fubuntu" {
		t.Errorf("url = %q, want the slash escaped", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "ubuntu", PageNo: rutorMaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestRutorResponse(t *testing.T) {
	eng := testRutorEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        "https://rutor.info/search/0/0/000/0/ubuntu",
		Body:       rutorFixture(t, "rutor.html"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "ubuntu"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The capture is the real answer to q=ubuntu: 100 rows of the result table.
	if len(out.Results) != 100 {
		t.Fatalf("results = %d, want the 100 rows of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://rutor.info/torrent/") {
			t.Errorf("result %d: url = %q, want the absolute torrent page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > rutorSnippetRunes {
			t.Errorf("result %d: content = %d runes, want <= %d", i, got, rutorSnippetRunes)
		}
		if res.Metadata["seeders"] == "" || res.Metadata["size"] == "" {
			t.Errorf("result %d (%s): swarm or size missing: %v", i, res.Title, res.Metadata)
		}
		if !strings.HasPrefix(res.Metadata["magnet"], "magnet:?xt=urn:btih:") {
			t.Errorf("result %d: magnet = %q", i, res.Metadata["magnet"])
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	first := out.Results[0]
	if first.Title != "Ubuntu*Pack 24.04.1 [amd64] [июль] (2026) PC" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://rutor.info/torrent/1099896/ubuntu*pack-24.04.1-amd64-ijul-2026-pc" {
		t.Errorf("first url = %q", first.URL)
	}
	if first.Metadata["seeders"] != "1" || first.Metadata["leechers"] != "0" {
		t.Errorf("first swarm = %q/%q, want 1/0", first.Metadata["seeders"], first.Metadata["leechers"])
	}
	// The size cell hides its space in &nbsp;, which must read as a plain space.
	if first.Metadata["size"] != "4.39 GB" {
		t.Errorf("first size = %q, want 4.39 GB", first.Metadata["size"])
	}
	if first.Content != "S 1 · L 0 · 4.39 GB · 23 Июл 26" {
		t.Errorf("first content = %q", first.Content)
	}
}

// TestRutorResponseSkipsRowsWithoutTorrentLink pins the drop path: a row whose
// title anchor is missing, or whose link is not the site's torrent path, cannot
// become a result.
func TestRutorResponseSkipsRowsWithoutTorrentLink(t *testing.T) {
	doc := `<html><body><table width="100%">
	  <tr class="backgr"><td>Добавлен</td><td colspan="2">Название</td><td>Размер</td><td>Пиры</td></tr>
	  <tr class="tum"><td>1 Янв 26</td><td colspan="2"><a href="/browse/1">No torrent link</a></td>
	    <td align="right">1 GB</td><td><span class="green">1</span><span class="red">0</span></td></tr>
	  <tr class="gai"><td>2 Янв 26</td><td colspan="2">
	    <a href="magnet:?xt=urn:btih:abc">m</a><a href="/torrent/7/good">Good</a></td>
	    <td align="right">2.5&nbsp;GB</td>
	    <td><span class="green"><img src="up.gif"/> 3</span><span class="red"> 4</span></td></tr>
	</table></body></html>`
	eng := testRutorEngine(t)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://rutor.info/search/0/0/000/0/x",
		Body:       []byte(doc),
	}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1 usable row", len(out.Results))
	}
	res := out.Results[0]
	if res.Title != "Good" || res.URL != "https://rutor.info/torrent/7/good" {
		t.Errorf("result = %+v, want the Good row", res)
	}
	// The seeder span wraps an <img>; only its text is the number.
	if res.Metadata["seeders"] != "3" || res.Metadata["leechers"] != "4" {
		t.Errorf("swarm = %v, want 3/4", res.Metadata)
	}
	if res.Metadata["size"] != "2.5 GB" {
		t.Errorf("size = %q, want 2.5 GB", res.Metadata["size"])
	}
}
