package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
)

// TestWellcomeInfo pins the contract entry.
func TestWellcomeInfo(t *testing.T) {
	museumInfo(t, "wellcome", "wcol")
}

// TestWellcomeRequest checks the endpoint and the page window.
func TestWellcomeRequest(t *testing.T) {
	eng := newMuseumEngine(t, "wellcome")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "moon", PageNo: 2})
	if err != nil {
		t.Fatalf("wellcome: Request: %v", err)
	}
	if req == nil {
		t.Fatal("wellcome: Request returned nil for page 2")
	}
	if !strings.HasPrefix(req.URL, wellcomeImagesEndpoint+"?") {
		t.Fatalf("wellcome: url = %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("wellcome: parse request url: %v", err)
	}
	for key, want := range map[string]string{
		// The catalogue names the free text field "query", not "q".
		"query":    "moon",
		"pageSize": "20",
		"page":     "2",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("wellcome: %s = %q, want %q", key, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "moon", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("wellcome: Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("wellcome: Request past MaxPage = %q, want nil", req.URL)
	}
}

// TestWellcomeResponse parses testdata/wellcome.json, the answer to
// https://api.wellcomecollection.org/catalogue/v2/images?query=moon&pageSize=20
// captured live on 2026-12-27 (200, 27260 bytes, 20 images).
func TestWellcomeResponse(t *testing.T) {
	eng := newMuseumEngine(t, "wellcome")
	out := museumResults(t, eng, "wellcome.json", wellcomeImagesEndpoint+"?query=moon")

	if len(out.Results) != 20 {
		t.Errorf("wellcome: results = %d, want the 20 images of the fixture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "Aurelia aurita the moon Jellyfish" {
		t.Errorf("wellcome: first title = %q", first.Title)
	}
	// The page is addressed by the work the image belongs to plus the image id.
	if first.URL != "https://wellcomecollection.org/works/zv3drmps/images?id=nwqpxugw" {
		t.Errorf("wellcome: first url = %q", first.URL)
	}
	if first.ImgSrc != "https://iiif.wellcomecollection.org/image/B0008032/full/1200,/0/default.jpg" {
		t.Errorf("wellcome: first img_src = %q", first.ImgSrc)
	}
	if first.ThumbnailSrc != "https://iiif.wellcomecollection.org/image/B0008032/full/300,/0/default.jpg" {
		t.Errorf("wellcome: first thumbnail_src = %q", first.ThumbnailSrc)
	}
	if !strings.Contains(first.Content, "Attribution-NonCommercial") {
		t.Errorf("wellcome: first content = %q, want the licence", first.Content)
	}
	if first.Metadata["image_id"] != "nwqpxugw" {
		t.Errorf("wellcome: first image id = %q", first.Metadata["image_id"])
	}
}

// TestWellcomeIIIFURL covers the service-URL rewrite and its refusals.
func TestWellcomeIIIFURL(t *testing.T) {
	if got := wellcomeIIIFBase("https://iiif.wellcomecollection.org/image/V0024724/info.json"); got != "https://iiif.wellcomecollection.org/image/V0024724" {
		t.Errorf("wellcome: iiif base = %q", got)
	}
	if got := wellcomeIIIFURL("", "300,"); got != "" {
		t.Errorf("wellcome: iiif url of an empty base = %q, want empty", got)
	}
	if got := wellcomeIIIFBase("file:///etc/passwd"); got != "" {
		t.Errorf("wellcome: iiif base of a non-http url = %q, want empty", got)
	}
	if got := wellcomeIIIFURL("https://iiif.wellcomecollection.org/image/V0024724", wellcomeThumbnailSize); got != "https://iiif.wellcomecollection.org/image/V0024724/full/300,/0/default.jpg" {
		t.Errorf("wellcome: iiif url = %q", got)
	}
}

// TestWellcomeSkipsWorkless checks that an image without its parent work is
// dropped: there would be no page to link to.
func TestWellcomeSkipsWorkless(t *testing.T) {
	body := []byte(`{"results":[{"id":"abc","source":{"id":"","title":"x"},"thumbnail":{"url":"https://iiif.wellcomecollection.org/image/X/info.json"}}]}`)
	eng := newMuseumEngine(t, "wellcome")
	out, err := eng.Response(context.Background(), museumResponse(body), &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("wellcome: Response: %v", err)
	}
	if len(out.Results) != 0 {
		t.Fatalf("wellcome: results = %d, want 0", len(out.Results))
	}
}
