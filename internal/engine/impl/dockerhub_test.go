package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

func TestDockerHubInfo(t *testing.T) {
	info := newRegistryEngine(t, "dockerhub", "dh").Info()
	if info.Key != "dockerhub" {
		t.Errorf("key = %q, want %q", info.Key, "dockerhub")
	}
	if info.Shortcut != "dh" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "dh")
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

func TestDockerHubRequest(t *testing.T) {
	eng := newRegistryEngine(t, "dockerhub", "dh")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "postgres", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, dockerHubSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, dockerHubSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"query":     "postgres",
		"page_size": "20",
		"page":      "2",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	// Hub's edge sits behind Cloudflare, so the request names this client.
	if ua := req.Header.Get("User-Agent"); ua != dockerHubDefaultUserAgent {
		t.Errorf("User-Agent = %q, want %q", ua, dockerHubDefaultUserAgent)
	}

	// Page 1 is the default when the caller sends no page number.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "postgres"})
	if err != nil {
		t.Fatalf("Request page 1: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("page"); got != "1" {
		t.Errorf("page = %q on page 1, want 1", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "postgres", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestDockerHubResponse(t *testing.T) {
	eng := newRegistryEngine(t, "dockerhub", "dh")
	out := registryResults(t, eng, "dockerhub.json", dockerHubSearchURL+"?query=postgres&page_size=20&page=1")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 hits of the fixture", len(out.Results))
	}

	// The fixture is the real answer to "postgres"; pinning the top hit catches
	// a renamed JSON field (repo_name, short_description, star_count, ...).
	first := out.Results[0]
	if first.Title != "postgres" {
		t.Errorf("first title = %q, want postgres", first.Title)
	}
	// Official images live under /_/; hub.docker.com/r/postgres answers 404.
	if first.URL != "https://hub.docker.com/_/postgres" {
		t.Errorf("first url = %q, want the official image page", first.URL)
	}
	for _, want := range []string{
		"The PostgreSQL object-relational database system provides reliability and data integrity.",
		"Official image",
		"15072 stars",
		"13562646679 pulls",
	} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want %q", first.Content, want)
		}
	}
	if first.Metadata["stars"] != "15072" {
		t.Errorf("first metadata stars = %q, want 15072", first.Metadata["stars"])
	}
	if first.Metadata["pulls"] != "13562646679" {
		t.Errorf("first metadata pulls = %q, want 13562646679", first.Metadata["pulls"])
	}
	if first.Metadata["official"] != "true" {
		t.Errorf("first metadata official = %q, want true", first.Metadata["official"])
	}
	// The search payload carries no timestamp, so no date may be invented.
	if first.PublishedDate != nil {
		t.Errorf("first published date = %v, want nil (payload has none)", first.PublishedDate)
	}

	// A user repository keeps its namespace in the URL and is not badged.
	var user *models.Result
	for i := range out.Results {
		if out.Results[i].Title == "cimg/postgres" {
			user = &out.Results[i]
			break
		}
	}
	if user == nil {
		t.Fatal("cimg/postgres missing from the results")
	}
	if user.URL != "https://hub.docker.com/r/cimg/postgres" {
		t.Errorf("user url = %q", user.URL)
	}
	if strings.Contains(user.Content, "Official image") {
		t.Errorf("user content = %q, must not claim the official badge", user.Content)
	}
	if !strings.Contains(user.Content, "912430223 pulls") {
		t.Errorf("user content = %q, want the pull count", user.Content)
	}
	if _, ok := user.Metadata["official"]; ok {
		t.Errorf("user metadata = %v, must not carry the official badge", user.Metadata)
	}

	// No hit may point at the API host.
	for i, res := range out.Results {
		if strings.Contains(res.URL, "/v2/search") {
			t.Errorf("result %d: url %q points at the API", i, res.URL)
		}
	}
}

// TestDockerHubPageURLs covers the three shapes the catalogue returns: an
// official image (bare name), a bare name that is not official (lives in the
// library namespace) and a namespaced user repository.
func TestDockerHubPageURLs(t *testing.T) {
	eng := newRegistryEngine(t, "dockerhub", "dh")
	body := []byte(`{"count":3,"results":[
		{"repo_name":"postgres","short_description":"The database","star_count":15072,"pull_count":13562646679,"is_official":true},
		{"repo_name":"alpine","short_description":"","star_count":0,"pull_count":0,"is_official":false},
		{"repo_name":"cimg/postgres","short_description":"CI images","star_count":9,"pull_count":912430223,"is_official":false}
	]}`)

	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: dockerHubSearchURL, Body: body}, &models.SearchQuery{Query: "postgres"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	want := map[string]string{
		"postgres":      "https://hub.docker.com/_/postgres",
		"alpine":        "https://hub.docker.com/r/library/alpine",
		"cimg/postgres": "https://hub.docker.com/r/cimg/postgres",
	}
	if len(out.Results) != len(want) {
		t.Fatalf("results = %d, want %d", len(out.Results), len(want))
	}
	for _, res := range out.Results {
		if got := want[res.Title]; got != res.URL {
			t.Errorf("%s url = %q, want %q", res.Title, res.URL, got)
		}
		if res.Content == "" {
			t.Errorf("%s: empty snippet", res.Title)
		}
	}
}
