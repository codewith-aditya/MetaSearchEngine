package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

func TestPypiInfo(t *testing.T) {
	info := newRegistryEngine(t, "pypi", "pypi").Info()
	if info.Key != "pypi" {
		t.Errorf("key = %q, want %q", info.Key, "pypi")
	}
	if info.Shortcut != "pypi" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "pypi")
	}
	// PyPI's search page ranks page 1 well and later pages not at all, so the
	// engine serves a single page.
	if info.Paging {
		t.Error("paging = true, want false")
	}
	want := map[string]bool{"it": true, "repos": true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestPypiRequest(t *testing.T) {
	eng := newRegistryEngine(t, "pypi", "pypi")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "matrix-synapse"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, pypiSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, pypiSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("q"); got != "matrix-synapse" {
		t.Errorf("q = %q, want matrix-synapse", got)
	}

	// Paging is off, so a page number must not leak into the request.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "matrix-synapse", PageNo: 3})
	if err != nil {
		t.Fatalf("Request page 3: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if page := u.Query().Get("page"); page != "" {
		t.Errorf("page = %q, want no page parameter on a non-paging engine", page)
	}
}

// TestPypiResponse parses testdata/pypi.html, the archived result page of
// https://pypi.org/search/ (web.archive.org snapshot, 25 Sep 2026). It is an
// archive because a live request from a plain client is answered with the
// Fastly interstitial covered by TestPypiResponseChallenge.
func TestPypiResponse(t *testing.T) {
	eng := newRegistryEngine(t, "pypi", "pypi")
	out := registryResults(t, eng, "pypi.html", pypiSearchURL+"?q=matrix-synapse")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 snippets of the fixture", len(out.Results))
	}

	// Pinned to the first a.package-snippet of the saved page: a renamed class
	// (package-snippet__name, __description, __created) breaks this.
	first := out.Results[0]
	if first.Title != "sahil-music-tui" {
		t.Errorf("first title = %q, want sahil-music-tui", first.Title)
	}
	if first.URL != "https://pypi.org/project/sahil-music-tui/" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "Terminal music player") {
		t.Errorf("first content = %q, want the summary", first.Content)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from time[@datetime]")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-06-16" {
		t.Errorf("first published date = %q, want 2026-06-16", got)
	}
}

// TestPypiResponseChallenge covers the Fastly interstitial PyPI answers with
// HTTP 200 when it does not trust the client. Without this the engine would
// report "no results" for every query instead of failing visibly.
func TestPypiResponseChallenge(t *testing.T) {
	eng := newRegistryEngine(t, "pypi", "pypi")
	body := []byte(`<!DOCTYPE html><html lang="en"><head><title>Client Challenge</title></head>` +
		`<body><p>A required part of this site couldn’t load.</p></body></html>`)

	_, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: pypiSearchURL + "?q=requests", Body: body}, &models.SearchQuery{Query: "requests"})
	if err == nil {
		t.Fatal("Response accepted the client-challenge page, want an error")
	}
	if !strings.Contains(err.Error(), "challenge") {
		t.Errorf("error = %v, want a client-challenge message", err)
	}
}
