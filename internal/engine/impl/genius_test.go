package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// testGenius builds the engine directly, so the test asserts against the same
// defaults the registry factory hands out.
func testGenius() *genius {
	return newGeniusEngine(config.EngineConfig{Name: "genius", Engine: "genius"})
}

// TestGeniusRegistration proves init() registered the key.
func TestGeniusRegistration(t *testing.T) {
	eng, err := engine.New(config.EngineConfig{Name: "genius", Engine: "genius"})
	if err != nil {
		t.Fatalf("genius: engine.New: %v", err)
	}
	if got := eng.Info().Key; got != "genius" {
		t.Fatalf("genius: registered key = %q", got)
	}
}

// TestGeniusInfo pins the contract entry: key, shortcut, category, no paging.
func TestGeniusInfo(t *testing.T) {
	info := testGenius().Info()
	if info.Key != "genius" || info.Shortcut != "gen" {
		t.Fatalf("genius: key/shortcut = %q/%q", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryMusic {
		t.Fatalf("genius: categories = %v, want [music]", info.Categories)
	}
	if info.Paging {
		t.Fatalf("genius: paging = %v, want false", info.Paging)
	}
}

// TestGeniusRequest checks q/per_page and that pageno never reaches the
// endpoint, which has no page parameter.
func TestGeniusRequest(t *testing.T) {
	eng := testGenius()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "aphex twin", PageNo: 3})
	if err != nil {
		t.Fatalf("genius: Request: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://genius.com/api/search/multi?") {
		t.Fatalf("genius: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("genius: parse request URL: %v", err)
	}
	if got := u.Query().Get("q"); got != "aphex twin" {
		t.Errorf("genius: q = %q", got)
	}
	if got := u.Query().Get("per_page"); got != "5" {
		t.Errorf("genius: per_page = %q, want 5", got)
	}
	if len(u.Query()) != 2 {
		t.Errorf("genius: sent %v, want q and per_page only", u.Query())
	}
}

// TestGeniusResponse parses testdata/genius.json, a live capture of
// https://genius.com/api/search/multi?per_page=5&q=aphex+twin taken on
// 2026-12-27 with a browser user agent (200, 44839 bytes, 5 songs among the
// seven sections). The body is stored verbatim.
func TestGeniusResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/genius.json")
	if err != nil {
		t.Fatalf("genius: read fixture: %v", err)
	}

	eng := testGenius()
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://genius.com/api/search/multi?per_page=5&q=aphex+twin",
	}, &models.SearchQuery{Query: "aphex twin"})
	if err != nil {
		t.Fatalf("genius: Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("genius: got %d results, want >= 3", len(res.Results))
	}

	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("genius: result %d has an empty title", i)
		}
		if !strings.HasPrefix(r.URL, "https://genius.com/") {
			t.Errorf("genius: result %d URL %q is not a song page", i, r.URL)
		}
		if r.Content == "" {
			t.Errorf("genius: result %d has an empty snippet", i)
		}
		if n := utf8.RuneCountInString(r.Content); n > geniusSnippetChars {
			t.Errorf("genius: result %d snippet is %d runes, cap is %d", i, n, geniusSnippetChars)
		}
		if !strings.HasPrefix(r.ThumbnailSrc, "https://images.genius.com/") {
			t.Errorf("genius: result %d thumbnail = %q", i, r.ThumbnailSrc)
		}
		if !strings.HasPrefix(r.ImgSrc, "https://images.genius.com/") {
			t.Errorf("genius: result %d image = %q", i, r.ImgSrc)
		}
		if r.Engine != "genius" {
			t.Errorf("genius: result %d engine = %q", i, r.Engine)
		}
		if r.Metadata["artist"] == "" {
			t.Errorf("genius: result %d metadata = %v, want an artist", i, r.Metadata)
		}
		// Only the song section is read: an album or artist hit in the result
		// list would carry a /artists/ or /albums/ path.
		if strings.Contains(r.URL, "/artists/") || strings.Contains(r.URL, "/albums/") {
			t.Errorf("genius: result %d is not a song: %q", i, r.URL)
		}
	}

	first := res.Results[0]
	if first.Title != "Avril 14th" || first.Metadata["artist"] != "Aphex Twin" {
		t.Errorf("genius: first result = %q / %v", first.Title, first.Metadata)
	}
	if first.PublishedDate == nil || first.PublishedDate.Format("2006-01-02") != "2001-10-22" {
		t.Errorf("genius: first date = %v, want 2001-10-22", first.PublishedDate)
	}
	if !strings.Contains(first.Content, "Aphex Twin") || !strings.Contains(first.Content, "October 22, 2001") {
		t.Errorf("genius: first snippet = %q", first.Content)
	}
	// The thumbnail is the 300px art, the image the 1000px one.
	if !strings.Contains(first.ThumbnailSrc, "300x300") || !strings.Contains(first.ImgSrc, "1000x1000") {
		t.Errorf("genius: first art = %q / %q", first.ThumbnailSrc, first.ImgSrc)
	}
}

// TestGeniusSkipsOtherSections proves the envelope's non-song sections are
// ignored: the same fixture with its song block emptied must yield nothing.
func TestGeniusSkipsOtherSections(t *testing.T) {
	body := []byte(`{"response":{"sections":[
	  {"type":"album","hits":[{"type":"album","result":{"_type":"album","title":"Selected Ambient Works","url":"https://genius.com/albums/Aphex-twin/Selected-ambient-works"}}]},
	  {"type":"artist","hits":[{"type":"artist","result":{"_type":"artist","title":"Aphex Twin","url":"https://genius.com/artists/Aphex-twin"}}]},
	  {"type":"song","hits":[]}
	]}}`)

	eng := testGenius()
	res, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body},
		&models.SearchQuery{Query: "aphex twin"})
	if err != nil {
		t.Fatalf("genius: Response: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("genius: got %d results from non-song sections", len(res.Results))
	}
}

// TestGeniusDate covers the two date sources: the machine readable components
// and, when they are missing, the display string.
func TestGeniusDate(t *testing.T) {
	var withComponents geniusEntry
	withComponents.ReleaseDateComponents.Year = 2016
	withComponents.ReleaseDateComponents.Month = 5
	withComponents.ReleaseDateComponents.Day = 9
	withComponents.ReleaseDateForDisplay = "an unrelated string"
	if got := geniusDate(withComponents); got == nil || got.Format("2006-01-02") != "2016-05-09" {
		t.Errorf("genius: components date = %v", got)
	}

	var displayOnly geniusEntry
	displayOnly.ReleaseDateForDisplay = "October 22, 2001"
	if got := geniusDate(displayOnly); got == nil || got.Format("2006-01-02") != "2001-10-22" {
		t.Errorf("genius: display date = %v", got)
	}

	if got := geniusDate(geniusEntry{}); got != nil {
		t.Errorf("genius: dateless entry = %v, want nil", got)
	}
}

// TestGeniusEmptyAndBroken covers the two non-answers and the snippet fallback.
func TestGeniusEmptyAndBroken(t *testing.T) {
	eng := testGenius()

	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"response":{"sections":[{"type":"song","hits":[]}]}}`),
	}, &models.SearchQuery{Query: "zzzz"})
	if err != nil {
		t.Fatalf("genius: Response on empty answer: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("genius: empty answer produced %d results", len(res.Results))
	}

	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<html>not json</html>`),
	}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("genius: a non-JSON body was not reported as an error")
	}

	var bare geniusEntry
	if got := geniusContent("", bare); got != "Genius song" {
		t.Errorf("genius: dateless bare song snippet = %q", got)
	}
	if got := geniusContent("", geniusEntry{ArtistNames: strings.Repeat("a", geniusSnippetChars*2)}); utf8.RuneCountInString(got) > geniusSnippetChars {
		t.Errorf("genius: long snippet is %d runes, cap is %d", utf8.RuneCountInString(got), geniusSnippetChars)
	}
}

// TestGeniusLive queries the real API. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and deterministic.
func TestGeniusLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live Genius API")
	}
	eng := testGenius()
	q := &models.SearchQuery{Query: "aphex twin", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("genius: Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("genius: live GET %s: %v", req.URL, err)
	}
	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("genius: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("genius: live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("genius: live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("genius live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
