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

// piratebayFixture loads the saved API answer from testdata. The file is a real
// capture: GET https://apibay.org/q.php?q=ubuntu&cat=0 taken 2026-12-27.
func piratebayFixture(t *testing.T, name string) []byte {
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

// testPiratebayEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func testPiratebayEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "piratebay",
		Engine:     "piratebay",
		Shortcut:   "tpb",
		Categories: []string{"files"},
	})
	if err != nil {
		t.Fatalf("engine.New(piratebay): %v", err)
	}
	return eng
}

func TestPiratebayInfo(t *testing.T) {
	info := testPiratebayEngine(t).Info()
	if info.Key != "piratebay" {
		t.Errorf("key = %q, want %q", info.Key, "piratebay")
	}
	if info.Shortcut != "tpb" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "tpb")
	}
	// The API has no page parameter, so claiming paging would repeat page 1.
	if info.Paging {
		t.Error("paging = true, want false: apibay has no page parameter")
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryFiles {
		t.Errorf("categories = %v, want [files]", info.Categories)
	}
}

func TestPiratebayRequest(t *testing.T) {
	eng := testPiratebayEngine(t)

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
	if u.Scheme != "https" || u.Host != "apibay.org" || u.Path != "/q.php" {
		t.Errorf("url = %q, want https://apibay.org/q.php", req.URL)
	}
	if got := u.Query().Get("q"); got != "ubuntu" {
		t.Errorf("q = %q, want ubuntu", got)
	}
	if got := u.Query().Get("cat"); got != "0" {
		t.Errorf("cat = %q, want 0 (the whole tree)", got)
	}
	if got := req.Header.Get("Accept"); !strings.Contains(got, "json") {
		t.Errorf("accept = %q, want a JSON type", got)
	}

	// Page 2 is not a thing here: the engine opts out instead of repeating page 1.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "ubuntu", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("Request page 2 = %q, want nil", req.URL)
	}
}

func TestPiratebayResponse(t *testing.T) {
	eng := testPiratebayEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        "https://apibay.org/q.php?q=ubuntu&cat=0",
		Body:       piratebayFixture(t, "piratebay.json"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "ubuntu"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The capture is the real answer to q=ubuntu: a full page of 100 torrents.
	if len(out.Results) != 100 {
		t.Fatalf("results = %d, want the 100 torrents of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://thepiratebay.org/description.php?id=") {
			t.Errorf("result %d: url = %q, want the absolute detail page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > piratebaySnippetRunes {
			t.Errorf("result %d: content = %d runes, want <= %d", i, got, piratebaySnippetRunes)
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

	// The rows are sorted by seeders, like the upstream engine sorts them.
	for i := 1; i < len(out.Results); i++ {
		prev := piratebayCount(out.Results[i-1].Metadata["seeders"])
		next := piratebayCount(out.Results[i].Metadata["seeders"])
		if prev < next {
			t.Fatalf("results are not sorted by seeders at %d: %d before %d", i, prev, next)
		}
	}

	first := out.Results[0]
	if first.Title != "ubuntu-24.04.1-desktop-amd64.iso" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://thepiratebay.org/description.php?id=76519964" {
		t.Errorf("first url = %q", first.URL)
	}
	if first.Metadata["seeders"] != "61" || first.Metadata["leechers"] != "2" {
		t.Errorf("first swarm = %q/%q, want 61/2", first.Metadata["seeders"], first.Metadata["leechers"])
	}
	// 6203355136 bytes is 5.8 GB in the 1024 steps the site prints.
	if first.Metadata["size"] != "5.8 GB" {
		t.Errorf("first size = %q, want 5.8 GB", first.Metadata["size"])
	}
	if first.Content != "S 61 · L 2 · 5.8 GB · 1 file" {
		t.Errorf("first content = %q", first.Content)
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2024-09-08" {
		t.Errorf("first date = %q, want 2024-09-08", got)
	}
}

// TestPiratebayResponseNoResults pins the API's sentinel: one row named "No
// results returned" is an empty answer, not a torrent called that.
func TestPiratebayResponseNoResults(t *testing.T) {
	body := `[{"id":"0","name":"No results returned","info_hash":"0000000000000000000000000000000000000000",` +
		`"leechers":"0","seeders":"0","num_files":"0","size":"0","username":"","added":"0",` +
		`"status":"member","category":"0","imdb":""}]`
	eng := testPiratebayEngine(t)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://apibay.org/q.php?q=zzz&cat=0",
		Body:       []byte(body),
	}, &models.SearchQuery{Query: "zzz"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 0 {
		t.Fatalf("results = %d, want 0", len(out.Results))
	}
}

// TestPiratebayResponseRejectsBrokenJSON keeps a truncated or non-JSON body from
// looking like "no matches": the label in /stats/errors is the only signal.
func TestPiratebayResponseRejectsBrokenJSON(t *testing.T) {
	eng := testPiratebayEngine(t)
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://apibay.org/q.php?q=x&cat=0",
		Body:       []byte(`<html>blocked</html>`),
	}, &models.SearchQuery{Query: "x"})
	if err == nil {
		t.Fatal("Response on a non-JSON body = nil error, want a parse error")
	}
	if !strings.Contains(err.Error(), "piratebay") {
		t.Errorf("error = %q, want the engine label", err)
	}
}
