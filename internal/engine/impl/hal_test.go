package impl

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// halFixture loads the saved live answer of the HAL API.
func halFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "hal.json"))
	if err != nil {
		t.Fatalf("read fixture hal.json: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture hal.json is empty")
	}
	return body
}

func newHal(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "hal", Engine: "hal"})
	if err != nil {
		t.Fatalf("engine.New(hal): %v", err)
	}
	return eng
}

func TestHalInfo(t *testing.T) {
	info := newHal(t).Info()
	if info.Key != "hal" {
		t.Errorf("key = %q, want hal", info.Key)
	}
	if info.Shortcut != "hal" {
		t.Errorf("shortcut = %q, want hal", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != halMaxPage {
		t.Errorf("max page = %d, want %d", info.MaxPage, halMaxPage)
	}
	want := map[string]bool{"science": true, "scientific publications": true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v miss %v", info.Categories, want)
	}
}

func TestHalRequest(t *testing.T) {
	eng := newHal(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "graph neural network", PageNo: 3})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 3")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, halSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, halSearchURL+"?")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":    "graph neural network",
		"rows": "20",
		// Solr pages with an offset: page 3 starts at hit 40.
		"start": "40",
		"wt":    "json",
	} {
		if got := parsed.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	// Without fl the API answers citation labels instead of titles.
	for _, field := range []string{"title_s", "abstract_s", "uri_s", "producedDateY_i"} {
		if fields := parsed.Query().Get("fl"); !strings.Contains(fields, field) {
			t.Errorf("fl = %q, want it to contain %q", fields, field)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "graph", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestHalResponse(t *testing.T) {
	eng := newHal(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        halSearchURL,
		Body:       halFixture(t),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "graph neural network"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" || res.URL == "" || res.Content == "" {
			t.Errorf("result %d (%s): empty field %+v", i, res.URL, res)
		}
		if !strings.HasPrefix(res.URL, "https://") {
			t.Errorf("result %d: url %q is not https", i, res.URL)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
		if runes := []rune(res.Content); len(runes) > halSnippet+1 {
			t.Errorf("result %d: snippet is %d runes, want <= %d", i, len(runes), halSnippet+1)
		}
	}

	first := out.Results[0]
	if first.Title != "Graph Neural Network, ChebNet, Graph Convolutional Network, and Graph Autoencoder: Tutorial and Survey" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://hal.science/hal-04642650v1" {
		t.Errorf("first url = %q, want the HAL landing page", first.URL)
	}
	if !strings.HasPrefix(first.Content, "This is a tutorial paper") {
		t.Errorf("first content = %q", first.Content)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from producedDate_s")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2024-07-10" {
		t.Errorf("first published date = %q, want 2024-07-10", got)
	}
	if got := first.Metadata["type"]; got != "Document" {
		t.Errorf("first metadata type = %q, want the UNDEFINED code rendered as Document", got)
	}
	if got := first.Metadata["language"]; got != "en" {
		t.Errorf("first metadata language = %q, want en", got)
	}

	// DOIs are metadata only: the reader gets the deposited full text.
	withDOI := 0
	for _, res := range out.Results {
		if res.Metadata["doi"] != "" {
			withDOI++
		}
	}
	if withDOI < 3 {
		t.Errorf("results with a doi = %d, want >= 3", withDOI)
	}
}

// TestHalTextShapes covers the Solr fields that come back as an array when a
// merged record carries several values.
func TestHalTextShapes(t *testing.T) {
	body := []byte(`{"response":{"numFound":1,"docs":[{
		"docid":"1",
		"title_s":["A merged record"],
		"abstract_s":["An abstract."],
		"uri_s":["https://hal.science/hal-1v1","https://hal.science/hal-1v2"],
		"journalTitle_s":["Journal of Tests"],
		"producedDateY_i":2021
	}]}}`)
	var answer halAnswer
	if err := json.Unmarshal(body, &answer); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(answer.Response.Docs) != 1 {
		t.Fatalf("docs = %d, want 1", len(answer.Response.Docs))
	}
	doc := answer.Response.Docs[0]
	if got := string(doc.URI); got != "https://hal.science/hal-1v1" {
		t.Errorf("uri = %q, want the first value", got)
	}
	if got := string(doc.Journal); got != "Journal of Tests" {
		t.Errorf("journal = %q", got)
	}
	if got := halURL(doc); got != "https://hal.science/hal-1v1" {
		t.Errorf("url = %q", got)
	}
	if got := halDate(doc); got == nil || got.Year() != 2021 {
		t.Errorf("date = %v, want the producedDateY_i year", got)
	}
}

// TestHalCitationFallback covers the snippet built for records without an
// abstract.
func TestHalCitationFallback(t *testing.T) {
	doc := halDoc{
		Title:        []string{"A thesis without an abstract"},
		Authors:      []string{"Ada Lovelace", "Grace Hopper", "Alan Turing", "Edsger Dijkstra"},
		URI:          "https://hal.science/hal-2v1",
		DocType:      "THESE",
		ProducedYear: 1999,
	}
	if got := halCitation(doc); got != "Ada Lovelace, Grace Hopper, Alan Turing et al. · Thesis · 1999" {
		t.Errorf("citation = %q", got)
	}
}

// TestHalLive queries the real API. It is skipped unless METASUCHERENGINE_LIVE_TESTS=1 so
// that `go test ./...` stays offline and deterministic.
func TestHalLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live HAL API")
	}
	eng := newHal(t)
	q := &models.SearchQuery{Query: "graph neural network", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		if errors.Is(err, netx.ErrBlocked) {
			t.Skipf("live HAL refused the request: %v", err)
		}
		t.Fatalf("live GET %s: %v", req.URL, err)
	}

	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("live answer gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || res.URL == "" || res.Content == "" {
			t.Errorf("live result %d (%s): empty field", i, res.URL)
		}
	}
	t.Logf("live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
