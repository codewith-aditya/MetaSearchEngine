package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
)

// TestVamInfo pins the contract entry.
func TestVamInfo(t *testing.T) {
	museumInfo(t, "vam", "vam")
}

// TestVamRequest checks the endpoint, the page and the page size.
func TestVamRequest(t *testing.T) {
	eng := newMuseumEngine(t, "vam")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "moon", PageNo: 3})
	if err != nil {
		t.Fatalf("vam: Request: %v", err)
	}
	if req == nil {
		t.Fatal("vam: Request returned nil for page 3")
	}
	if !strings.HasPrefix(req.URL, vamSearchEndpoint+"?") {
		t.Fatalf("vam: url = %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("vam: parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":         "moon",
		"page_size": "20",
		"page":      "3",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("vam: %s = %q, want %q", key, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "moon", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("vam: Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("vam: Request past MaxPage = %q, want nil", req.URL)
	}
}

// TestVamResponse parses testdata/vam.json, the answer to
// https://api.vam.ac.uk/v2/objects/search?q=moon&page_size=20 captured live on
// 2026-12-27 (200, 33473 bytes, 20 records).
func TestVamResponse(t *testing.T) {
	eng := newMuseumEngine(t, "vam")
	out := museumResults(t, eng, "vam.json", vamSearchEndpoint+"?q=moon")

	// Four of the twenty records have no published photograph (O1772888 among
	// them); they are dropped rather than shown with a hole.
	if len(out.Results) != 16 {
		t.Errorf("vam: results = %d, want the 16 photographed records of the fixture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "Full Moon # 82" {
		t.Errorf("vam: first title = %q", first.Title)
	}
	if first.URL != "https://collections.vam.ac.uk/item/O106023/" {
		t.Errorf("vam: first url = %q", first.URL)
	}
	if first.ImgSrc != "https://framemark.vam.ac.uk/collections/2007BM3146/full/!800,800/0/default.jpg" {
		t.Errorf("vam: first img_src = %q", first.ImgSrc)
	}
	if first.ThumbnailSrc != "https://framemark.vam.ac.uk/collections/2007BM3146/full/!100,100/0/default.jpg" {
		t.Errorf("vam: first thumbnail_src = %q", first.ThumbnailSrc)
	}
	if !strings.Contains(first.Content, "Cernan, Eugene") {
		t.Errorf("vam: first content = %q, want the maker", first.Content)
	}
	if first.Metadata["accession_number"] != "E.3713-2004" {
		t.Errorf("vam: first accession = %q", first.Metadata["accession_number"])
	}

	for _, res := range out.Results {
		if res.URL == "https://collections.vam.ac.uk/item/O1772888/" {
			t.Errorf("vam: imageless record O1772888 was kept: %q", res.Title)
		}
	}
}

// TestVamPictureURL covers the IIIF rewrite.
func TestVamPictureURL(t *testing.T) {
	if got := vamPictureURL("https://framemark.vam.ac.uk/collections/2007BM3146"); got != "https://framemark.vam.ac.uk/collections/2007BM3146/"+vamPicturePath {
		t.Errorf("vam: picture url without a trailing slash = %q", got)
	}
	if got := vamPictureURL("collections/2007BM3146/"); got != "" {
		t.Errorf("vam: picture url of a relative base = %q, want empty", got)
	}
}
