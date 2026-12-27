package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
)

// TestHubbleInfo pins the contract entry.
func TestHubbleInfo(t *testing.T) {
	museumInfo(t, "hubble", "hst")
}

// TestHubbleRequest checks the endpoint and that the request carries a browser
// identity: the site answers 403 to the bare Go client.
func TestHubbleRequest(t *testing.T) {
	eng := newMuseumEngine(t, "hubble")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "nebula", PageNo: 2})
	if err != nil {
		t.Fatalf("hubble: Request: %v", err)
	}
	if req == nil {
		t.Fatal("hubble: Request returned nil for page 2")
	}
	if !strings.HasPrefix(req.URL, hubbleSearchEndpoint+"?") {
		t.Fatalf("hubble: url = %q", req.URL)
	}
	if got := req.Header.Get("User-Agent"); got != hubbleUserAgent {
		t.Errorf("hubble: user agent = %q", got)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("hubble: parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"search": "nebula",
		"page":   "2",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("hubble: %s = %q, want %q", key, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "nebula", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("hubble: Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("hubble: Request past MaxPage = %q, want nil", req.URL)
	}
}

// TestHubbleResponse parses testdata/hubble.html, the answer to
// https://esahubble.org/images/?search=nebula captured live on 2026-12-27
// (200, 54667 bytes, 50 images in the var images literal).
func TestHubbleResponse(t *testing.T) {
	eng := newMuseumEngine(t, "hubble")
	out := museumResults(t, eng, "hubble.html", hubbleSearchEndpoint+"?search=nebula")

	if len(out.Results) != 50 {
		t.Errorf("hubble: results = %d, want the 50 images of the fixture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "Tapestry of Blazing Starbirth" {
		t.Errorf("hubble: first title = %q", first.Title)
	}
	if first.URL != "https://esahubble.org/images/heic2007a/" {
		t.Errorf("hubble: first url = %q", first.URL)
	}
	// The payload links the 300 px derivative; the picture is the 1024 px one.
	if first.ThumbnailSrc != "https://cdn.esahubble.org/archives/images/thumb300y/heic2007a.jpg" {
		t.Errorf("hubble: first thumbnail_src = %q", first.ThumbnailSrc)
	}
	if first.ImgSrc != "https://cdn.esahubble.org/archives/images/screen/heic2007a.jpg" {
		t.Errorf("hubble: first img_src = %q", first.ImgSrc)
	}
	if !strings.Contains(first.Content, "ESA/Hubble") || !strings.Contains(first.Content, "17043×11710 px") {
		t.Errorf("hubble: first content = %q, want the archive and the size", first.Content)
	}
	if first.Metadata["image_id"] != "heic2007a" {
		t.Errorf("hubble: first image id = %q", first.Metadata["image_id"])
	}
}

// TestHubbleResponseRejectsEmptyPage proves the parser reports a page without
// the listing instead of returning an empty answer as success.
func TestHubbleResponseRejectsEmptyPage(t *testing.T) {
	eng := newMuseumEngine(t, "hubble")
	if _, err := eng.Response(context.Background(), museumResponse([]byte("<html><body>no results</body></html>")), &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("hubble: Response of a listing-less page returned no error")
	}
}

// TestHubbleScreenURL covers the derivative rewrite.
func TestHubbleScreenURL(t *testing.T) {
	const raw = "https://cdn.esahubble.org/archives/images/thumb300y/heic0109a.jpg"
	if got := hubbleScreenURL(raw); got != "https://cdn.esahubble.org/archives/images/screen/heic0109a.jpg" {
		t.Errorf("hubble: screen url = %q", got)
	}
	const other = "https://cdn.esahubble.org/archives/images/other/heic0109a.jpg"
	if got := hubbleScreenURL(other); got != other {
		t.Errorf("hubble: url without the thumb segment = %q, want it unchanged", got)
	}
}
