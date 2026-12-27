// SPDX-License-Identifier: AGPL-3.0-or-later

package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// torznabFixtureEndpoint is the call the saved document documents:
//
//	GET http://localhost:9117/api/v2.0/indexers/all/results/torznab?t=search&q=golang&apikey=...
//
// The fixture is **synthetic**: it is written from the Torznab 1.3 / Newznab RSS
// shape (channel/item with title, guid, link, comments, pubDate, size,
// enclosure and torznab:attr name/value pairs) and from what SearXNG's
// searx/engines/torznab.py reads. A Torznab endpoint is by definition a
// self-hosted Prowlarr, Jackett or tracker API keyed to one indexer, so no
// public endpoint could be captured; nothing below pretends to be a live
// capture. The document keeps the four shapes that decide the parser's output:
// a full item with an enclosure and a magnet attribute, an item with
// leechers but no magnet, an item whose only address is a magnet guid, and an
// item that carries `comments` as its clickable page.
const torznabFixtureEndpoint = "http://localhost:9117/api/v2.0/indexers/all/results/torznab?t=search&q=golang"

func torznabTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:   "torznab",
		Engine: "torznab",
		Extra: map[string]any{
			"base_url":           "http://localhost:9117/api/v2.0/indexers/all/results/torznab",
			"api_key":            "test-torznab-key",
			"torznab_categories": []any{2000, 5000},
		},
	})
	if err != nil {
		t.Fatalf("engine.New(torznab): %v", err)
	}
	return eng
}

// TestTorznabMissingSettings proves both credentials are read from the settings
// entry and that each absence is a clear error.
func TestTorznabMissingSettings(t *testing.T) {
	cases := map[string]map[string]any{
		"no base_url": {"api_key": "k"},
		"no api_key":  {"base_url": "http://localhost:9117/api/v2.0/indexers/all/results/torznab"},
		"bad scheme":  {"base_url": "ftp://localhost/torznab", "api_key": "k"},
		"no host":     {"base_url": "http://", "api_key": "k"},
	}
	for name, extra := range cases {
		_, err := engine.New(config.EngineConfig{Name: "torznab", Engine: "torznab", Extra: extra})
		if err == nil {
			t.Errorf("%s: engine.New succeeded, want an error", name)
			continue
		}
		if !strings.Contains(err.Error(), "base_url") && !strings.Contains(err.Error(), "api_key") {
			t.Errorf("%s: error = %v, want it to name the missing option", name, err)
		}
	}
}

func TestTorznabRequest(t *testing.T) {
	eng := torznabTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "  golang   context ", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request URL %q: %v", req.URL, err)
	}
	if got, want := parsed.Path, "/api/v2.0/indexers/all/results/torznab"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	params := parsed.Query()
	for key, want := range map[string]string{
		"t":      "search",
		"q":      "golang context",
		"apikey": "test-torznab-key",
		"cat":    "2000,5000",
	} {
		if got := params.Get(key); got != want {
			t.Errorf("query param %s = %q, want %q", key, got, want)
		}
	}
}

// TestTorznabRequestKeepsEndpointQuery proves an endpoint that already carries
// a query string keeps it and gets the search parameters appended.
func TestTorznabRequestKeepsEndpointQuery(t *testing.T) {
	eng, err := engine.New(config.EngineConfig{
		Name:   "torznab",
		Engine: "torznab",
		Extra: map[string]any{
			"base_url": "http://localhost:9117/api?indexer=eztv",
			"api_key":  "k",
		},
	})
	if err != nil {
		t.Fatalf("engine.New(torznab): %v", err)
	}
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request URL %q: %v", req.URL, err)
	}
	params := parsed.Query()
	if got, want := params.Get("indexer"), "eztv"; got != want {
		t.Errorf("indexer = %q, want %q", got, want)
	}
	if got, want := params.Get("t"), "search"; got != want {
		t.Errorf("t = %q, want %q", got, want)
	}
}

// TestTorznabResponse parses the synthetic document: an http guid wins, a
// magnet guid becomes the URL, the size is humanized, seeders and leechers come
// from the attributes and the download link is exposed as metadata.
func TestTorznabResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/torznab.xml")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/torznab.xml is empty")
	}

	eng := torznabTestEngine(t)
	res, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body},
		&models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(res.Results))
	}
	httpResults := 0
	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("result %d has no title: %+v", i, r)
		}
		if strings.HasPrefix(r.URL, "http") {
			httpResults++
		} else if !strings.HasPrefix(r.URL, "magnet:") {
			t.Errorf("result %d URL = %q, want an http page or a magnet link", i, r.URL)
		}
		if got := len([]rune(r.Content)); got > torznabSnippet {
			t.Errorf("result %d content = %d runes, want at most %d", i, got, torznabSnippet)
		}
	}
	if httpResults < 3 {
		t.Errorf("%d results carry an http page, want at least 3", httpResults)
	}

	first := res.Results[0]
	if got, want := first.URL, "https://tracker.example/torrent/1234"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Metadata["seeders"], "41"; got != want {
		t.Errorf("first seeders = %q, want %q", got, want)
	}
	if got, want := first.Metadata["size_human"], "2.0 GiB"; got != want {
		t.Errorf("first size = %q, want %q", got, want)
	}
	if got, want := first.Metadata["download"], "https://tracker.example/download/1234.torrent"; got != want {
		t.Errorf("first download = %q, want %q", got, want)
	}
	if !strings.HasPrefix(first.Metadata["magnet"], "magnet:?xt=urn:btih:c12fe1") {
		t.Errorf("first magnet = %q, want the magneturl attribute", first.Metadata["magnet"])
	}
	if first.PublishedDate == nil {
		t.Error("first result has no published date")
	}
	if !strings.Contains(first.Content, "Size 2.0 GiB") || !strings.Contains(first.Content, "Seeders 41") {
		t.Errorf("first content = %q, want the fact line", first.Content)
	}

	// The second item has leechers of its own and no magnet attribute.
	second := res.Results[1]
	if got, want := second.Metadata["leechers"], "2"; got != want {
		t.Errorf("second leechers = %q, want %q", got, want)
	}
	if got := second.Metadata["magnet"]; got != "" {
		t.Errorf("second magnet = %q, want none", got)
	}
	if got, want := second.Metadata["files"], "3"; got != want {
		t.Errorf("second files = %q, want %q", got, want)
	}

	// The third item only carries a magnet guid: it stays a result, with the
	// magnet as its address.
	third := res.Results[2]
	if !strings.HasPrefix(third.URL, "magnet:?xt=urn:btih:9f8e7d6c") {
		t.Errorf("third URL = %q, want the magnet guid", third.URL)
	}

	// The fourth item has no http guid but a comments page.
	fourth := res.Results[3]
	if got, want := fourth.URL, "https://tracker.example/torrent/9999"; got != want {
		t.Errorf("fourth URL = %q, want the comments page %q", got, want)
	}
	if got, want := fourth.Metadata["size_human"], "1.0 KiB"; got != want {
		t.Errorf("fourth size = %q, want %q", got, want)
	}
}

// TestTorznabErrorDocument proves a rejected request is reported with the
// indexer's own code and description.
func TestTorznabErrorDocument(t *testing.T) {
	eng := torznabTestEngine(t)
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<?xml version="1.0" encoding="UTF-8"?><error code="100" description="Incorrect user credentials"/>`),
	}, &models.SearchQuery{Query: "golang"})
	if err == nil {
		t.Fatal("an <error> document was not reported as an error")
	}
	if !strings.Contains(err.Error(), "Incorrect user credentials") {
		t.Errorf("error = %v, want the indexer description", err)
	}
}

// TestTorznabRejectsHTML proves a Cloudflare or login page is an error, not an
// empty result set.
func TestTorznabRejectsHTML(t *testing.T) {
	eng := torznabTestEngine(t)
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<!doctype html><html><body>Sign in</body></html>`),
	}, &models.SearchQuery{Query: "golang"})
	if err == nil {
		t.Fatal("an HTML page was not reported as an error")
	}
}

// TestTorznabEmptyChannel proves an indexer with no hits is an empty result set.
func TestTorznabEmptyChannel(t *testing.T) {
	eng := torznabTestEngine(t)
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<rss version="2.0"><channel><title>Torznab</title></channel></rss>`),
	}, &models.SearchQuery{Query: "zzqqxx"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("got %d results, want none", len(res.Results))
	}
}

// TestTorznabSnippetCap proves the 300 rune budget, ellipsis included.
func TestTorznabSnippetCap(t *testing.T) {
	clipped := torznabClip(strings.Repeat("é", 400), torznabSnippet)
	if got := len([]rune(clipped)); got != torznabSnippet {
		t.Errorf("clipped content = %d runes, want %d", got, torznabSnippet)
	}
}

// TestTorznabLive queries a real indexer. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 and TORZNAB_BASE_URL plus TORZNAB_API_KEY are
// set. Any search term works: the assertion is that the parser yields three
// results, so pick one your indexer answers.
func TestTorznabLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1, TORZNAB_BASE_URL and TORZNAB_API_KEY to query a live indexer")
	}
	base := strings.TrimSpace(os.Getenv("TORZNAB_BASE_URL"))
	key := strings.TrimSpace(os.Getenv("TORZNAB_API_KEY"))
	if base == "" || key == "" {
		t.Skip("set TORZNAB_BASE_URL and TORZNAB_API_KEY to query a live indexer")
	}
	eng, err := engine.New(config.EngineConfig{
		Name:   "torznab",
		Engine: "torznab",
		Extra:  map[string]any{"base_url": base, "api_key": key},
	})
	if err != nil {
		t.Fatalf("engine.New(torznab): %v", err)
	}

	q := &models.SearchQuery{Query: "golang", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("torznab: Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("torznab: live request: %v", err)
	}
	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("torznab: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("torznab: live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("torznab: live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("torznab live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
