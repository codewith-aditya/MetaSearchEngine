package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// bingImagesFixtureEndpoint is the URL the saved fixture was fetched from.
const bingImagesFixtureEndpoint = "https://www.bing.com/images/async?q=golang+gopher&first=0&count=35&mmasync=1"

func newBingImagesEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "bing images",
		Engine:     "bing_images",
		Shortcut:   "bii",
		Categories: []string{"images"},
	})
	if err != nil {
		t.Fatalf("engine.New(bing_images): %v", err)
	}
	return eng
}

func TestBingImagesInfo(t *testing.T) {
	info := newBingImagesEngine(t).Info()
	if info.Key != "bing_images" || info.Shortcut != "bii" {
		t.Errorf("info = %q/%q, want bing_images/bii", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryImages {
		t.Errorf("categories = %v, want [images]", info.Categories)
	}
	if !info.Paging || !info.TimeRange {
		t.Errorf("paging/time-range = %v/%v, want true/true", info.Paging, info.TimeRange)
	}
}

func TestBingImagesRequest(t *testing.T) {
	eng := newBingImagesEngine(t)
	ctx := context.Background()

	cases := []struct {
		name   string
		query  models.SearchQuery
		first  string
		count  string
		suffix string
		skip   bool
	}{
		{name: "page 1", query: models.SearchQuery{Query: "golang gopher", PageNo: 1}, first: "0", count: "35"},
		{name: "page 3", query: models.SearchQuery{Query: "golang gopher", PageNo: 3}, first: "70", count: "35"},
		{name: "past week", query: models.SearchQuery{Query: "gopher", PageNo: 1, TimeRange: "week"}, first: "0", count: "35", suffix: "+filterui:age-lt10080"},
		{name: "beyond max page", query: models.SearchQuery{Query: "gopher", PageNo: 99}, skip: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := eng.Request(ctx, &tc.query)
			if err != nil {
				t.Fatalf("Request: %v", err)
			}
			if tc.skip {
				if req != nil {
					t.Fatalf("Request = %v, want nil beyond MaxPage", req.URL)
				}
				return
			}
			if req == nil {
				t.Fatal("Request = nil")
			}
			if !strings.HasPrefix(req.URL, "https://www.bing.com/images/async?") {
				t.Errorf("url = %q, want the images/async endpoint", req.URL)
			}
			u, err := url.Parse(req.URL)
			if err != nil {
				t.Fatalf("url.Parse(%q): %v", req.URL, err)
			}
			if got := u.Query().Get("first"); got != tc.first {
				t.Errorf("first = %q, want %q", got, tc.first)
			}
			if got := u.Query().Get("count"); got != tc.count {
				t.Errorf("count = %q, want %q", got, tc.count)
			}
			if got := u.Query().Get("qft"); got != tc.suffix {
				t.Errorf("qft = %q, want %q", got, tc.suffix)
			}
		})
	}
}

func TestBingImagesResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/bing_images.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := newBingImagesEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: body, URL: bingImagesFixtureEndpoint}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang gopher"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("results[%d] (%s): empty title", i, res.URL)
		}
		if res.URL == "" {
			t.Errorf("results[%d] %q: empty URL", i, res.Title)
			continue
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("results[%d] URL = %q, want an absolute http(s) URL", i, res.URL)
		}
		if strings.Contains(res.URL, "bing.com/images/search") {
			t.Errorf("results[%d] URL = %q, want the source page, not the bing viewer", i, res.URL)
		}
		if !strings.HasPrefix(res.ImgSrc, "http") {
			t.Errorf("results[%d] ImgSrc = %q, want an absolute image URL", i, res.ImgSrc)
		}
		if !strings.HasPrefix(res.ThumbnailSrc, "http") {
			t.Errorf("results[%d] ThumbnailSrc = %q, want an absolute thumbnail URL", i, res.ThumbnailSrc)
		}
		if res.Engine != "bing images" {
			t.Errorf("results[%d] Engine = %q, want %q", i, res.Engine, "bing images")
		}
	}

	// The fixture holds 35 cards; a regression that only parses the first row
	// would pass the assertions above.
	if len(out.Results) < 30 {
		t.Errorf("results = %d, want the whole page (>= 30)", len(out.Results))
	}
}

// TestBingImagesFallback checks the img.mimg path, used when the async
// fragment stops carrying the `m` JSON payload.
func TestBingImagesFallback(t *testing.T) {
	const markup = `<div id="mmComponent_images_1" class="dgControl dtl hover"><ul class="dgControl_list">` +
		`<li><div class="iuscp"><div class="imgpt">` +
		`<a class="iusc" href="/images/search?view=detailV2&amp;mediaurl=https%3a%2f%2fexample.com%2fpics%2fa.jpg">` +
		`<div class="img_cont"><img class="mimg" src="https://tse1.mm.bing.net/th/id/A?pid=1.7" alt="A gopher"/></div></a>` +
		`</div><div class="infopt"><a class="inflnk" title="A gopher on example.com" href="/images/search?view=detailV2&amp;mediaurl=https%3a%2f%2fexample.com%2fpics%2fa.jpg"></a></div></div></li>` +
		`<li><div class="iuscp"><div class="imgpt">` +
		`<a class="iusc" href="/images/search?view=detailV2&amp;mediaurl=https%3a%2f%2fexample.com%2fpics%2fb.png">` +
		`<div class="img_cont"><img class="mimg" src="https://tse1.mm.bing.net/th/id/B?pid=1.7" alt="Another gopher"/></div></a>` +
		`</div><div class="infopt"><a class="inflnk" title="Another gopher on example.com" href="/images/search?view=detailV2&amp;mediaurl=https%3a%2f%2fexample.com%2fpics%2fb.png"></a></div></div></li>` +
		`</ul></div>`

	eng := newBingImagesEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: []byte(markup), URL: bingImagesFixtureEndpoint}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "gopher"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("results = %d, want 2", len(out.Results))
	}
	if got := out.Results[0].ImgSrc; got != "https://example.com/pics/a.jpg" {
		t.Errorf("ImgSrc = %q, want the mediaurl of the detail link", got)
	}
	if got := out.Results[0].Title; got != "A gopher on example.com" {
		t.Errorf("Title = %q", got)
	}
	if !strings.HasPrefix(out.Results[0].URL, "https://www.bing.com/") {
		t.Errorf("URL = %q, want the absolute detail page", out.Results[0].URL)
	}
}
