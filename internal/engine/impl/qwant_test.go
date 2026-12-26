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

// qwantFixtureEndpoint is the URL the API is asked for: page 1 of the web tab
// for "golang channels".
const qwantFixtureEndpoint = qwantSearchURL + "?count=10&device=desktop&locale=en_US&offset=0&q=golang+channels&safesearch=1&t=web"

// The api.qwant.com host is fronted by DataDome and answered 403
// {"status":"error","data":{"error_code":50}} for every request made while this
// engine was written — from curl, from the Go stdlib client, and through a
// third-party fetch proxy. Save a real answer here (`curl` the endpoint above
// from a browser-like client) as soon as one is reachable; until then the
// fixture is a reconstruction of the envelope Qwant's own web client consumes
// (data.result.items[].title/.url/.desc/.media), which is what the parser is
// pinned to.
func qwantTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "qwant",
		Engine:     "qwant",
		Shortcut:   "qw",
		Categories: []string{"general"},
	})
	if err != nil {
		t.Fatalf("engine.New(qwant): %v", err)
	}
	return eng
}

func qwantFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/qwant.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/qwant.json is empty")
	}
	return body
}

func TestQwantInfo(t *testing.T) {
	info := qwantTestEngine(t).Info()
	if info.Key != "qwant" {
		t.Errorf("key = %q, want qwant", info.Key)
	}
	if info.Shortcut != "qw" {
		t.Errorf("shortcut = %q, want qw", info.Shortcut)
	}
	for _, flag := range []struct {
		name string
		got  bool
	}{
		{"paging", info.Paging},
		{"time range", info.TimeRange},
		{"language", info.Language},
		{"safesearch", info.SafeSearch},
	} {
		if !flag.got {
			t.Errorf("%s = false, want true", flag.name)
		}
	}
	if len(info.Categories) != 1 || info.Categories[0] != "general" {
		t.Errorf("categories = %v, want [general]", info.Categories)
	}
}

func TestQwantRequest(t *testing.T) {
	eng := qwantTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{
		Query:      "golang channels",
		Locale:     "en-US",
		PageNo:     3,
		SafeSearch: 1,
		TimeRange:  "week",
	})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 3")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, qwantSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, qwantSearchURL+"?")
	}

	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":          "golang channels",
		"t":          "web",
		"count":      "10",
		"offset":     "20", // page 3 of ten hits per page
		"locale":     "en_US",
		"device":     "desktop",
		"safesearch": "1",
		"freshness":  "week",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	// A bare language still yields a locale, and page 1 has no offset.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", Language: "de"})
	if err != nil {
		t.Fatalf("Request page 1: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("locale"); got != "de_DE" {
		t.Errorf("locale = %q, want de_DE", got)
	}
	if got := u.Query().Get("offset"); got != "0" {
		t.Errorf("offset = %q on page 1, want 0", got)
	}
	if got := u.Query().Get("safesearch"); got != "0" {
		t.Errorf("safesearch = %q with level 0, want 0", got)
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestQwantResponse(t *testing.T) {
	out, err := qwantTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        qwantFixtureEndpoint,
		Body:       qwantFixture(t),
	}, &models.SearchQuery{Query: "golang channels", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(out.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if strings.TrimSpace(res.Title) == "" {
			t.Errorf("result %d has an empty title: %+v", i, res)
		}
		if strings.TrimSpace(res.URL) == "" {
			t.Errorf("result %d has an empty URL: %+v", i, res)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d URL %q is not absolute", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s) has no snippet", i, res.URL)
		}
		if res.Engine != "qwant" {
			t.Errorf("result %d engine = %q, want qwant", i, res.Engine)
		}
	}

	// The envelope has five web items and one ad; the ad must not survive.
	if len(out.Results) != 5 {
		t.Fatalf("results = %d, want the 5 web items of the fixture", len(out.Results))
	}
	for _, res := range out.Results {
		if strings.Contains(res.URL, "ad-redirect") || strings.Contains(res.URL, "qwant.com") {
			t.Errorf("ad or internal link survived: %q", res.URL)
		}
	}

	first := out.Results[0]
	if want := "https://gobyexample.com/channels"; first.URL != want {
		t.Errorf("first URL = %q, want %q", first.URL, want)
	}
	if want := "Go by Example: Channels"; first.Title != want {
		t.Errorf("first title = %q, want %q", first.Title, want)
	}
	if got := first.Metadata["source"]; got != "gobyexample.com" {
		t.Errorf("first metadata source = %q, want gobyexample.com", got)
	}

	// media becomes the thumbnail of the one item that carries it.
	var withImage *models.Result
	for i := range out.Results {
		if out.Results[i].URL == "https://golangtutorial.com/golang-channels/" {
			withImage = &out.Results[i]
			break
		}
	}
	if withImage == nil {
		t.Fatal("item with media missing from the results")
	}
	if want := "https://golangtutorial.com/img/channels-cover.png"; withImage.ImgSrc != want {
		t.Errorf("img src = %q, want %q", withImage.ImgSrc, want)
	}
	if withImage.PublishedDate == nil || withImage.PublishedDate.Year() != 2026 {
		t.Errorf("published date = %v, want 2026", withImage.PublishedDate)
	}
}

// TestQwantResponseErrorEnvelope covers the rejection body the API sends with a
// 403: parsing it must fail loudly instead of returning a silent empty set.
func TestQwantResponseErrorEnvelope(t *testing.T) {
	const body = `{"status":"error","data":{"error_code":50}}`

	out, err := qwantTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        qwantFixtureEndpoint,
		Body:       []byte(body),
	}, &models.SearchQuery{Query: "golang"})
	if err == nil {
		t.Fatalf("Response accepted an error envelope, got %d results", len(out.Results))
	}
	if !strings.Contains(err.Error(), "50") {
		t.Errorf("error = %v, want it to carry the API error code", err)
	}
}

// TestQwantResponseDriftingShape covers the field types Qwant is known to move
// around: media as an object instead of a string, a null date, and a numeric
// source. None of them may cost the answer.
func TestQwantResponseDriftingShape(t *testing.T) {
	const body = `{"status":"success","data":{"result":{"items":[
		{"type":"web","title":"Go by Example: Channels","url":"https://gobyexample.com/channels","desc":"Channels are the pipes.","media":{"url":"https://gobyexample.com/cover.png"},"date":null,"source":42},
		{"type":"web","title":"A Tour of Go","url":"https://go.dev/tour/concurrency/2","desc":"Channels block.","media":null},
		{"type":"web","title":"Go 101","url":"https://go101.org/article/channel.html","desc":"Channel basics.","thumbnailUrl":"https://go101.org/t.png"}
	]}}}`

	out, err := qwantTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        qwantFixtureEndpoint,
		Body:       []byte(body),
	}, &models.SearchQuery{Query: "golang channels"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 3 {
		t.Fatalf("results = %d, want 3", len(out.Results))
	}
	if got, want := out.Results[0].ImgSrc, "https://gobyexample.com/cover.png"; got != want {
		t.Errorf("media object img src = %q, want %q", got, want)
	}
	if out.Results[0].PublishedDate != nil {
		t.Errorf("null date decoded to %v, want nil", out.Results[0].PublishedDate)
	}
	if out.Results[0].Content == "" {
		t.Error("snippet lost while decoding a drifting item")
	}
	if got, want := out.Results[2].ThumbnailSrc, "https://go101.org/t.png"; got != want {
		t.Errorf("thumbnailUrl src = %q, want %q", got, want)
	}
}
