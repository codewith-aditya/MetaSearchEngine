package impl

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// batchBFixture loads a saved live response from testdata/. The five batch B
// engines (itchio, podcasts, mediaccc, huggingface, internet_archive) share the
// helper; it lives next to the first of them.
func batchBFixture(t *testing.T, name string) []byte {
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

// batchBEngine builds an engine through the registry, so the tests also cover
// registration and the settings mapping.
func batchBEngine(t *testing.T, key string) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: key, Engine: key})
	if err != nil {
		t.Fatalf("engine.New(%s): %v", key, err)
	}
	return eng
}

// batchBResults runs a fixture through Response and asserts the invariants
// every engine owes the orchestrator.
func batchBResults(t *testing.T, eng engine.Engine, fixture, endpoint, query string) *engine.Results {
	t.Helper()
	resp := &netx.Response{
		StatusCode: 200,
		URL:        endpoint,
		Body:       batchBFixture(t, fixture),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: query, PageNo: 1})
	if err != nil {
		t.Fatalf("%s Response: %v", eng.Info().Key, err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("%s results = %d, want >= 3", eng.Info().Key, len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("%s result %d: empty title", eng.Info().Key, i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("%s result %d: url %q does not start with http", eng.Info().Key, i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("%s result %d (%s): empty snippet", eng.Info().Key, i, res.URL)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("%s result %d: engine = %q, want %q", eng.Info().Key, i, res.Engine, eng.Info().Name)
		}
	}
	return out
}

func TestItchioInfo(t *testing.T) {
	info := batchBEngine(t, "itchio").Info()
	if info.Key != "itchio" || info.Shortcut != "itch" {
		t.Fatalf("key/shortcut = %q/%q, want itchio/itch", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryGeneral {
		t.Fatalf("categories = %v, want [general]", info.Categories)
	}
	// itch.io search is a single page, so paging must stay off.
	if info.Paging || info.MaxPage != 1 {
		t.Fatalf("paging/max_page = %v/%d, want false/1", info.Paging, info.MaxPage)
	}
	if info.Timeout != itchioTimeout {
		t.Errorf("timeout = %v, want %v", info.Timeout, itchioTimeout)
	}
}

func TestItchioRequest(t *testing.T) {
	eng := batchBEngine(t, "itchio")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, itchioSearchURL+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, itchioSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("q"); got != "json parser" {
		t.Errorf("q = %q, want %q", got, "json parser")
	}
	// The page parameter is deliberately absent: itch.io ignores it.
	if _, ok := u.Query()["page"]; ok {
		t.Errorf("url %q carries a page parameter, want none", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("Request page 2 = %q, want nil (single page engine)", req.URL)
	}
}

// TestItchioResponse parses testdata/itchio.html, a live capture of
// https://itch.io/search?q=json taken on 2026-12-26 (HTTP 200, 120282 bytes,
// 54 result cards).
func TestItchioResponse(t *testing.T) {
	eng := batchBEngine(t, "itchio")
	out := batchBResults(t, eng, "itchio.html", itchioSearchURL+"?q=json", "json")

	if len(out.Results) != 54 {
		t.Errorf("results = %d, want the 54 cards of the capture", len(out.Results))
	}

	// Pinned to the capture's first card: catches a renamed class or a moved
	// attribute.
	first := out.Results[0]
	if first.Title != "JSONBabel" {
		t.Errorf("first title = %q, want JSONBabel", first.Title)
	}
	if first.URL != "https://comigo.itch.io/jsonbabel" {
		t.Errorf("first url = %q, want https://comigo.itch.io/jsonbabel", first.URL)
	}
	if !strings.Contains(first.Content, "An online tool for editing JSON-based translation files") {
		t.Errorf("first content = %q, want the description", first.Content)
	}
	if !strings.Contains(first.Content, "by Cosmo Myzrail Gorynych") {
		t.Errorf("first content = %q, want the author", first.Content)
	}
	if !strings.Contains(first.Content, "Run in browser") {
		t.Errorf("first content = %q, want the platform flag", first.Content)
	}
	if got := first.Metadata["rating"]; got != "4.14" {
		t.Errorf("first rating = %q, want 4.14", got)
	}
	if got := first.Metadata["author"]; got != "Cosmo Myzrail Gorynych" {
		t.Errorf("first author = %q", got)
	}
	if got := first.Metadata["platforms"]; got != "Run in browser" {
		t.Errorf("first platforms = %q, want Run in browser", got)
	}

	// A card without a description still gets a snippet: author and price.
	var bare *models.Result
	for i := range out.Results {
		if out.Results[i].Title == "Jsonovel" {
			bare = &out.Results[i]
			break
		}
	}
	if bare == nil {
		t.Fatal("card Jsonovel missing from the results")
	}
	if bare.Content != "by sakuraro · $29.99" {
		t.Errorf("bare card content = %q, want %q", bare.Content, "by sakuraro · $29.99")
	}
	if got := bare.Metadata["price"]; got != "$29.99" {
		t.Errorf("bare card price = %q, want $29.99", got)
	}

	// Every card links to its own page: the grid repeats the title anchor for
	// the thumbnail, which must not turn into a duplicate result.
	seen := make(map[string]bool, len(out.Results))
	for _, res := range out.Results {
		if seen[res.URL] {
			t.Errorf("duplicate result %q", res.URL)
		}
		seen[res.URL] = true
	}
}

// TestItchioResponseChallenge covers the bot wall itch.io (or its CDN) can put
// in front of a client: it arrives as a page, so the parser has to name it.
func TestItchioResponseChallenge(t *testing.T) {
	eng := batchBEngine(t, "itchio")
	body := []byte(`<!DOCTYPE html><html><head><title>Just a moment...</title></head></html>`)

	_, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: itchioSearchURL, Body: body}, &models.SearchQuery{Query: "json"})
	if err == nil {
		t.Fatal("Response accepted a challenge page, want an error")
	}
	if !strings.Contains(err.Error(), "Cloudflare") {
		t.Errorf("error = %v, want it to name the challenge", err)
	}
}

// TestItchioRating pins the tooltip parsing, including the shapes the capture
// does not contain.
func TestItchioRating(t *testing.T) {
	cases := map[string]string{
		"4.14 average rating from 7 total ratings": "4.14",
		"5.00 average rating from 3 total ratings": "5.00",
		"":                         "",
		"Rated 4.1 out of 5 stars": "",
	}
	for tooltip, want := range cases {
		if got := itchioRating(tooltip); got != want {
			t.Errorf("itchioRating(%q) = %q, want %q", tooltip, got, want)
		}
	}
	if got := itchioTimeout; got != 8*time.Second {
		t.Errorf("itchioTimeout = %v, want 8s", got)
	}
}
