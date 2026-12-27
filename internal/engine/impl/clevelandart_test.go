package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
)

// TestClevelandArtInfo pins the contract entry.
func TestClevelandArtInfo(t *testing.T) {
	museumInfo(t, "clevelandart", "cle")
}

// TestClevelandArtRequest checks the endpoint, the page window and the
// image-only filter.
func TestClevelandArtRequest(t *testing.T) {
	eng := newMuseumEngine(t, "clevelandart")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "moon", PageNo: 1})
	if err != nil {
		t.Fatalf("clevelandart: Request: %v", err)
	}
	if req == nil {
		t.Fatal("clevelandart: Request returned nil for page 1")
	}
	if !strings.HasPrefix(req.URL, clevelandSearchEndpoint+"?") {
		t.Fatalf("clevelandart: url = %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("clevelandart: parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":         "moon",
		"limit":     "20",
		"skip":      "0",
		"has_image": "1",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("clevelandart: %s = %q, want %q", key, got, want)
		}
	}

	// The API pages with an offset, not with an index.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "moon", PageNo: 3})
	if err != nil {
		t.Fatalf("clevelandart: Request page 3: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("clevelandart: parse request url: %v", err)
	}
	if got := u.Query().Get("skip"); got != "40" {
		t.Errorf("clevelandart: skip = %q on page 3, want 40", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "moon", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("clevelandart: Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("clevelandart: Request past MaxPage = %q, want nil", req.URL)
	}
}

// TestClevelandArtResponse parses testdata/clevelandart.json, the answer to
// https://openaccess-api.clevelandart.org/api/artworks/?q=moon&limit=20&has_image=1
// captured live on 2026-12-27 (200, 167144 bytes, 20 works).
func TestClevelandArtResponse(t *testing.T) {
	eng := newMuseumEngine(t, "clevelandart")
	out := museumResults(t, eng, "clevelandart.json", clevelandSearchEndpoint+"?q=moon")

	if len(out.Results) != 20 {
		t.Errorf("clevelandart: results = %d, want the 20 works of the fixture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "The Moon-Viewing Promontory, from One Hundred Views of Famous Places in Edo" {
		t.Errorf("clevelandart: first title = %q", first.Title)
	}
	if first.URL != "https://clevelandart.org/art/1985.320" {
		t.Errorf("clevelandart: first url = %q", first.URL)
	}
	// print is the large derivative (2317 px), web the 613 px one.
	if !strings.HasSuffix(first.ImgSrc, "1985.320_print.jpg") {
		t.Errorf("clevelandart: first img_src = %q, want the print derivative", first.ImgSrc)
	}
	if !strings.HasSuffix(first.ThumbnailSrc, "1985.320_web.jpg") {
		t.Errorf("clevelandart: first thumbnail_src = %q, want the web derivative", first.ThumbnailSrc)
	}
	if !strings.Contains(first.Content, "Utagawa Hiroshige") {
		t.Errorf("clevelandart: first content = %q, want the maker", first.Content)
	}
	if first.Metadata["license"] != "CC0" {
		t.Errorf("clevelandart: first license = %q, want CC0", first.Metadata["license"])
	}
	if first.Metadata["accession_number"] != "1985.320" {
		t.Errorf("clevelandart: first accession = %q", first.Metadata["accession_number"])
	}
}

// TestClevelandArtSkipsUntitled checks that a record without a title is
// dropped instead of being shown as an empty hit.
func TestClevelandArtSkipsUntitled(t *testing.T) {
	body := []byte(`{"data":[{"id":1,"title":"","url":"https://clevelandart.org/art/1","images":{"web":{"url":"https://cdn/1.jpg"}}}]}`)
	eng := newMuseumEngine(t, "clevelandart")
	resp := museumResponse(body)
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("clevelandart: Response: %v", err)
	}
	if len(out.Results) != 0 {
		t.Fatalf("clevelandart: results = %d, want 0", len(out.Results))
	}
}
