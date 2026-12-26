package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

func TestRubyGemsInfo(t *testing.T) {
	info := newRegistryEngine(t, "rubygems", "rg").Info()
	if info.Key != "rubygems" {
		t.Errorf("key = %q, want %q", info.Key, "rubygems")
	}
	if info.Shortcut != "rg" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "rg")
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

func TestRubyGemsRequest(t *testing.T) {
	eng := newRegistryEngine(t, "rubygems", "rg")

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
	if !strings.HasPrefix(req.URL, rubyGemsSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, rubyGemsSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"query": "json parser",
		"page":  "2",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	// rubygems.org asks API clients to identify themselves.
	if ua := req.Header.Get("User-Agent"); ua != rubyGemsDefaultUserAgent {
		t.Errorf("User-Agent = %q, want %q", ua, rubyGemsDefaultUserAgent)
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

func TestRubyGemsResponse(t *testing.T) {
	eng := newRegistryEngine(t, "rubygems", "rg")
	out := registryResults(t, eng, "rubygems.json", rubyGemsSearchURL+"?query=json&page=1")

	// The endpoint serves a fixed page of 30 gems.
	if len(out.Results) != 30 {
		t.Errorf("results = %d, want the 30 hits of the fixture", len(out.Results))
	}

	// The fixture is the real answer to "json"; pinning the top hit catches a
	// renamed JSON field (name, info, version, downloads, project_uri, ...).
	first := out.Results[0]
	if first.Title != "json" {
		t.Errorf("first title = %q, want json", first.Title)
	}
	if first.URL != "https://rubygems.org/gems/json" {
		t.Errorf("first url = %q, want the gem page", first.URL)
	}
	for _, want := range []string{
		"This is a JSON implementation as a Ruby extension in C.",
		"v3.3.2",
		"1477078381 downloads",
	} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want %q", first.Content, want)
		}
	}
	if first.Metadata["version"] != "3.3.2" {
		t.Errorf("first metadata version = %q, want 3.3.2", first.Metadata["version"])
	}
	if first.Metadata["downloads"] != "1477078381" {
		t.Errorf("first metadata downloads = %q, want 1477078381", first.Metadata["downloads"])
	}
	if first.Metadata["homepage"] != "https://github.com/ruby/json" {
		t.Errorf("first metadata homepage = %q", first.Metadata["homepage"])
	}
	if first.Metadata["author"] != "Florian Frank" {
		t.Errorf("first metadata author = %q, want Florian Frank", first.Metadata["author"])
	}
	// The search payload carries no timestamp, so no date may be invented.
	if first.PublishedDate != nil {
		t.Errorf("first published date = %v, want nil (payload has none)", first.PublishedDate)
	}

	// Every hit points at a gem page, never at the API.
	for i, res := range out.Results {
		if strings.Contains(res.URL, "/api/v1/") {
			t.Errorf("result %d: url %q points at the API", i, res.URL)
		}
		if strings.HasPrefix(res.URL, "https://github.com/") {
			t.Errorf("result %d: url %q points at the homepage, not the gem page", i, res.URL)
		}
	}
}

// TestRubyGemsResponseFallback covers a hit without project_uri and without a
// homepage: the URL must be derived from the name instead of being dropped.
func TestRubyGemsResponseFallback(t *testing.T) {
	eng := newRegistryEngine(t, "rubygems", "rg")
	body := []byte(`[{"name":"rails","info":"","version":"8.0.0","downloads":500,"homepage_uri":null,"project_uri":null}]`)

	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: rubyGemsSearchURL, Body: body}, &models.SearchQuery{Query: "rails"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(out.Results))
	}
	res := out.Results[0]
	if res.URL != "https://rubygems.org/gems/rails" {
		t.Errorf("url = %q, want the derived gem page", res.URL)
	}
	if res.Content != "v8.0.0 · 500 downloads" {
		t.Errorf("content = %q, want the version and downloads", res.Content)
	}
	if _, ok := res.Metadata["homepage"]; ok {
		t.Errorf("metadata = %v, want no homepage key for a null homepage_uri", res.Metadata)
	}
}
