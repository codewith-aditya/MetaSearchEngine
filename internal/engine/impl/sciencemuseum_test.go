package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
)

// TestScienceMuseumInfo pins the contract entry.
func TestScienceMuseumInfo(t *testing.T) {
	museumInfo(t, "sciencemuseum", "smg")
}

// TestScienceMuseumRequest checks the endpoint, the bracket page parameter and
// the browser identity the CloudFront front end requires.
func TestScienceMuseumRequest(t *testing.T) {
	eng := newMuseumEngine(t, "sciencemuseum")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "moon", PageNo: 2})
	if err != nil {
		t.Fatalf("sciencemuseum: Request: %v", err)
	}
	if req == nil {
		t.Fatal("sciencemuseum: Request returned nil for page 2")
	}
	if !strings.HasPrefix(req.URL, smgSearchEndpoint+"?") {
		t.Fatalf("sciencemuseum: url = %q", req.URL)
	}
	if got := req.Header.Get("User-Agent"); got != smgUserAgent {
		t.Errorf("sciencemuseum: user agent = %q", got)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("sciencemuseum: parse request url: %v", err)
	}
	if got := u.Query().Get("q"); got != "moon" {
		t.Errorf("sciencemuseum: q = %q", got)
	}
	// The site paginates with page[number], as its own pagination links show.
	if got := u.Query().Get("page[number]"); got != "2" {
		t.Errorf("sciencemuseum: page[number] = %q, want 2", got)
	}

	// Page 1 must not send the pagination parameter.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "moon"})
	if err != nil {
		t.Fatalf("sciencemuseum: Request page 1: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("sciencemuseum: parse request url: %v", err)
	}
	if _, ok := u.Query()["page[number]"]; ok {
		t.Errorf("sciencemuseum: page 1 sent page[number]=%q", u.Query().Get("page[number]"))
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "moon", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("sciencemuseum: Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("sciencemuseum: Request past MaxPage = %q, want nil", req.URL)
	}
}

// TestScienceMuseumResponse parses testdata/sciencemuseum.html, the answer to
// https://collection.sciencemuseumgroup.org.uk/search?q=moon captured live on
// 2026-12-27 with a browser user agent (200, 98018 bytes, 47 object cards plus
// three resultcard--people biographies the parser skips).
func TestScienceMuseumResponse(t *testing.T) {
	eng := newMuseumEngine(t, "sciencemuseum")
	out := museumResults(t, eng, "sciencemuseum.html", smgSearchEndpoint+"?q=moon")

	if len(out.Results) != 47 {
		t.Errorf("sciencemuseum: results = %d, want the 47 object cards of the fixture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "Moon rock" {
		t.Errorf("sciencemuseum: first title = %q", first.Title)
	}
	if first.URL != "https://collection.sciencemuseumgroup.org.uk/objects/co8236958/moon-rock" {
		t.Errorf("sciencemuseum: first url = %q", first.URL)
	}
	if !strings.HasPrefix(first.ImgSrc, "https://coimages.sciencemuseumgroup.org.uk/") {
		t.Errorf("sciencemuseum: first img_src = %q", first.ImgSrc)
	}
	// The card prints no metadata line for this object, so the label stands in
	// for the snippet.
	if first.Content != "Science Museum Group collection" {
		t.Errorf("sciencemuseum: first content = %q", first.Content)
	}

	// The next card prints its date; the snippet must be the card's own text.
	second := out.Results[1]
	if second.Title != "Moon globe by John Russell, England, 1797" {
		t.Errorf("sciencemuseum: second title = %q", second.Title)
	}
	if second.Content != "1797" {
		t.Errorf("sciencemuseum: second content = %q, want the date line", second.Content)
	}
}

// TestScienceMuseumResponseRejectsEmptyPage proves a page without cards is an
// error, not a silent empty answer: that is what a 429 body looks like.
func TestScienceMuseumResponseRejectsEmptyPage(t *testing.T) {
	eng := newMuseumEngine(t, "sciencemuseum")
	if _, err := eng.Response(context.Background(), museumResponse([]byte("Too Many Requests")), &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("sciencemuseum: Response of a card-less page returned no error")
	}
}
