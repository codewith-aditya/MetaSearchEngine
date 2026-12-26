package impl

import (
	"context"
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

// dataciteFixture loads the saved live answer of the DataCite API.
func dataciteFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "datacite.json"))
	if err != nil {
		t.Fatalf("read fixture datacite.json: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture datacite.json is empty")
	}
	return body
}

func newDatacite(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "datacite", Engine: "datacite"})
	if err != nil {
		t.Fatalf("engine.New(datacite): %v", err)
	}
	return eng
}

func TestDataciteInfo(t *testing.T) {
	info := newDatacite(t).Info()
	if info.Key != "datacite" {
		t.Errorf("key = %q, want datacite", info.Key)
	}
	if info.Shortcut != "dc" {
		t.Errorf("shortcut = %q, want dc", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != dataciteMaxPage {
		t.Errorf("max page = %d, want %d", info.MaxPage, dataciteMaxPage)
	}
	// The API routinely needs more than the shared 4 s default.
	if info.Timeout != dataciteTimeout {
		t.Errorf("timeout = %v, want the engine's %v", info.Timeout, dataciteTimeout)
	}
	want := map[string]bool{"science": true, "scientific publications": true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v miss %v", info.Categories, want)
	}
}

func TestDataciteRequest(t *testing.T) {
	eng := newDatacite(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "seismic tomography", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, dataciteEndpoint+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, dataciteEndpoint+"?")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"query":        "seismic tomography",
		"page[number]": "2",
		"page[size]":   "20",
	} {
		if got := parsed.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "seismic", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestDataciteResponse(t *testing.T) {
	eng := newDatacite(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        dataciteEndpoint,
		Body:       dataciteFixture(t),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "seismic tomography"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 20 {
		t.Fatalf("results = %d, want the 20 records of the fixture", len(out.Results))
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
		// DataCite descriptions are full abstracts, one of them 5 kB long: the
		// cap is the reason the result list stays readable.
		if runes := []rune(res.Content); len(runes) > dataciteSnippet+1 {
			t.Errorf("result %d: snippet is %d runes, want <= %d", i, len(runes), dataciteSnippet+1)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d: PublishedDate not parsed from publicationYear", i)
		}
	}
	if first := out.Results[0]; !strings.HasSuffix(first.Content, "…") || len([]rune(first.Content)) != dataciteSnippet+1 {
		t.Errorf("first content = %d runes (suffix %q), want a clipped %d+1", len([]rune(first.Content)), first.Content[len(first.Content)-3:], dataciteSnippet)
	}

	// Pin the arXiv deposit: it exercises titles[0], url, publicationYear and the
	// Abstract description type in one record.
	var arxiv *models.Result
	for i := range out.Results {
		if out.Results[i].Metadata["doi"] == "10.48550/arxiv.2604.27428" {
			arxiv = &out.Results[i]
			break
		}
	}
	if arxiv == nil {
		t.Fatal("arXiv DOI 10.48550/arxiv.2604.27428 missing from the results")
	}
	if arxiv.Title != "Wave-Equation Migration Velocity Analysis for Multistatic Synthetic Aperture Ultrasound" {
		t.Errorf("title = %q", arxiv.Title)
	}
	if arxiv.URL != "https://arxiv.org/abs/2604.27428" {
		t.Errorf("url = %q, want the registered landing page", arxiv.URL)
	}
	if !strings.HasPrefix(arxiv.Content, "Sound speed heterogeneities") {
		t.Errorf("content = %q", arxiv.Content)
	}
	if got := arxiv.PublishedDate.UTC().Format("2006-01-02"); got != "2026-01-01" {
		t.Errorf("published date = %q, want 2026-01-01", got)
	}
	if got := arxiv.Metadata["type"]; got != "Article (Preprint)" {
		t.Errorf("metadata type = %q, want the general and refined types", got)
	}
	if got := arxiv.Metadata["publisher"]; got != "arXiv" {
		t.Errorf("metadata publisher = %q", got)
	}
}

// TestDataciteFallbacks covers the records that carry a translated title only,
// no registered URL, and no description at all.
func TestDataciteFallbacks(t *testing.T) {
	attrs := dataciteAttrs{
		DOI:             "10.9999/example",
		PublicationYear: 2021,
		Titles: []dataciteTitle{
			{Title: "Titre traduit", TitleType: "TranslatedTitle"},
		},
	}
	if got := dataciteTitleOf(attrs); got != "Titre traduit" {
		t.Errorf("title = %q, want the translated title as fallback", got)
	}
	if got := dataciteURL(dataciteRecord{Attributes: attrs}); got != "https://doi.org/10.9999/example" {
		t.Errorf("url = %q, want the DOI resolver", got)
	}
	if got := dataciteCitation(attrs); got != "2021" {
		t.Errorf("citation = %q, want the year alone", got)
	}

	attrs.Creators = []dataciteCreator{{GivenName: "Ada", FamilyName: "Lovelace"}}
	attrs.Container.Title = "Journal of Tests"
	if got := dataciteCitation(attrs); got != "Ada Lovelace · Journal of Tests · 2021" {
		t.Errorf("citation = %q", got)
	}
}

// TestDataciteLive queries the real API. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and deterministic.
func TestDataciteLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live DataCite API")
	}
	eng := newDatacite(t)
	q := &models.SearchQuery{Query: "seismic tomography", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		if errors.Is(err, netx.ErrBlocked) {
			t.Skipf("live DataCite refused the request: %v", err)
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
