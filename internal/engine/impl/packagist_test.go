package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

func TestPackagistInfo(t *testing.T) {
	info := newRegistryEngine(t, "packagist", "pk").Info()
	if info.Key != "packagist" {
		t.Errorf("key = %q, want %q", info.Key, "packagist")
	}
	if info.Shortcut != "pk" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "pk")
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

func TestPackagistRequest(t *testing.T) {
	eng := newRegistryEngine(t, "packagist", "pk")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: 3})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 3")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, packagistSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, packagistSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":    "json parser",
		"page": "3",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	// Packagist asks API clients to identify themselves.
	if ua := req.Header.Get("User-Agent"); ua != packagistDefaultUserAgent {
		t.Errorf("User-Agent = %q, want %q", ua, packagistDefaultUserAgent)
	}

	// Page 1 is the default when the caller sends no page number.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json"})
	if err != nil {
		t.Fatalf("Request page 1: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("page"); got != "1" {
		t.Errorf("page = %q on page 1, want 1", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestPackagistResponse(t *testing.T) {
	eng := newRegistryEngine(t, "packagist", "pk")
	out := registryResults(t, eng, "packagist.json", packagistSearchURL+"?q=json&page=1")

	// The endpoint serves 15 packages per page by default.
	if len(out.Results) != 15 {
		t.Errorf("results = %d, want the 15 hits of the fixture", len(out.Results))
	}

	// The fixture is the real answer to "json"; pinning the top hit catches a
	// renamed JSON field (name, description, url, downloads, favers, ...).
	first := out.Results[0]
	if first.Title != "justinrainbow/json-schema" {
		t.Errorf("first title = %q, want justinrainbow/json-schema", first.Title)
	}
	if first.URL != "https://packagist.org/packages/justinrainbow/json-schema" {
		t.Errorf("first url = %q, want the package page", first.URL)
	}
	for _, want := range []string{
		"A library to validate a json schema.",
		"392440880 downloads",
		"3675 favers",
	} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want %q", first.Content, want)
		}
	}
	if first.Metadata["downloads"] != "392440880" {
		t.Errorf("first metadata downloads = %q, want 392440880", first.Metadata["downloads"])
	}
	if first.Metadata["favers"] != "3675" {
		t.Errorf("first metadata favers = %q, want 3675", first.Metadata["favers"])
	}
	if first.Metadata["repository"] != "https://github.com/jsonrainbow/json-schema" {
		t.Errorf("first metadata repository = %q", first.Metadata["repository"])
	}
	// The search payload carries no timestamp, so no date may be invented.
	if first.PublishedDate != nil {
		t.Errorf("first published date = %v, want nil (payload has none)", first.PublishedDate)
	}

	// Every hit stays on packagist.org, never on the API or the repository.
	for i, res := range out.Results {
		if !strings.HasPrefix(res.URL, packagistPageURL) {
			t.Errorf("result %d: url %q is not a package page", i, res.URL)
		}
	}
}

// TestPackagistResponseFallback covers a hit without url: the page must be
// derived from the vendor/package name instead of being dropped.
func TestPackagistResponseFallback(t *testing.T) {
	eng := newRegistryEngine(t, "packagist", "pk")
	body := []byte(`{"total":1,"results":[{"name":"vendor/pkg","description":"","url":"","repository":"","downloads":12,"favers":0}]}`)

	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: packagistSearchURL, Body: body}, &models.SearchQuery{Query: "pkg"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(out.Results))
	}
	res := out.Results[0]
	if res.URL != "https://packagist.org/packages/vendor/pkg" {
		t.Errorf("url = %q, want the derived package page", res.URL)
	}
	if res.Content != "12 downloads" {
		t.Errorf("content = %q, want the download count", res.Content)
	}
	if _, ok := res.Metadata["repository"]; ok {
		t.Errorf("metadata = %v, want no repository key for an empty repository", res.Metadata)
	}
}
