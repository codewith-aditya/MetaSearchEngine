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

// yandexFixtureEndpoint is the URL the saved answer came from. The body is the
// Internet Archive's byte-for-byte copy of that page (see yandex.go), because
// yandex.com answers with its captcha from this host.
const yandexFixtureEndpoint = "https://yandex.com/search/?text=test"

func yandexTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "yandex",
		Engine:     "yandex",
		Shortcut:   "yd",
		Categories: []string{"general"},
	})
	if err != nil {
		t.Fatalf("engine.New(yandex): %v", err)
	}
	return eng
}

// yandexFixture reads the archived capture of
// https://yandex.com/search/?text=test (2022-11-09, 311,814 bytes, ten organic
// hits).
func yandexFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/yandex.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/yandex.html is empty")
	}
	return body
}

func TestYandexInfo(t *testing.T) {
	info := yandexTestEngine(t).Info()
	if info.Key != "yandex" || info.Shortcut != "yd" {
		t.Errorf("key/shortcut = %q/%q, want yandex/yd", info.Key, info.Shortcut)
	}
	if info.Paging {
		t.Error("paging = true, want false: p= could not be driven against the endpoint")
	}
	if info.TimeRange {
		t.Error("time range = true, want false: the filter could not be verified")
	}
	if got, want := strings.Join(info.Categories, ","), "general"; got != want {
		t.Errorf("categories = %v, want %q", info.Categories, want)
	}
}

func TestYandexRequest(t *testing.T) {
	eng := yandexTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "тест драйв", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if !strings.HasPrefix(req.URL, "https://yandex.com/search/?") {
		t.Errorf("url = %q, want the yandex result page", req.URL)
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got, want := parsed.Query().Get("text"), "тест драйв"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	if got, want := req.Header.Get("Accept-Language"), "en-US,en;q=0.9,ru;q=0.6"; got != want {
		t.Errorf("Accept-Language = %q, want %q", got, want)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "test", PageNo: 1, Language: "ru"})
	if err != nil {
		t.Fatalf("Request (ru): %v", err)
	}
	if got, want := req.Header.Get("Accept-Language"), "ru,en;q=0.6"; got != want {
		t.Errorf("Accept-Language = %q, want %q", got, want)
	}

	// Page 2 is refused until paging is verified against the endpoint.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "test", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("Request page 2 = %q, want nil", req.URL)
	}
}

func TestYandexResponse(t *testing.T) {
	out, err := yandexTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        yandexFixtureEndpoint,
		Body:       yandexFixture(t),
	}, &models.SearchQuery{Query: "test", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(out.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(out.Results))
	}
	if got, want := len(out.Results), 10; got != want {
		t.Fatalf("got %d results, want the %d organic blocks of the capture: %+v", got, want, out.Results)
	}
	for i, res := range out.Results {
		if strings.TrimSpace(res.Title) == "" {
			t.Errorf("result %d has an empty title: %+v", i, res)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d URL %q is not absolute", i, res.URL)
		}
		if res.Engine != "yandex" {
			t.Errorf("result %d engine = %q, want yandex", i, res.Engine)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s) has no snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > yandexSnippetRunes {
			t.Errorf("result %d content = %d runes, want <= %d", i, got, yandexSnippetRunes)
		}
		if res.Metadata["site"] == "" {
			t.Errorf("result %d has no green URL metadata: %+v", i, res)
		}
		if strings.Contains(res.URL, "/search") {
			t.Errorf("result %d is a search module, not a hit: %q", i, res.URL)
		}
	}

	first := out.Results[0]
	if got, want := first.URL, "https://www.speedtest.net/"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Title, "Speedtest by Ookla - The Global Broadband Speed Test"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if got, want := first.Metadata["site"], "speedtest.net"; got != want {
		t.Errorf("first site = %q, want %q", got, want)
	}

	// A hit on one of Yandex's own services is an organic result (the capture
	// contains the internet speed meter) and must not be filtered as a module.
	var meter *models.Result
	for i := range out.Results {
		if strings.Contains(out.Results[i].URL, "yandex.ru/internet") {
			meter = &out.Results[i]
			break
		}
	}
	if meter == nil {
		t.Fatalf("the yandex.ru/internet hit is missing: %+v", out.Results)
	}

	// The green URL of a deep hit is a breadcrumb ("test-guide.com›tests.html");
	// it is metadata, not a title.
	var guide *models.Result
	for i := range out.Results {
		if strings.Contains(out.Results[i].URL, "test-guide.com") {
			guide = &out.Results[i]
			break
		}
	}
	if guide == nil {
		t.Fatalf("the test-guide hit is missing: %+v", out.Results)
	}
	if !strings.Contains(guide.Metadata["site"], "tests.html") {
		t.Errorf("test-guide site = %q, want the breadcrumb", guide.Metadata["site"])
	}
}

// TestYandexOrganicOnly proves that a block without a heading anchor and a link
// back to the search host are both dropped.
func TestYandexOrganicOnly(t *testing.T) {
	body := []byte(`<html><body>` +
		`<div class="Organic organic"><a class="Link OrganicTitle-Link" href="https://example.org/one">First hit</a>` +
		`<div class="Path Organic-Path">example.org</div><div class="OrganicText">Snippet one</div></div>` +
		`<div class="Organic organic"><a class="Link OrganicTitle-Link" href="https://yandex.com/images/?text=x">Module</a>` +
		`<div class="OrganicText">Not a result</div></div>` +
		`<div class="Organic organic"><div class="OrganicText">No heading at all</div></div>` +
		`<div class="Organic organic"><a class="Link OrganicTitle-Link" href="/search/?text=more">Relative module</a></div>` +
		`</body></html>`)

	out, err := yandexTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        yandexFixtureEndpoint,
		Body:       body,
	}, &models.SearchQuery{Query: "example"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("got %d results, want 1: %+v", len(out.Results), out.Results)
	}
	if got, want := out.Results[0].URL, "https://example.org/one"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
	if got, want := out.Results[0].Content, "Snippet one"; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

// TestYandexClip proves the display budget is a hard cap.
func TestYandexClip(t *testing.T) {
	long := strings.Repeat("т", yandexSnippetRunes+10)
	got := yandexClip(long, yandexSnippetRunes)
	if n := len([]rune(got)); n != yandexSnippetRunes {
		t.Errorf("clip(long) = %d runes, want %d", n, yandexSnippetRunes)
	}
	if !strings.HasSuffix(got, "…") {
		t.Error("clip(long) does not mark the cut")
	}
}

// TestYandexLive is the check that currently documents a blocked endpoint: it
// is opt-in (METASUCHERENGINE_LIVE_TESTS=1) and expected to report the captcha
// from this host. It turns green on a network where yandex.com answers.
func TestYandexLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query yandex.com")
	}

	eng := yandexTestEngine(t)
	client := netx.NewClient(config.Outgoing{MaxRequestTimeout: 30})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	query := &models.SearchQuery{Query: "test", PageNo: 1}
	req, err := eng.Request(ctx, query)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	resp, err := client.Do(ctx, req)
	if err != nil {
		t.Fatalf("live request failed: %v", err)
	}
	if captcha := resp.Header.Get("X-Yandex-Captcha"); captcha != "" {
		t.Skipf("yandex.com answered with its captcha (%q); the fixture covers the parser", captcha)
	}
	out, err := eng.Response(ctx, resp, query)
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("live results = %d, want >= 3", len(out.Results))
	}
}
