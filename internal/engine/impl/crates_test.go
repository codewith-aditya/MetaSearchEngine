package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

func TestCratesInfo(t *testing.T) {
	info := newRegistryEngine(t, "crates", "crt").Info()
	if info.Key != "crates" {
		t.Errorf("key = %q, want %q", info.Key, "crates")
	}
	if info.Shortcut != "crt" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "crt")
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

func TestCratesRequest(t *testing.T) {
	eng := newRegistryEngine(t, "crates", "crt")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, cratesSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, cratesSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":        "json parser",
		"per_page": "20",
		"page":     "2",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	// crates.io refuses requests that do not name the client.
	if ua := req.Header.Get("User-Agent"); ua != cratesDefaultUserAgent {
		t.Errorf("User-Agent = %q, want %q", ua, cratesDefaultUserAgent)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestCratesResponse(t *testing.T) {
	eng := newRegistryEngine(t, "crates", "crt")
	out := registryResults(t, eng, "crates.json", cratesSearchURL+"?q=json+parser&per_page=20&page=1")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 hits of the fixture", len(out.Results))
	}

	// Pinned to the fixture's top crate: catches a renamed JSON field (name,
	// max_version, updated_at).
	first := out.Results[0]
	if first.Title != "json-event-parser" {
		t.Errorf("first title = %q, want json-event-parser", first.Title)
	}
	if first.URL != "https://crates.io/crates/json-event-parser" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "A JSON event parser and serializer") {
		t.Errorf("first content = %q, want the description", first.Content)
	}
	if !strings.Contains(first.Content, "v0.3.0") {
		t.Errorf("first content = %q, want the version", first.Content)
	}
	if !strings.Contains(first.Content, "2115584 downloads") {
		t.Errorf("first content = %q, want the download count", first.Content)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from updated_at")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-11-24" {
		t.Errorf("first published date = %q, want 2026-11-24", got)
	}
	if first.Metadata["version"] != "0.3.0" {
		t.Errorf("first metadata version = %q, want 0.3.0", first.Metadata["version"])
	}
	// The description in the payload ends with a newline; the snippet must not.
	for i, res := range out.Results {
		if strings.TrimSpace(res.Content) != res.Content {
			t.Errorf("result %d: snippet %q has leading/trailing space", i, res.Content)
		}
	}
}

// TestCratesResponseErrors covers the API refusing a query it still answers
// with HTTP 200 and an errors[] array.
func TestCratesResponseErrors(t *testing.T) {
	eng := newRegistryEngine(t, "crates", "crt")
	body := []byte(`{"errors":[{"detail":"cannot request more than 100 items"}]}`)

	_, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: cratesSearchURL, Body: body}, &models.SearchQuery{Query: "json"})
	if err == nil {
		t.Fatal("Response accepted an errors[] payload, want an error")
	}
	if !strings.Contains(err.Error(), "cannot request more than 100 items") {
		t.Errorf("error = %v, want the API detail", err)
	}
}
