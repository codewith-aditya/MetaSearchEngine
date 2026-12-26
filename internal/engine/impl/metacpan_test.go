package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
)

func TestMetaCPANInfo(t *testing.T) {
	info := newRegistryEngine(t, "metacpan", "cpan").Info()
	if info.Key != "metacpan" {
		t.Errorf("key = %q, want %q", info.Key, "metacpan")
	}
	if info.Shortcut != "cpan" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "cpan")
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	want := map[string]bool{"it": true, "repos": true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestMetaCPANRequest(t *testing.T) {
	eng := newRegistryEngine(t, "metacpan", "cpan")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: 3})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 3")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, metacpanSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, metacpanSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":    "json",
		"size": "20",
		// Elasticsearch pages with a hit offset: page 3 starts at hit 40.
		"from": "40",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	// Page 1 has no offset.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json"})
	if err != nil {
		t.Fatalf("Request page 1: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("from"); got != "0" {
		t.Errorf("from = %q on page 1, want 0", got)
	}

	// Past the last page the engine opts out.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestMetaCPANResponse(t *testing.T) {
	eng := newRegistryEngine(t, "metacpan", "cpan")
	out := registryResults(t, eng, "metacpan.json", metacpanSearchURL+"?from=0&q=json&size=20")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 hits of the fixture", len(out.Results))
	}

	first := out.Results[0]
	// A release document is one distribution at one version, so the title keeps
	// the version: twenty "JSON" releases would otherwise look identical.
	if first.Title != "JSON-0.98" {
		t.Errorf("first title = %q, want JSON-0.98", first.Title)
	}
	if first.URL != "https://metacpan.org/release/JSON-0.98" {
		t.Errorf("first url = %q, want the release page", first.URL)
	}
	if !strings.Contains(first.Content, "(halfway) server implementation of JSON-RPC protocol") {
		t.Errorf("first content = %q, want the abstract", first.Content)
	}
	if !strings.Contains(first.Content, "by MAKAMAKA") {
		t.Errorf("first content = %q, want the author", first.Content)
	}
	// CPAN reports "unknown" as the license of this release; that is not a
	// snippet worth printing.
	if strings.Contains(strings.ToLower(first.Content), "unknown") {
		t.Errorf("first content = %q, want the license placeholder dropped", first.Content)
	}
	if first.Metadata["distribution"] != "JSON" || first.Metadata["version"] != "0.98" {
		t.Errorf("first metadata = %v, want distribution and version", first.Metadata)
	}
	if first.Metadata["module"] != "JSON" {
		t.Errorf("first metadata module = %q, want JSON", first.Metadata["module"])
	}
	if first.Metadata["status"] != "backpan" {
		t.Errorf("first metadata status = %q, want the index status kept", first.Metadata["status"])
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from date")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2005-07-18" {
		t.Errorf("first published date = %q, want 2005-07-18", got)
	}

	// Every hit is a release page, and every release name ends in its version.
	for i, res := range out.Results {
		if !strings.HasPrefix(res.URL, metacpanReleaseURL) {
			t.Errorf("result %d: url %q is not a release page", i, res.URL)
		}
		if !strings.Contains(res.Title, "-") {
			t.Errorf("result %d: title %q carries no version", i, res.Title)
		}
	}
}
