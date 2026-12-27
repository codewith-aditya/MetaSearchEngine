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

// btdiggFixture loads the saved search page from testdata. The file is a real
// capture: GET https://btdig.com/search?q=ubuntu&p=0&order=0 taken 2026-12-27.
func btdiggFixture(t *testing.T, name string) []byte {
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

// testBtdiggEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func testBtdiggEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "btdigg",
		Engine:     "btdigg",
		Shortcut:   "bt",
		Categories: []string{"files"},
	})
	if err != nil {
		t.Fatalf("engine.New(btdigg): %v", err)
	}
	return eng
}

func TestBtdiggInfo(t *testing.T) {
	info := testBtdiggEngine(t).Info()
	if info.Key != "btdigg" {
		t.Errorf("key = %q, want %q", info.Key, "btdigg")
	}
	if info.Shortcut != "bt" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "bt")
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != btdiggMaxPage {
		t.Errorf("MaxPage = %d, want %d", info.MaxPage, btdiggMaxPage)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryFiles {
		t.Errorf("categories = %v, want [files]", info.Categories)
	}
}

func TestBtdiggRequest(t *testing.T) {
	eng := testBtdiggEngine(t)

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
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if u.Scheme != "https" || u.Host != "btdig.com" || u.Path != "/search" {
		t.Errorf("url = %q, want https://btdig.com/search", req.URL)
	}
	if got := u.Query().Get("q"); got != "ubuntu" {
		t.Errorf("q = %q, want ubuntu", got)
	}
	// The site counts pages from zero: page 1 is p=0.
	if got := u.Query().Get("p"); got != "0" {
		t.Errorf("p = %q on page 1, want 0", got)
	}
	if got := u.Query().Get("order"); got != "0" {
		t.Errorf("order = %q, want 0", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "ubuntu", PageNo: 3})
	if err != nil {
		t.Fatalf("Request page 3: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("p"); got != "2" {
		t.Errorf("p = %q on page 3, want 2", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "ubuntu", PageNo: btdiggMaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestBtdiggResponse(t *testing.T) {
	eng := testBtdiggEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        "https://btdig.com/search?q=ubuntu&p=0&order=0",
		Body:       btdiggFixture(t, "btdigg.html"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "ubuntu"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The capture is the real answer to q=ubuntu: one page of 10 hits.
	if len(out.Results) != 10 {
		t.Fatalf("results = %d, want the 10 hits of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://btdig.com/") {
			t.Errorf("result %d: url = %q, want the absolute detail page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > btdiggSnippetRunes {
			t.Errorf("result %d: content = %d runes, want <= %d", i, got, btdiggSnippetRunes)
		}
		// A magnet link and a size are what the row is worth; both must survive.
		if !strings.HasPrefix(res.Metadata["magnet"], "magnet:?xt=urn:btih:") {
			t.Errorf("result %d: magnet = %q", i, res.Metadata["magnet"])
		}
		if res.Metadata["size"] == "" {
			t.Errorf("result %d (%s): empty size", i, res.Title)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	first := out.Results[0]
	if first.Title != "Ubuntu MATE ISO Archive (2025)" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://btdig.com/f4f4b2530901b9ec81ae9cbea124a21a82826bfa/ubuntu" {
		t.Errorf("first url = %q", first.URL)
	}
	if first.Metadata["files"] != "396" {
		t.Errorf("first files = %q, want 396", first.Metadata["files"])
	}
	if first.Metadata["size"] != "181.26 GB" {
		t.Errorf("first size = %q, want 181.26 GB", first.Metadata["size"])
	}
	if !strings.HasPrefix(first.Content, "396 files · 181.26 GB") {
		t.Errorf("first content = %q, want the file count and size first", first.Content)
	}
}

// TestBtdiggResponseSkipsRowsWithoutLink pins the drop path: a hit whose name
// cell holds no anchor cannot become a result, and one bad row must not cost
// the good rows around it.
func TestBtdiggResponseSkipsRowsWithoutLink(t *testing.T) {
	doc := `<html><body>
	  <div class="one_result"><div class="torrent_name">No link here</div>
	    <span class="torrent_size">1 GB</span></div>
	  <div class="one_result"><div class="torrent_name"><a href="">Empty href</a></div>
	    <span class="torrent_size">2 GB</span></div>
	  <div class="one_result"><div class="torrent_name"><a href="/aaa/ok">Okay</a></div>
	    <span class="torrent_files">1</span><span class="torrent_size">3 GB</span>
	    <div class="torrent_magnet"><a href="magnet:?xt=urn:btih:abc">magnet</a></div></div>
	</body></html>`
	eng := testBtdiggEngine(t)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://btdig.com/search?q=x",
		Body:       []byte(doc),
	}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1 usable row", len(out.Results))
	}
	res := out.Results[0]
	if res.Title != "Okay" || res.URL != "https://btdig.com/aaa/ok" {
		t.Errorf("result = %+v, want the Okay hit", res)
	}
	// "1 file" is singular, the rest of the line still carries the size.
	if res.Content != "1 file · 3 GB" {
		t.Errorf("content = %q, want %q", res.Content, "1 file · 3 GB")
	}
}
