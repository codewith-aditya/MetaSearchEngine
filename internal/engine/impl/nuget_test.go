package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

func TestNuGetInfo(t *testing.T) {
	info := newRegistryEngine(t, "nuget", "ng").Info()
	if info.Key != "nuget" {
		t.Errorf("key = %q, want %q", info.Key, "nuget")
	}
	if info.Shortcut != "ng" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "ng")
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

func TestNuGetRequest(t *testing.T) {
	eng := newRegistryEngine(t, "nuget", "ng")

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
	if !strings.HasPrefix(req.URL, nuGetSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, nuGetSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q": "json parser",
		// The service pages with an offset: page 3 starts at hit 40.
		"skip": "40",
		"take": "20",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	// The search service shares its quota across nuget.org clients.
	if ua := req.Header.Get("User-Agent"); ua != nuGetDefaultUserAgent {
		t.Errorf("User-Agent = %q, want %q", ua, nuGetDefaultUserAgent)
	}

	// Page 1 has no offset.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json"})
	if err != nil {
		t.Fatalf("Request page 1: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("skip"); got != "0" {
		t.Errorf("skip = %q on page 1, want 0", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestNuGetResponse(t *testing.T) {
	eng := newRegistryEngine(t, "nuget", "ng")
	out := registryResults(t, eng, "nuget.json", nuGetSearchURL+"?q=json&skip=0&take=20")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 hits of the fixture", len(out.Results))
	}

	// The fixture is the real answer to "json"; pinning the top hit catches a
	// renamed JSON field (id, description, version, totalDownloads, ...).
	first := out.Results[0]
	if first.Title != "Newtonsoft.Json" {
		t.Errorf("first title = %q, want Newtonsoft.Json", first.Title)
	}
	if first.URL != "https://www.nuget.org/packages/Newtonsoft.Json/13.0.4" {
		t.Errorf("first url = %q, want the gallery page", first.URL)
	}
	for _, want := range []string{
		"Json.NET is a popular high-performance JSON framework for .NET",
		"v13.0.4",
		"10336321958 downloads",
	} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want %q", first.Content, want)
		}
	}
	if first.Metadata["version"] != "13.0.4" {
		t.Errorf("first metadata version = %q, want 13.0.4", first.Metadata["version"])
	}
	if first.Metadata["downloads"] != "10336321958" {
		t.Errorf("first metadata downloads = %q, want 10336321958", first.Metadata["downloads"])
	}
	if first.Metadata["author"] != "James Newton-King" {
		t.Errorf("first metadata author = %q, want James Newton-King", first.Metadata["author"])
	}
	if first.Metadata["project_url"] != "https://www.newtonsoft.com/json" {
		t.Errorf("first metadata project_url = %q", first.Metadata["project_url"])
	}
	if first.Metadata["verified"] != "true" {
		t.Errorf("first metadata verified = %q, want true", first.Metadata["verified"])
	}
	// The search payload carries no timestamp, so no date may be invented.
	if first.PublishedDate != nil {
		t.Errorf("first published date = %v, want nil (payload has none)", first.PublishedDate)
	}

	// The payload only publishes API urls (@id, registration); the result must
	// link to the gallery instead.
	for i, res := range out.Results {
		if strings.Contains(res.URL, "api.nuget.org") {
			t.Errorf("result %d: url %q points at the API", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, nuGetPageURL) {
			t.Errorf("result %d: url %q is not a gallery page", i, res.URL)
		}
	}
}

// TestNuGetResponseFallback covers a hit without a version and without a
// description: the summary fills the snippet and the URL drops the version
// segment instead of ending in a slash.
func TestNuGetResponseFallback(t *testing.T) {
	eng := newRegistryEngine(t, "nuget", "ng")
	body := []byte(`{"totalHits":1,"data":[{"id":"Vendor.Pkg","description":"","summary":"A summary","version":"","projectUrl":null,"totalDownloads":0,"authors":[]}]}`)

	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: nuGetSearchURL, Body: body}, &models.SearchQuery{Query: "pkg"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(out.Results))
	}
	res := out.Results[0]
	if res.URL != "https://www.nuget.org/packages/Vendor.Pkg" {
		t.Errorf("url = %q, want the version-less gallery page", res.URL)
	}
	if res.Content != "A summary" {
		t.Errorf("content = %q, want the summary", res.Content)
	}
	if _, ok := res.Metadata["project_url"]; ok {
		t.Errorf("metadata = %v, want no project_url key for a null projectUrl", res.Metadata)
	}
	if _, ok := res.Metadata["author"]; ok {
		t.Errorf("metadata = %v, want no author key for an empty authors list", res.Metadata)
	}
}
