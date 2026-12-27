// SPDX-License-Identifier: AGPL-3.0-or-later

package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// youtubeAPIFixtureEndpoint is the call the saved payload documents:
// https://www.googleapis.com/youtube/v3/search?part=snippet&q=golang+context&maxResults=20&key=DEMO.
//
// The fixture is **synthetic**: it is written from the response shape the
// YouTube Data API v3 documents (items[] with id.videoId, snippet.title,
// snippet.description, snippet.publishedAt, snippet.thumbnails and
// snippet.channelTitle, wrapped in pageInfo). The endpoint is reachable from the
// development host, but a keyless call is answered with HTTP 403 and an error
// envelope, so no result list could be captured. The payload keeps the three
// shapes the parser must survive: a channel item without a videoId (dropped), a
// hit with only a small thumbnail set, and a live broadcast.
const youtubeAPIFixtureEndpoint = "https://www.googleapis.com/youtube/v3/search?part=snippet&q=golang+context&maxResults=20"

func youtubeAPITestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:   "youtube_api",
		Engine: "youtube_api",
		Extra:  map[string]any{"api_key": "test-youtube-key"},
	})
	if err != nil {
		t.Fatalf("engine.New(youtube_api): %v", err)
	}
	return eng
}

// TestYouTubeAPIMissingKey proves the key is read from the settings entry and
// that its absence is a clear error.
func TestYouTubeAPIMissingKey(t *testing.T) {
	_, err := engine.New(config.EngineConfig{Name: "youtube_api", Engine: "youtube_api"})
	if err == nil {
		t.Fatal("engine.New(youtube_api) without api_key succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "api_key") {
		t.Fatalf("error = %v, want it to name the missing api_key option", err)
	}
}

func TestYouTubeAPIRequest(t *testing.T) {
	eng := youtubeAPITestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{
		Query:    "  golang   context ",
		PageNo:   1,
		Language: "de-DE",
	})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request URL %q: %v", req.URL, err)
	}
	if got, want := parsed.Host, "www.googleapis.com"; got != want {
		t.Errorf("host = %q, want %q", got, want)
	}
	if got, want := parsed.Path, "/youtube/v3/search"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	params := parsed.Query()
	for key, want := range map[string]string{
		"part":              "snippet",
		"q":                 "golang context",
		"maxResults":        "20",
		"type":              "video",
		"key":               "test-youtube-key",
		"relevanceLanguage": "de",
	} {
		if got := params.Get(key); got != want {
			t.Errorf("query param %s = %q, want %q", key, got, want)
		}
	}
}

// TestYouTubeAPIResponse parses the synthetic payload: the channel item is
// dropped, the thumbnail falls back from high to medium to default, and a live
// broadcast is flagged in the metadata.
func TestYouTubeAPIResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/youtube_api.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/youtube_api.json is empty")
	}

	eng := youtubeAPITestEngine(t)
	res, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body},
		&models.SearchQuery{Query: "golang context"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) != 3 {
		t.Fatalf("got %d results, want the 3 videos of the payload", len(res.Results))
	}
	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("result %d has no title: %+v", i, r)
		}
		if !strings.HasPrefix(r.URL, "http") {
			t.Errorf("result %d URL = %q, want an absolute http URL", i, r.URL)
		}
		if got := len([]rune(r.Content)); got > youtubeAPISnippet {
			t.Errorf("result %d content = %d runes, want at most %d", i, got, youtubeAPISnippet)
		}
	}

	first := res.Results[0]
	if got, want := first.URL, "https://www.youtube.com/watch?v=C8L0Pnyy2Ro"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.ThumbnailSrc, "https://i.ytimg.com/vi/C8L0Pnyy2Ro/hqdefault.jpg"; got != want {
		t.Errorf("first thumbnail = %q, want %q", got, want)
	}
	if got, want := first.IFrameSrc, "https://www.youtube-nocookie.com/embed/C8L0Pnyy2Ro"; got != want {
		t.Errorf("first iframe = %q, want %q", got, want)
	}
	if got, want := first.Metadata["channel"], "Gopher Academy"; got != want {
		t.Errorf("first channel = %q, want %q", got, want)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result has no published date")
	}
	if first.Content == "" {
		t.Error("first result has no content, want the description")
	}

	// The channel item was dropped, so the live video is the third result and
	// keeps only its default thumbnail.
	live := res.Results[2]
	if got, want := live.URL, "https://www.youtube.com/watch?v=Qk8ho1L5WRE"; got != want {
		t.Errorf("live URL = %q, want %q", got, want)
	}
	if got, want := live.ThumbnailSrc, "https://i.ytimg.com/vi/Qk8ho1L5WRE/default.jpg"; got != want {
		t.Errorf("live thumbnail = %q, want the default size %q", got, want)
	}
	if got, want := live.Metadata["live"], "live"; got != want {
		t.Errorf("live flag = %q, want %q", got, want)
	}
}

// TestYouTubeAPIErrorResponse proves the Google error envelope becomes an
// engine error that carries the API's reason.
func TestYouTubeAPIErrorResponse(t *testing.T) {
	eng := youtubeAPITestEngine(t)
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 403,
		Body: []byte(`{"error":{"code":403,"message":"The request cannot be completed because you have exceeded your quota.",` +
			`"errors":[{"message":"quota","domain":"youtube.quota","reason":"quotaExceeded"}]}}`),
	}, &models.SearchQuery{Query: "golang"})
	if err == nil {
		t.Fatal("an error envelope was not reported as an error")
	}
	if !strings.Contains(err.Error(), "quotaExceeded") {
		t.Errorf("error = %v, want the API reason", err)
	}
}

// TestYouTubeAPIEmptyAnswer proves a search without hits is an empty result set.
func TestYouTubeAPIEmptyAnswer(t *testing.T) {
	eng := youtubeAPITestEngine(t)
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"kind":"youtube#searchListResponse","items":[],"pageInfo":{"totalResults":0,"resultsPerPage":20}}`),
	}, &models.SearchQuery{Query: "zzqqxx"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("got %d results, want none", len(res.Results))
	}
}

// TestYouTubeAPIRequestPageTwo proves the engine skips paging it cannot honour.
func TestYouTubeAPIRequestPageTwo(t *testing.T) {
	eng := youtubeAPITestEngine(t)
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req != nil {
		t.Fatalf("Request returned %q for page 2, want nil", req.URL)
	}
}

// TestYouTubeAPISnippetCap proves the 300 rune budget, ellipsis included.
func TestYouTubeAPISnippetCap(t *testing.T) {
	clipped := youtubeAPIClip(strings.Repeat("é", 400), youtubeAPISnippet)
	if got := len([]rune(clipped)); got != youtubeAPISnippet {
		t.Errorf("clipped content = %d runes, want %d", got, youtubeAPISnippet)
	}
}

// TestYouTubeAPILive queries the Data API with a real key. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 and YOUTUBE_API_KEY are set.
func TestYouTubeAPILive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 and YOUTUBE_API_KEY to query the live YouTube Data API")
	}
	key := strings.TrimSpace(os.Getenv("YOUTUBE_API_KEY"))
	if key == "" {
		t.Skip("set YOUTUBE_API_KEY to query the live YouTube Data API")
	}
	eng, err := engine.New(config.EngineConfig{
		Name:   "youtube_api",
		Engine: "youtube_api",
		Extra:  map[string]any{"api_key": key},
	})
	if err != nil {
		t.Fatalf("engine.New(youtube_api): %v", err)
	}

	q := &models.SearchQuery{Query: "golang context", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("youtube_api: Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("youtube_api: live request: %v", err)
	}
	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("youtube_api: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("youtube_api: live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("youtube_api: live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("youtube_api live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
