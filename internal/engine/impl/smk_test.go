package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
)

// TestSmkInfo pins the contract entry.
func TestSmkInfo(t *testing.T) {
	museumInfo(t, "smk", "smk")
}

// TestSmkRequest checks the endpoint, the offset window and the image filter.
func TestSmkRequest(t *testing.T) {
	eng := newMuseumEngine(t, "smk")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "moon", PageNo: 3})
	if err != nil {
		t.Fatalf("smk: Request: %v", err)
	}
	if req == nil {
		t.Fatal("smk: Request returned nil for page 3")
	}
	if !strings.HasPrefix(req.URL, smkSearchEndpoint+"?") {
		t.Fatalf("smk: url = %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("smk: parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"keys": "moon",
		// The API pages with an offset of rows, not with an index.
		"offset":  "40",
		"rows":    "20",
		"filters": "[has_image:true]",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("smk: %s = %q, want %q", key, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "moon", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("smk: Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("smk: Request past MaxPage = %q, want nil", req.URL)
	}
}

// TestSmkResponse parses testdata/smk.json, the answer to
// https://api.smk.dk/api/v1/art/search/?keys=moon&offset=0&rows=20&filters=[has_image:true]
// captured live on 2026-12-27 (200, 58017 bytes, 10 works with photographs).
func TestSmkResponse(t *testing.T) {
	eng := newMuseumEngine(t, "smk")
	out := museumResults(t, eng, "smk.json", smkSearchEndpoint+"?keys=moon")

	if len(out.Results) != 10 {
		t.Errorf("smk: results = %d, want the 10 photographed works of the fixture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "Moon" {
		t.Errorf("smk: first title = %q", first.Title)
	}
	if first.URL != "https://open.smk.dk/artwork/image/KMS8671" {
		t.Errorf("smk: first url = %q", first.URL)
	}
	if !strings.Contains(first.ImgSrc, "/full/!1024,/") {
		t.Errorf("smk: first img_src = %q, want the payload thumbnail", first.ImgSrc)
	}
	if !strings.HasPrefix(first.ThumbnailSrc, "https://iip-thumb.smk.dk/") || !strings.Contains(first.ThumbnailSrc, "/full/!400,/") {
		t.Errorf("smk: first thumbnail_src = %q, want the 400 px derivative", first.ThumbnailSrc)
	}
	// The payload is UTF-8 Danish; the snippet must survive the decode.
	if !strings.Contains(first.Content, "FOS") || !strings.Contains(first.Content, "2011") || !strings.Contains(first.Content, "Relief") {
		t.Errorf("smk: first content = %q, want maker, period and object name", first.Content)
	}
	if first.Metadata["object_number"] != "KMS8671" {
		t.Errorf("smk: first object number = %q", first.Metadata["object_number"])
	}
}

// TestSmkThumbnailURL covers the IIIF rewrite and its pass-through.
func TestSmkThumbnailURL(t *testing.T) {
	const raw = "https://iip-thumb.smk.dk/iiif/jp2/x.jp2/full/!1024,/0/default.jpg"
	if got := smkThumbnailURL(raw); got != "https://iip-thumb.smk.dk/iiif/jp2/x.jp2/full/!400,/0/default.jpg" {
		t.Errorf("smk: thumbnail url = %q", got)
	}
	const other = "https://api.smk.dk/api/v1/download/abc/KMS8671.jpg"
	if got := smkThumbnailURL(other); got != other {
		t.Errorf("smk: thumbnail url without the IIIF segment = %q, want it unchanged", got)
	}
	if got := smkThumbnailURL("/relative/thumb.jpg"); got != "" {
		t.Errorf("smk: thumbnail url of a relative path = %q, want empty", got)
	}
}

// TestSmkPageURLFallsBack checks the derived museum page.
func TestSmkPageURLFallsBack(t *testing.T) {
	if got := smkPageURL(smkItem{}, "KMS8671"); got != "https://open.smk.dk/artwork/image/KMS8671" {
		t.Errorf("smk: derived page = %q", got)
	}
	if got := smkPageURL(smkItem{FrontendURL: "https://open.smk.dk/artwork/image/KKS1"}, "KKS1"); got != "https://open.smk.dk/artwork/image/KKS1" {
		t.Errorf("smk: payload page = %q", got)
	}
}
