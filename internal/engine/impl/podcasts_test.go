package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

func TestPodcastsInfo(t *testing.T) {
	info := batchBEngine(t, "podcasts").Info()
	if info.Key != "podcasts" || info.Shortcut != "pod" {
		t.Fatalf("key/shortcut = %q/%q, want podcasts/pod", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryMusic {
		t.Fatalf("categories = %v, want [music]", info.Categories)
	}
	if !info.Paging || info.MaxPage != 10 {
		t.Fatalf("paging/max_page = %v/%d, want true/10", info.Paging, info.MaxPage)
	}
}

func TestPodcastsRequest(t *testing.T) {
	eng := batchBEngine(t, "podcasts")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: 3})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 3")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, podcastsSearchURL+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, podcastsSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"term":   "json parser",
		"media":  "podcast",
		"limit":  "20",
		"offset": "40", // page 3 starts at the 41st show
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if _, ok := u.Query()["entity"]; ok {
		t.Errorf("url %q carries entity, want media=podcast alone", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json parser"})
	if err != nil {
		t.Fatalf("Request page 1: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("offset"); got != "0" {
		t.Errorf("offset = %q on page 1, want 0", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

// TestPodcastsResponse parses testdata/podcasts.json, a live capture of
// https://itunes.apple.com/search?term=json+parser&media=podcast&limit=20 taken
// on 2026-12-26 (HTTP 200, 32227 bytes, 20 shows).
func TestPodcastsResponse(t *testing.T) {
	eng := batchBEngine(t, "podcasts")
	out := batchBResults(t, eng, "podcasts.json", podcastsSearchURL+"?term=json+parser&media=podcast&limit=20&offset=0", "json parser")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 shows of the capture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "The Real Python Podcast" {
		t.Errorf("first title = %q, want The Real Python Podcast", first.Title)
	}
	if first.URL != "https://podcasts.apple.com/us/podcast/the-real-python-podcast/id1501905538?uo=4" {
		t.Errorf("first url = %q", first.URL)
	}
	for _, want := range []string{"Real Python", "Technology", "324 episodes"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want %q", first.Content, want)
		}
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from releaseDate")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-12-18" {
		t.Errorf("first published date = %q, want 2026-12-18", got)
	}
	if got := first.Metadata["publisher"]; got != "Real Python" {
		t.Errorf("first publisher = %q, want Real Python", got)
	}
	if got := first.Metadata["episodes"]; got != "324" {
		t.Errorf("first episodes = %q, want 324", got)
	}
	if got := first.Metadata["feed"]; got != "https://realpython.com/podcasts/rpp/feed" {
		t.Errorf("first feed = %q", got)
	}
	if got := first.Metadata["genre"]; got != "Technology" {
		t.Errorf("first genre = %q, want Technology", got)
	}
	if !strings.Contains(first.ThumbnailSrc, "/600x600bb.jpg") {
		t.Errorf("first thumbnail = %q, want the 600px artwork", first.ThumbnailSrc)
	}
	if first.ImgSrc != first.ThumbnailSrc {
		t.Errorf("first image = %q, want the thumbnail %q", first.ImgSrc, first.ThumbnailSrc)
	}

	// Every show of the capture carries a publisher and a country.
	for i, res := range out.Results {
		if res.Metadata["publisher"] == "" {
			t.Errorf("result %d (%s): no publisher", i, res.Title)
		}
		if res.Metadata["country"] != "USA" {
			t.Errorf("result %d (%s): country = %q, want USA", i, res.Title, res.Metadata["country"])
		}
	}
}

// TestPodcastsResponseFallbacks covers the shapes the capture does not contain:
// a payload that only fills trackName, one that only fills artistName, one with
// no view URL (dropped) and a malformed body.
func TestPodcastsResponseFallbacks(t *testing.T) {
	eng := batchBEngine(t, "podcasts")
	body := []byte(`{
	  "resultCount": 3,
	  "results": [
	    {"collectionName": "", "trackName": "Show from trackName", "artistName": "Pub", "collectionViewUrl": "https://podcasts.apple.com/us/podcast/a/id1", "genres": ["Technology", "Podcasts"]},
	    {"artistName": "Only Artist", "trackViewUrl": "https://podcasts.apple.com/us/podcast/b/id2", "trackCount": 2},
	    {"collectionName": "No link", "artistName": "Pub"}
	  ]
	}`)

	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: podcastsSearchURL, Body: body}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("results = %d, want 2 (the entry without a URL is dropped)", len(out.Results))
	}
	if got := out.Results[0].Title; got != "Show from trackName" {
		t.Errorf("first title = %q, want the trackName fallback", got)
	}
	// primaryGenreName is empty, so the generic "Podcasts" bucket is skipped.
	if got := out.Results[0].Content; got != "Pub · Technology" {
		t.Errorf("first content = %q, want %q", got, "Pub · Technology")
	}
	if got := out.Results[1].Title; got != "Only Artist" {
		t.Errorf("second title = %q, want the artistName fallback", got)
	}
	if got := out.Results[1].Content; got != "Only Artist · 2 episodes" {
		t.Errorf("second content = %q, want %q", got, "Only Artist · 2 episodes")
	}

	if _, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: []byte(`not json`)}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("Response accepted a non JSON body, want an error")
	}
}
