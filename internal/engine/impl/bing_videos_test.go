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

// newBingVideosEngine builds the engine through the registry.
func newBingVideosEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "bing_videos", Engine: "bing_videos"})
	if err != nil {
		t.Fatalf("engine.New(bing_videos): %v", err)
	}
	return eng
}

// bingVideosResults runs the captured page through Response and asserts the
// invariants every engine owes the orchestrator.
func bingVideosResults(t *testing.T, eng engine.Engine, fixture, endpoint string) *engine.Results {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatalf("read fixture %s: %v", fixture, err)
	}
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        endpoint,
		Body:       body,
	}, &models.SearchQuery{Query: "json", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q does not start with http", i, res.URL)
		}
		if strings.Contains(res.URL, "bing.com/videos/riverview") {
			t.Errorf("result %d: url %q is Bing's click tracker, not the video", i, res.URL)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}
	return out
}

func TestBingVideosInfo(t *testing.T) {
	info := newBingVideosEngine(t).Info()
	if info.Key != "bing_videos" {
		t.Errorf("key = %q, want bing_videos", info.Key)
	}
	if info.Shortcut != "biv" {
		t.Errorf("shortcut = %q, want biv", info.Shortcut)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("paging = %v, maxPage = %d, want paging with room for page 2", info.Paging, info.MaxPage)
	}
	if !info.SafeSearch {
		t.Error("safesearch = false, want true (Bing takes adlt)")
	}
	found := false
	for _, c := range info.Categories {
		if c == models.CategoryVideos {
			found = true
		}
	}
	if !found {
		t.Errorf("categories = %v, want %s", info.Categories, models.CategoryVideos)
	}
}

func TestBingVideosRequest(t *testing.T) {
	eng := newBingVideosEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json tutorial", PageNo: 2, SafeSearch: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, bingVideosURL+"?") {
		t.Errorf("url = %q, want the video vertical", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q": "json tutorial",
		// Bing numbers video results from 1 and pages in tens.
		"first": "11",
		"adlt":  "strict",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	// Page 1 starts at result 1, and the safe search level maps onto adlt.
	for level, want := range map[int]string{0: "off", 1: "moderate", 2: "strict"} {
		req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json", SafeSearch: level})
		if err != nil {
			t.Fatalf("Request with safesearch %d: %v", level, err)
		}
		u, err := url.Parse(req.URL)
		if err != nil {
			t.Fatalf("parse request url: %v", err)
		}
		if got := u.Query().Get("first"); got != "1" {
			t.Errorf("first = %q on page 1, want 1", got)
		}
		if got := u.Query().Get("adlt"); got != want {
			t.Errorf("adlt = %q for level %d, want %q", got, level, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestBingVideosResponse(t *testing.T) {
	eng := newBingVideosEngine(t)
	out := bingVideosResults(t, eng, "bing_videos.html", bingVideosURL+"?q=json&form=VRFLTR&first=1")

	// The page carries 30 cards and each one appears twice in the DOM (the
	// tile and its nested player), so 30 unique videos is the ceiling.
	if len(out.Results) != 30 {
		t.Errorf("results = %d, want the 30 cards of the fixture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "Who is JSON?" {
		t.Errorf("first title = %q", first.Title)
	}
	// The anchor in the card is Bing's click tracker; mmeta.murl is the video.
	if first.URL != "https://www.youtube.com/watch?v=Pc1iyH3r7-s" {
		t.Errorf("first url = %q, want the video from mmeta", first.URL)
	}
	for _, want := range []string{"YouTube", "Coding2GO", "11.2K views", "1 month ago"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want %q", first.Content, want)
		}
	}
	// This capture only holds relative ages ("1 month ago"), which is not a
	// date: the field stays empty instead of guessing.
	if first.PublishedDate != nil {
		t.Errorf("first published date = %v, want nil for a relative age", first.PublishedDate)
	}
	// data-src-hq is HTML-escaped in the attribute; the parsed URL carries a
	// real ampersand.
	if !strings.HasPrefix(first.ThumbnailSrc, "https://tse2.mm.bing.net/th/id/OVP.") {
		t.Errorf("first thumbnail = %q, want the sized still", first.ThumbnailSrc)
	}
	if !strings.Contains(first.ThumbnailSrc, "w=354&h=199") {
		t.Errorf("first thumbnail = %q, want the decoded query string", first.ThumbnailSrc)
	}
	for key, want := range map[string]string{
		"source":  "YouTube",
		"channel": "Coding2GO",
		"length":  "0:50",
		"views":   "11.2K views",
	} {
		if got := first.Metadata[key]; got != want {
			t.Errorf("first metadata %s = %q, want %q", key, got, want)
		}
	}

	// Every result has an absolute target on a video host, never Bing's own
	// tracker.
	seen := map[string]bool{}
	for _, res := range out.Results {
		if seen[res.URL] {
			t.Errorf("duplicate url %q", res.URL)
		}
		seen[res.URL] = true
	}
}

// TestBingVideosResponseFallbacks covers the shapes the capture does not
// contain: an absolute date, a card without mmeta (ourl fallback), a duplicate
// card, a card without a title and an unparsable document.
func TestBingVideosResponseFallbacks(t *testing.T) {
	eng := newBingVideosEngine(t)
	body := []byte(`<html><body>
	  <div class="mc_vtvc" mmeta="{&quot;murl&quot;:&quot;https://www.youtube.com/watch?v=abs123&quot;}">
	    <div class="mc_vtvc_th"><div class="mc_bc_rc items">11:44</div></div>
	    <div class="mc_vtvc_meta">
	      <div class="mc_vtvc_title" title="Absolute date"><strong>Absolute date</strong></div>
	      <div class="mc_vtvc_meta_row"><span class="meta_vc_content">229.2K views</span>
	        <span class="meta_pd_content">Dec 3, 2018</span></div>
	      <div class="mc_vtvc_meta_row"><span>YouTube</span>
	        <span class="mc_vtvc_meta_row_channel">freeCodeCamp.org</span></div>
	    </div>
	  </div>
	  <div class="mc_vtvc" mmeta="{&quot;murl&quot;:&quot;https://www.youtube.com/watch?v=abs123&quot;}">
	    <div class="mc_vtvc_title">Duplicate card</div>
	  </div>
	  <div class="mc_vtvc" mmeta="not json">
	    <div class="mc_vtvc_title">Broken payload</div>
	    <div ourl="https://www.dailymotion.com/video/x8abc"></div>
	  </div>
	  <div class="mc_vtvc" mmeta="{&quot;murl&quot;:&quot;https://www.youtube.com/watch?v=notitle&quot;}"></div>
	</body></html>`)

	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("results = %d, want 2 (duplicate and titleless dropped)", len(out.Results))
	}
	first := out.Results[0]
	if first.PublishedDate == nil {
		t.Fatal("published date not parsed from an absolute date")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2018-12-03" {
		t.Errorf("published date = %q, want 2018-12-03", got)
	}
	// A broken payload falls back to the ourl attribute of the player wrapper.
	if out.Results[1].URL != "https://www.dailymotion.com/video/x8abc" {
		t.Errorf("second url = %q, want the ourl fallback", out.Results[1].URL)
	}

	// An empty body is a valid but useless document: no results, no error.
	empty, err := eng.Response(context.Background(), &netx.Response{Body: nil}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response on an empty body: %v", err)
	}
	if len(empty.Results) != 0 {
		t.Errorf("results = %d on an empty body, want 0", len(empty.Results))
	}
}

func TestBingVideosAdultParam(t *testing.T) {
	for level, want := range map[int]string{0: "off", 1: "moderate", 2: "strict", 5: "strict", -1: "off"} {
		if got := bingVideosAdultParam(level); got != want {
			t.Errorf("bingVideosAdultParam(%d) = %q, want %q", level, got, want)
		}
	}
}

func TestBingVideosClip(t *testing.T) {
	if got := bingVideosClip("short", bingVideosContentLimit); got != "short" {
		t.Errorf("short text = %q, want it unchanged", got)
	}
	got := bingVideosClip("alpha beta gamma delta", 12)
	if got != "alpha beta…" {
		t.Errorf("clipped = %q, want %q", got, "alpha beta…")
	}
}
