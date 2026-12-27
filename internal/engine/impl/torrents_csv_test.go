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

// torrentsCSVFixture loads the saved API answer from testdata. The file is a
// real capture: GET https://torrents-csv.com/service/search?q=ubuntu&size=25
// taken 2026-12-27.
func torrentsCSVFixture(t *testing.T, name string) []byte {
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

// testTorrentsCSVEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func testTorrentsCSVEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "torrents_csv",
		Engine:     "torrents_csv",
		Shortcut:   "tcsv",
		Categories: []string{"files"},
	})
	if err != nil {
		t.Fatalf("engine.New(torrents_csv): %v", err)
	}
	return eng
}

func TestTorrentsCSVInfo(t *testing.T) {
	info := testTorrentsCSVEngine(t).Info()
	if info.Key != "torrents_csv" {
		t.Errorf("key = %q, want %q", info.Key, "torrents_csv")
	}
	if info.Shortcut != "tcsv" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "tcsv")
	}
	// The service ignores a page parameter, so paging is off.
	if info.Paging {
		t.Error("paging = true, want false: the service has no page parameter")
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryFiles {
		t.Errorf("categories = %v, want [files]", info.Categories)
	}
}

func TestTorrentsCSVRequest(t *testing.T) {
	eng := testTorrentsCSVEngine(t)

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
	if u.Scheme != "https" || u.Host != "torrents-csv.com" || u.Path != "/service/search" {
		t.Errorf("url = %q, want https://torrents-csv.com/service/search", req.URL)
	}
	if got := u.Query().Get("q"); got != "ubuntu" {
		t.Errorf("q = %q, want ubuntu", got)
	}
	if got := u.Query().Get("size"); got != "25" {
		t.Errorf("size = %q, want 25", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "ubuntu", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("Request page 2 = %q, want nil", req.URL)
	}
}

func TestTorrentsCSVResponse(t *testing.T) {
	eng := testTorrentsCSVEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        "https://torrents-csv.com/service/search?q=ubuntu&size=25",
		Body:       torrentsCSVFixture(t, "torrents_csv.json"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "ubuntu"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The capture is the real answer to q=ubuntu&size=25: 25 torrents.
	if len(out.Results) != 25 {
		t.Fatalf("results = %d, want the 25 torrents of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://torrents-csv.com/torrent/") {
			t.Errorf("result %d: url = %q, want the absolute torrent page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > torrentsCSVSnippetRunes {
			t.Errorf("result %d: content = %d runes, want <= %d", i, got, torrentsCSVSnippetRunes)
		}
		if res.Metadata["seeders"] == "" || res.Metadata["size"] == "" {
			t.Errorf("result %d (%s): swarm or size missing: %v", i, res.Title, res.Metadata)
		}
		if !strings.HasPrefix(res.Metadata["magnet"], "magnet:?xt=urn:btih:") {
			t.Errorf("result %d: magnet = %q", i, res.Metadata["magnet"])
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d (%s): no published date", i, res.Title)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	// The service sorts by seeders; the parser must not reshuffle that.
	for i := 1; i < len(out.Results); i++ {
		if piratebayCount(out.Results[i-1].Metadata["seeders"]) < piratebayCount(out.Results[i].Metadata["seeders"]) {
			t.Fatalf("answer order was lost at %d", i)
		}
	}

	first := out.Results[0]
	if first.Title != "Clinton D., Negus C. Ubuntu Linux Bible 11ed 2025" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://torrents-csv.com/torrent/120305" {
		t.Errorf("first url = %q", first.URL)
	}
	if first.Metadata["seeders"] != "23" || first.Metadata["leechers"] != "0" {
		t.Errorf("first swarm = %q/%q, want 23/0", first.Metadata["seeders"], first.Metadata["leechers"])
	}
	// 8554738 bytes is 8.2 MB in the 1024 steps the other engines print.
	if first.Metadata["size"] != "8.2 MB" {
		t.Errorf("first size = %q, want 8.2 MB", first.Metadata["size"])
	}
	if first.Metadata["completed"] != "100" {
		t.Errorf("first completed = %q, want 100", first.Metadata["completed"])
	}
	if first.Metadata["infohash"] != "232cd67eb3ffbd7c37bf9ec3ee887417e5ae1ee6" {
		t.Errorf("first infohash = %q", first.Metadata["infohash"])
	}
	if first.Content != "S 23 · L 0 · 8.2 MB · 100 completed" {
		t.Errorf("first content = %q", first.Content)
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-07-16" {
		t.Errorf("first date = %q, want 2026-07-16", got)
	}
}

// TestTorrentsCSVResponseSkipsRowsWithoutNameOrID pins the drop path: a row
// without a name or without an id cannot be linked to.
func TestTorrentsCSVResponseSkipsRowsWithoutNameOrID(t *testing.T) {
	body := `{"torrents":[
	  {"infohash":"aa","name":"","size_bytes":10,"seeders":1,"leechers":2,"id":5},
	  {"infohash":"bb","name":"No id","size_bytes":10,"seeders":1,"leechers":2,"id":0},
	  {"infohash":"cc","name":"Good","size_bytes":2097152,"seeders":3,"leechers":4,"completed":9,"id":42,"created_unix":1767225600}
	],"next":0}`
	eng := testTorrentsCSVEngine(t)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://torrents-csv.com/service/search?q=x",
		Body:       []byte(body),
	}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1 usable row", len(out.Results))
	}
	res := out.Results[0]
	if res.Title != "Good" || res.URL != "https://torrents-csv.com/torrent/42" {
		t.Errorf("result = %+v, want the Good row", res)
	}
	if res.Content != "S 3 · L 4 · 2.0 MB · 9 completed" {
		t.Errorf("content = %q", res.Content)
	}
}

// TestTorrentsCSVResponseRejectsBrokenJSON keeps an HTML block page from looking
// like an empty search.
func TestTorrentsCSVResponseRejectsBrokenJSON(t *testing.T) {
	eng := testTorrentsCSVEngine(t)
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://torrents-csv.com/service/search?q=x",
		Body:       []byte(`<html>maintenance</html>`),
	}, &models.SearchQuery{Query: "x"})
	if err == nil {
		t.Fatal("Response on a non-JSON body = nil error, want a parse error")
	}
}
