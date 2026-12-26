package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
)

func TestMavenInfo(t *testing.T) {
	info := newRegistryEngine(t, "maven", "mvn").Info()
	if info.Key != "maven" {
		t.Errorf("key = %q, want %q", info.Key, "maven")
	}
	if info.Shortcut != "mvn" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "mvn")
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

func TestMavenRequest(t *testing.T) {
	eng := newRegistryEngine(t, "maven", "mvn")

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
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if !strings.HasPrefix(req.URL, mavenSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, mavenSearchURL+"?")
	}
	for key, want := range map[string]string{
		"q":    "json parser",
		"rows": "20",
		// Solr pages with an offset: page 3 starts at hit 40.
		"start": "40",
		"wt":    "json",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if accept := req.Header.Get("Accept"); !strings.Contains(accept, "json") {
		t.Errorf("Accept = %q, want a JSON accept header", accept)
	}

	// Page 1 has no offset.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json parser"})
	if err != nil {
		t.Fatalf("Request page 1: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("start"); got != "0" {
		t.Errorf("start = %q on page 1, want 0", got)
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestMavenResponse(t *testing.T) {
	eng := newRegistryEngine(t, "maven", "mvn")
	out := registryResults(t, eng, "maven.json", mavenSearchURL+"?q=json+parser&rows=20&start=0&wt=json")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 docs of the fixture", len(out.Results))
	}

	// Pinning the top hit catches a renamed Solr field (g, a, latestVersion...).
	first := out.Results[0]
	if first.Title != "com.undabot.izzy-json-api-android:parser" {
		t.Errorf("first title = %q, want the full coordinate", first.Title)
	}
	if first.URL != "https://central.sonatype.com/artifact/com.undabot.izzy-json-api-android/parser" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "v1.0.0") {
		t.Errorf("first content = %q, want the latest version", first.Content)
	}
	if !strings.Contains(first.Content, "2 versions") {
		t.Errorf("first content = %q, want the version count", first.Content)
	}
	if first.Metadata["group"] != "com.undabot.izzy-json-api-android" || first.Metadata["artifact"] != "parser" {
		t.Errorf("first metadata = %v, want the coordinate halves", first.Metadata)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from timestamp")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2021-06-08" {
		t.Errorf("first published date = %q, want 2021-06-08", got)
	}

	// Every hit must be a coordinate, never a bare artifact name: "parser"
	// alone matches ten different groups in this fixture.
	for i, res := range out.Results {
		if !strings.Contains(res.Title, ":") {
			t.Errorf("result %d: title %q is not a group:artifact coordinate", i, res.Title)
		}
		if !strings.HasPrefix(res.URL, mavenArtifactURL) {
			t.Errorf("result %d: url %q does not point at the artifact page", i, res.URL)
		}
	}
}
