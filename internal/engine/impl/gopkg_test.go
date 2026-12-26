package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
)

func TestGoPkgInfo(t *testing.T) {
	info := newRegistryEngine(t, "gopkg", "gopkg").Info()
	if info.Key != "gopkg" {
		t.Errorf("key = %q, want %q", info.Key, "gopkg")
	}
	if info.Shortcut != "gopkg" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "gopkg")
	}
	// The page has no page parameter: ?page=2 repeats page 1.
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

func TestGoPkgRequest(t *testing.T) {
	eng := newRegistryEngine(t, "gopkg", "gopkg")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, gopkgSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, gopkgSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q": "json",
		// m=package pins the Packages tab; the Symbols tab has other markup.
		"m":     "package",
		"limit": "25",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	// Single page: page 2 is never requested.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("Request page 2 = %q, want nil", req.URL)
	}
}

func TestGoPkgResponse(t *testing.T) {
	eng := newRegistryEngine(t, "gopkg", "gopkg")
	out := registryResults(t, eng, "gopkg.html", gopkgSearchURL+"?limit=25&m=package&q=json")

	if len(out.Results) != 25 {
		t.Errorf("results = %d, want the 25 snippets of the fixture", len(out.Results))
	}

	first := out.Results[0]
	// The visible name is "json" and the import path is "(encoding/json)": the
	// title keeps the name, the URL and metadata keep the path.
	if first.Title != "json" {
		t.Errorf("first title = %q, want json", first.Title)
	}
	if first.URL != "https://pkg.go.dev/encoding/json" {
		t.Errorf("first url = %q, want the package page", first.URL)
	}
	if first.Metadata["path"] != "encoding/json" {
		t.Errorf("first metadata path = %q, want encoding/json", first.Metadata["path"])
	}
	if !strings.Contains(first.Content, "Package json implements encoding and decoding of JSON as defined in RFC 7159.") {
		t.Errorf("first content = %q, want the synopsis", first.Content)
	}
	if !strings.Contains(first.Content, "imported by 1,523,261 packages") {
		t.Errorf("first content = %q, want the import count", first.Content)
	}
	// The standard library prints the version as "go1.27.5", third-party
	// modules as "v1.1.12": the label is kept verbatim.
	if !strings.Contains(first.Content, "1.27.5") {
		t.Errorf("first content = %q, want the version", first.Content)
	}
	if !strings.Contains(first.Content, "BSD-3-Clause") {
		t.Errorf("first content = %q, want the license", first.Content)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from snippet-published")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-12-08" {
		t.Errorf("first published date = %q, want 2026-12-08", got)
	}

	// A subpackage of a module keeps its own title and URL.
	second := out.Results[1]
	if second.Title != "jsoniter" {
		t.Errorf("second title = %q, want jsoniter", second.Title)
	}
	if second.URL != "https://pkg.go.dev/github.com/json-iterator/go" {
		t.Errorf("second url = %q", second.URL)
	}

	// Five rows in the fixture have no synopsis. They must still produce a
	// snippet instead of an empty one.
	var noSynopsis *models.Result
	for i := range out.Results {
		if out.Results[i].URL == "https://pkg.go.dev/github.com/goccy/go-json" {
			noSynopsis = &out.Results[i]
			break
		}
	}
	if noSynopsis == nil {
		t.Fatal("github.com/goccy/go-json missing from the results")
	}
	if !strings.Contains(noSynopsis.Content, "imported by 4,192 packages") {
		t.Errorf("synopsis-less content = %q, want the import count", noSynopsis.Content)
	}
	if !strings.Contains(noSynopsis.Content, "v0.12.0") {
		t.Errorf("synopsis-less content = %q, want the version", noSynopsis.Content)
	}

	// The last row carries id="more-results" as well as its class; a row whose
	// class is matched on word boundaries still parses.
	found := false
	for _, res := range out.Results {
		if res.URL == "https://pkg.go.dev/github.com/mailru/easyjson/jlexer" {
			found = true
			break
		}
	}
	if !found {
		t.Error("the id=\"more-results\" row did not parse")
	}
}
