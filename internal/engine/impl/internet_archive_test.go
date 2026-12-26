package impl

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"

	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

func TestInternetArchiveInfo(t *testing.T) {
	info := batchBEngine(t, "internet_archive").Info()
	if info.Key != "internet_archive" || info.Shortcut != "ia" {
		t.Fatalf("key/shortcut = %q/%q, want internet_archive/ia", info.Key, info.Shortcut)
	}
	want := map[string]bool{models.CategoryGeneral: true, models.CategoryFiles: true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
	if !info.Paging || info.MaxPage != 10 {
		t.Fatalf("paging/max_page = %v/%d, want true/10", info.Paging, info.MaxPage)
	}
	// archive.org's Solr front end is slow enough that the 4 s default already
	// produced a timeout during the live check.
	if info.Timeout != internetArchiveTimeout {
		t.Errorf("timeout = %v, want %v", info.Timeout, internetArchiveTimeout)
	}
}

func TestInternetArchiveRequest(t *testing.T) {
	eng := batchBEngine(t, "internet_archive")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if !strings.HasPrefix(req.URL, internetArchiveSearchURL+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, internetArchiveSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":      "json parser",
		"rows":   "20",
		"page":   "2",
		"output": "json",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	fields := u.Query()["fl[]"]
	if !slices.Equal(fields, internetArchiveFields) {
		t.Errorf("fl[] = %v, want %v", fields, internetArchiveFields)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

// TestInternetArchiveResponse parses testdata/internet_archive.json, a live
// capture of
// https://archive.org/advancedsearch.php?q=json+parser&fl[]=identifier&
// fl[]=title&fl[]=creator&fl[]=year&fl[]=mediatype&fl[]=publicdate&
// fl[]=downloads&rows=20&page=1&output=json taken on 2026-12-26
// (HTTP 200, 5104 bytes, numFound 1998, 20 docs).
func TestInternetArchiveResponse(t *testing.T) {
	eng := batchBEngine(t, "internet_archive")
	out := batchBResults(t, eng, "internet_archive.json", internetArchiveSearchURL+"?q=json+parser&page=1", "json parser")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 docs of the capture", len(out.Results))
	}

	first := out.Results[0]
	const identifier = "GithubArchiveOf_GSA_GSA_code-gov-repos-parser_20250306"
	if first.Title != "code-gov-repos-parser" {
		t.Errorf("first title = %q, want code-gov-repos-parser", first.Title)
	}
	if first.URL != "https://archive.org/details/"+identifier {
		t.Errorf("first url = %q", first.URL)
	}
	for _, want := range []string{"General Services Administration", "data", "2025", "5 downloads"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want %q", first.Content, want)
		}
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from publicdate")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2025-03-11" {
		t.Errorf("first published date = %q, want 2025-03-11", got)
	}
	for key, want := range map[string]string{
		"mediatype": "data",
		"year":      "2025",
		"creator":   "General Services Administration",
		"downloads": "5",
	} {
		if got := first.Metadata[key]; got != want {
			t.Errorf("first metadata %s = %q, want %q", key, got, want)
		}
	}

	// The second doc of the capture carries no year: the snippet and the
	// metadata must simply omit it instead of printing an empty field.
	second := out.Results[1]
	if strings.Contains(second.Content, "  ") || strings.Contains(second.Content, "· ·") {
		t.Errorf("second content = %q, want no empty field", second.Content)
	}
	if _, ok := second.Metadata["year"]; ok {
		t.Errorf("second metadata year = %q, want the key absent", second.Metadata["year"])
	}
	if second.Metadata["mediatype"] != "texts" {
		t.Errorf("second metadata mediatype = %q, want texts", second.Metadata["mediatype"])
	}
}

// TestInternetArchiveField covers the Solr quirk that motivates the custom
// decoder: the same field is a string for one item and a list for the next, and
// year arrives as a bare number.
func TestInternetArchiveField(t *testing.T) {
	body := []byte(`{"response": {"numFound": 2, "docs": [
	  {"identifier": "one", "title": ["First title", "Second title"], "creator": ["A", "B", "C", "D"], "year": 1985, "mediatype": "texts", "publicdate": "2018-09-27T19:22:11Z"},
	  {"identifier": "two", "title": null, "creator": "Single Creator", "year": "1999", "mediatype": ["software"]}
	]}}`)

	eng := batchBEngine(t, "internet_archive")
	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: internetArchiveSearchURL, Body: body}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("results = %d, want 2", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "First title" {
		t.Errorf("first title = %q, want the first entry of the list", first.Title)
	}
	// The snippet shows two creators, the metadata three.
	if !strings.Contains(first.Content, "A, B · texts · 1985") {
		t.Errorf("first content = %q, want the first two creators", first.Content)
	}
	if got := first.Metadata["creator"]; got != "A, B, C" {
		t.Errorf("first metadata creator = %q, want three names", got)
	}

	second := out.Results[1]
	if second.Title != "two" {
		t.Errorf("second title = %q, want the identifier fallback", second.Title)
	}
	if !strings.Contains(second.Content, "Single Creator · software · 1999") {
		t.Errorf("second content = %q, want the scalar creator and the string year", second.Content)
	}
	if second.PublishedDate != nil {
		t.Errorf("second published date = %v, want none (no publicdate)", second.PublishedDate)
	}

	if _, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: []byte(`[]`)}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("Response accepted an array instead of the envelope, want an error")
	}
}
