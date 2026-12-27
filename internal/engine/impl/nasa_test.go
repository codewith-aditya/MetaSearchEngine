package impl

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// museumFixture loads a saved live answer from testdata/. The collection
// engines share the helper.
func museumFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	if len(body) == 0 {
		t.Fatalf("fixture %s is empty", name)
	}
	return body
}

// museumResponse wraps a hand written body in the response the orchestrator
// would hand over.
func museumResponse(body []byte) *netx.Response {
	return &netx.Response{StatusCode: 200, URL: "fixture", Body: body}
}

// newMuseumEngine builds an engine through the registry, so the test also
// covers registration and the settings mapping.
func newMuseumEngine(t *testing.T, key string) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: key, Engine: key})
	if err != nil {
		t.Fatalf("engine.New(%s): %v", key, err)
	}
	return eng
}

// museumResults runs a fixture through Response and asserts the invariants
// every collection engine owes the orchestrator: enough hits, a title, an
// absolute URL and a snippet inside the display budget.
func museumResults(t *testing.T, eng engine.Engine, fixture, endpoint string) *engine.Results {
	t.Helper()
	resp := &netx.Response{
		StatusCode: 200,
		URL:        endpoint,
		Body:       museumFixture(t, fixture),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "moon", PageNo: 1})
	if err != nil {
		t.Fatalf("%s Response: %v", eng.Info().Key, err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("%s results = %d, want >= 3", eng.Info().Key, len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("%s result %d: empty title", eng.Info().Key, i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("%s result %d: url %q is not absolute", eng.Info().Key, i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("%s result %d (%s): empty snippet", eng.Info().Key, i, res.URL)
		}
		if runes := []rune(res.Content); len(runes) > museumSnippetRunes+1 { // +1 for the ellipsis
			t.Errorf("%s result %d: snippet is %d runes, want at most %d", eng.Info().Key, i, len(runes), museumSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("%s result %d: engine = %q, want %q", eng.Info().Key, i, res.Engine, eng.Info().Name)
		}
	}
	return out
}

// museumInfo asserts the shared metadata contract: one images category.
func museumInfo(t *testing.T, key, shortcut string) engine.Info {
	t.Helper()
	info := newMuseumEngine(t, key).Info()
	if info.Key != key {
		t.Errorf("%s: key = %q", key, info.Key)
	}
	if info.Shortcut != shortcut {
		t.Errorf("%s: shortcut = %q, want %q", key, info.Shortcut, shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryImages {
		t.Errorf("%s: categories = %v, want [images]", key, info.Categories)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("%s: paging = %v/%d, want true and MaxPage >= 2", key, info.Paging, info.MaxPage)
	}
	return info
}

// TestNasaInfo pins the contract entry: key, shortcut, category, paging.
func TestNasaInfo(t *testing.T) {
	museumInfo(t, "nasa", "nasa")
}

// TestNasaRequest checks the endpoint, the image-only filter and the page
// parameter.
func TestNasaRequest(t *testing.T) {
	eng := newMuseumEngine(t, "nasa")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "nebula", PageNo: 2})
	if err != nil {
		t.Fatalf("nasa: Request: %v", err)
	}
	if req == nil {
		t.Fatal("nasa: Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("nasa: method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, nasaSearchEndpoint+"?") {
		t.Fatalf("nasa: url = %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("nasa: parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":          "nebula",
		"media_type": "image",
		"page":       "2",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("nasa: %s = %q, want %q", key, got, want)
		}
	}

	// Page 1 is the default answer; the API must not be given page=1.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "nebula"})
	if err != nil {
		t.Fatalf("nasa: Request page 1: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("nasa: parse request url: %v", err)
	}
	if _, ok := u.Query()["page"]; ok {
		t.Errorf("nasa: page 1 sent page=%q", u.Query().Get("page"))
	}

	// Past MaxPage the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "nebula", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("nasa: Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("nasa: Request past MaxPage = %q, want nil", req.URL)
	}
}

// TestNasaResponse parses testdata/nasa.json, the answer to
// https://images-api.nasa.gov/search?q=nebula&media_type=image captured live on
// 2026-12-27 (200, 213124 bytes, 100 assets).
func TestNasaResponse(t *testing.T) {
	eng := newMuseumEngine(t, "nasa")
	out := museumResults(t, eng, "nasa.json", nasaSearchEndpoint+"?q=nebula&media_type=image")

	if len(out.Results) != 100 {
		t.Errorf("nasa: results = %d, want the 100 assets of the fixture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "Weighing in on the Dumbbell Nebula" {
		t.Errorf("nasa: first title = %q", first.Title)
	}
	if first.URL != "https://images.nasa.gov/details/PIA14417" {
		t.Errorf("nasa: first url = %q", first.URL)
	}
	if !strings.HasSuffix(first.ImgSrc, "PIA14417~medium.jpg") {
		t.Errorf("nasa: first img_src = %q, want the medium derivative", first.ImgSrc)
	}
	if !strings.HasSuffix(first.ThumbnailSrc, "PIA14417~thumb.jpg") {
		t.Errorf("nasa: first thumbnail_src = %q, want the thumb derivative", first.ThumbnailSrc)
	}
	if !strings.Contains(first.Content, "Dumbbell nebula") {
		t.Errorf("nasa: first content = %q, want the description", first.Content)
	}
	if first.PublishedDate == nil {
		t.Fatal("nasa: first result: PublishedDate not parsed from date_created")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2011-08-10" {
		t.Errorf("nasa: first published date = %q, want 2011-08-10", got)
	}
	if first.Metadata["center"] != "JPL" {
		t.Errorf("nasa: first metadata center = %q, want JPL", first.Metadata["center"])
	}
}

// TestNasaContentClips checks the snippet budget on a long description.
func TestNasaContentClips(t *testing.T) {
	long := strings.Repeat("nebula ", 100)
	got := nasaContent(nasaData{Description: long})
	if runes := []rune(got); len(runes) != museumSnippetRunes+1 {
		t.Fatalf("nasa: clipped content = %d runes, want %d", len(runes), museumSnippetRunes+1)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("nasa: clipped content = %q, want an ellipsis", got)
	}

	// A description-less asset still gets the centre and the date.
	got = nasaContent(nasaData{Center: "JPL", DateCreated: "2011-08-10T21:00:09Z"})
	if !strings.Contains(got, "JPL") || !strings.Contains(got, "2011-08-10") {
		t.Errorf("nasa: fallback content = %q", got)
	}
}
