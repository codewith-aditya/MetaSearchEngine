package impl

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

func newWikidataEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "wikidata", Engine: "wikidata"})
	if err != nil {
		t.Fatalf("new wikidata engine: %v", err)
	}
	return eng
}

func TestWikidataResponseFixture(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "wikidata.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := newWikidataEngine(t)
	info := eng.Info()
	if info.Key != "wikidata" || info.Shortcut != "wd" {
		t.Errorf("info: key=%q shortcut=%q, want wikidata/wd", info.Key, info.Shortcut)
	}
	if info.Paging {
		t.Error("info: paging must be false")
	}
	if len(info.Categories) != 1 || info.Categories[0] != "general" {
		t.Errorf("info: categories=%v, want [general]", info.Categories)
	}

	q := &models.SearchQuery{Query: "berlin", Language: "en", PageNo: 1}
	resp := &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://www.wikidata.org/w/api.php",
	}

	out, err := eng.Response(context.Background(), resp, q)
	if err != nil {
		t.Fatalf("response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results: got %d, want >= 3", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if res.URL == "" {
			t.Errorf("result %d: empty url", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q does not start with http", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "https://www.wikidata.org/wiki/Q") {
			t.Errorf("result %d: url %q is not a Wikidata item page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d: empty content", i)
		}
		if res.Engine != "wikidata" {
			t.Errorf("result %d: engine %q, want wikidata", i, res.Engine)
		}
	}

	first := out.Results[0]
	if first.URL != "https://www.wikidata.org/wiki/Q64" {
		t.Errorf("first result url = %q, want the Berlin item Q64", first.URL)
	}
	if first.Title != "Berlin" {
		t.Errorf("first result title = %q, want Berlin", first.Title)
	}
}

func TestWikidataLang(t *testing.T) {
	cases := map[string]string{
		"":        "en",
		"auto":    "en",
		"all":     "en",
		"en":      "en",
		"de":      "de",
		"pt-BR":   "pt-br",
		"zh-CN":   "zh-cn",
		"ZH_hans": "zh-hans",
		"qqx":     "en",
		"xx":      "en",
		"tlh":     "en",
		"sv-fi":   "sv",
	}
	for in, want := range cases {
		if got := wikidataLang(in); got != want {
			t.Errorf("wikidataLang(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWikidataRequest(t *testing.T) {
	eng := newWikidataEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "berlin", Language: "de"})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if req == nil {
		t.Fatal("request: nil request")
	}
	for _, want := range []string{
		"https://www.wikidata.org/w/api.php?",
		"action=wbsearchentities",
		"search=berlin",
		"language=de",
		"type=item",
		"format=json",
	} {
		if !strings.Contains(req.URL, want) {
			t.Errorf("request url %q does not contain %q", req.URL, want)
		}
	}
	if ua := req.Header.Get("User-Agent"); !strings.HasPrefix(ua, "metasucherengine/") {
		t.Errorf("user agent = %q, want a descriptive metasucherengine agent", ua)
	}

	// An unsupported language must not reach the API: it answers badvalue.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "berlin", Language: "tlh"})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if !strings.Contains(req.URL, "language=en") {
		t.Errorf("request url %q does not fall back to language=en", req.URL)
	}
}

// TestWikidataResponseError checks that an API level error is reported instead
// of silently producing an empty result list.
func TestWikidataResponseError(t *testing.T) {
	eng := newWikidataEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"error":{"code":"badvalue","info":"Unrecognized value for parameter \"language\": xx."}}`),
		URL:        "https://www.wikidata.org/w/api.php",
	}
	if _, err := eng.Response(context.Background(), resp, &models.SearchQuery{}); err == nil {
		t.Fatal("response: expected an error for a badvalue payload")
	}
}

// TestWikidataLive talks to the real endpoint; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestWikidataLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query wikidata.org")
	}

	eng := newWikidataEngine(t)
	q := &models.SearchQuery{Query: "berlin", Language: "en", PageNo: 1}
	req, err := eng.Request(context.Background(), q)
	if err != nil {
		t.Fatalf("request: %v", err)
	}

	client := netx.NewClient(config.Outgoing{RequestTimeout: 20, MaxRequestTimeout: 20})
	resp, err := client.Do(context.Background(), req)
	if err != nil {
		t.Fatalf("live fetch: %v", err)
	}

	out, err := eng.Response(context.Background(), resp, q)
	if err != nil {
		t.Fatalf("response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("live results: got %d, want >= 3", len(out.Results))
	}
	t.Logf("wikidata live: %d results, first=%s %q", len(out.Results), out.Results[0].URL, out.Results[0].Title)
}
