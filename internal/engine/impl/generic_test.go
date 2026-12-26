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

// genericFixtureEndpoint is where the saved page came from: the live Marginalia
// result page for "golang" (search.marginalia.nu redirects here), fetched on
// 2026-12-26 with a desktop browser user agent.
const genericFixtureEndpoint = "https://marginalia-search.com/search?query=golang"

// genericMarginaliaConfig mirrors the settings.yml entry, except that the
// results list is configured as a two-layout list: the current card markup of
// marginalia-search.com first, then the older "card" block.
func genericMarginaliaConfig() config.EngineConfig {
	return config.EngineConfig{
		Name:       "marginalia",
		Engine:     "generic",
		Shortcut:   "mg",
		Categories: []string{"general"},
		Extra: map[string]any{
			"base_url":   "https://marginalia-search.com",
			"search_url": "https://marginalia-search.com/search?query={query}",
			"results_xpath": []any{
				`//div[contains(@class, "card")]`,
				`//div[contains(@class, "bg-white") and contains(@class, "p-4")][.//h2//a]`,
			},
			"url_xpath":     ".//h2//a/@href",
			"title_xpath":   ".//h2//a",
			"content_xpath": `.//p[contains(@class, "leading-relaxed")]`,
		},
	}
}

func genericTestEngine(t *testing.T, cfg config.EngineConfig) engine.Engine {
	t.Helper()
	eng, err := engine.New(cfg)
	if err != nil {
		t.Fatalf("engine.New(%s): %v", cfg.Name, err)
	}
	return eng
}

func TestGenericInfo(t *testing.T) {
	eng := genericTestEngine(t, genericMarginaliaConfig())

	info := eng.Info()
	if info.Key != "generic" {
		t.Errorf("Key = %q, want %q", info.Key, "generic")
	}
	if info.Name != "marginalia" {
		t.Errorf("Name = %q, want %q", info.Name, "marginalia")
	}
	if info.Shortcut != "mg" {
		t.Errorf("Shortcut = %q, want %q", info.Shortcut, "mg")
	}
	if info.Paging {
		t.Error("Paging = true for a search_url without {pageno}")
	}
	if len(info.Categories) != 1 || info.Categories[0] != "general" {
		t.Errorf("Categories = %v, want [general]", info.Categories)
	}
}

func TestGenericRequestSubstitutesQuery(t *testing.T) {
	eng := genericTestEngine(t, genericMarginaliaConfig())

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "go & rust", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for a supported query")
	}

	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request URL %q: %v", req.URL, err)
	}
	if got, want := parsed.Host, "marginalia-search.com"; got != want {
		t.Errorf("host = %q, want %q", got, want)
	}
	if got, want := parsed.Query().Get("query"), "go & rust"; got != want {
		t.Errorf("query = %q, want %q (url.QueryEscape round trip)", got, want)
	}
	if strings.Contains(req.URL, "{query}") {
		t.Errorf("URL still contains the {query} placeholder: %q", req.URL)
	}
}

func TestGenericRequestPaging(t *testing.T) {
	paging := true
	eng := genericTestEngine(t, config.EngineConfig{
		Name:   "paged",
		Engine: "generic",
		Paging: &paging,
		Extra: map[string]any{
			"search_url":     "https://example.com/search?q={query}&page={pageno}",
			"results_xpath":  `//div[@class="result"]`,
			"first_page_num": 0,
		},
	})

	if !eng.Info().Paging {
		t.Fatal("Paging = false for a search_url with {pageno}")
	}

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "x", PageNo: 3})
	if err != nil {
		t.Fatalf("Request(page 3): %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 3")
	}
	if !strings.Contains(req.URL, "page=2") {
		t.Errorf("URL = %q, want page=2 for page 3 with first_page_num 0", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "x", PageNo: 99})
	if err != nil {
		t.Fatalf("Request(page 99): %v", err)
	}
	if req != nil {
		t.Fatalf("Request built %q beyond MaxPage, want (nil, nil)", req.URL)
	}
}

func TestGenericRequestTimeRange(t *testing.T) {
	eng := genericTestEngine(t, config.EngineConfig{
		Name:   "ranged",
		Engine: "generic",
		Extra: map[string]any{
			"search_url":    "https://example.com/search?q={query}&when={time_range}",
			"results_xpath": `//div[@class="result"]`,
			"time_range":    true,
			"time_range_map": map[string]any{
				"day": "24h",
			},
		},
	})

	if !eng.Info().TimeRange {
		t.Fatal("TimeRange = false for a search_url with {time_range} and time_range: true")
	}

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "x", PageNo: 1, TimeRange: "day"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil")
	}
	if !strings.Contains(req.URL, "when=24h") {
		t.Errorf("URL = %q, want the mapped time_range value 24h", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "x", PageNo: 1})
	if err != nil {
		t.Fatalf("Request without time range: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil without a time range")
	}
	if strings.Contains(req.URL, "{time_range}") {
		t.Errorf("URL still contains {time_range}: %q", req.URL)
	}
}

func TestGenericMissingOptions(t *testing.T) {
	cases := map[string]config.EngineConfig{
		"no search_url": {
			Name:   "broken",
			Engine: "generic",
			Extra:  map[string]any{"results_xpath": `//div`},
		},
		"no results_xpath": {
			Name:   "broken",
			Engine: "generic",
			Extra:  map[string]any{"search_url": "https://example.com/search?q={query}"},
		},
		"no {query} placeholder": {
			Name:   "broken",
			Engine: "generic",
			Extra: map[string]any{
				"search_url":    "https://example.com/search",
				"results_xpath": `//div`,
			},
		},
		"unknown placeholder": {
			Name:   "broken",
			Engine: "generic",
			Extra: map[string]any{
				"search_url":    "https://example.com/search?q={query}&cat={category}",
				"results_xpath": `//div`,
			},
		},
		"invalid results_xpath": {
			Name:   "broken",
			Engine: "generic",
			Extra: map[string]any{
				"search_url":    "https://example.com/search?q={query}",
				"results_xpath": `//div[contains(`,
			},
		},
		"invalid url_xpath": {
			Name:   "broken",
			Engine: "generic",
			Extra: map[string]any{
				"search_url":    "https://example.com/search?q={query}",
				"results_xpath": `//div`,
				"url_xpath":     `.//a[`,
			},
		},
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := engine.New(cfg); err == nil {
				t.Fatal("engine.New succeeded, want a configuration error")
			}
		})
	}
}

func TestGenericResponseMarginalia(t *testing.T) {
	body, err := os.ReadFile("testdata/generic.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := genericTestEngine(t, genericMarginaliaConfig())
	resp := &netx.Response{StatusCode: 200, Body: body, URL: genericFixtureEndpoint}

	res, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(res.Results))
	}
	t.Logf("parsed %d results from the saved Marginalia page", len(res.Results))

	for i, result := range res.Results {
		if strings.TrimSpace(result.Title) == "" {
			t.Errorf("result %d has an empty title: %+v", i, result)
		}
		if !strings.HasPrefix(result.URL, "http") {
			t.Errorf("result %d URL = %q, want an http(s) URL", i, result.URL)
		}
		if result.Engine != "marginalia" {
			t.Errorf("result %d engine = %q, want marginalia", i, result.Engine)
		}
	}

	// The first card of the saved page is a real, external result.
	if got := res.Results[0].URL; got != "https://blog.quarkslab.com/tag/golang.html" {
		t.Errorf("first URL = %q, want the first card's link", got)
	}
	if got := res.Results[0].Title; !strings.Contains(got, "Quarkslab") {
		t.Errorf("first title = %q, want the card headline", got)
	}
	if got := res.Results[0].Content; got == "" {
		t.Error("first result has an empty snippet")
	}

	seen := map[string]bool{}
	for _, result := range res.Results {
		if seen[result.URL] {
			t.Errorf("duplicate URL in the parsed page: %q", result.URL)
		}
		seen[result.URL] = true
	}
}

func TestGenericResponseSettingsXPath(t *testing.T) {
	body, err := os.ReadFile("testdata/generic.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	// The XPath shipped in settings.yml today matches no node of the current
	// page; the parser must report "no results", not an error.
	cfg := genericMarginaliaConfig()
	cfg.Extra["results_xpath"] = `//div[contains(@class, "card")]`

	eng := genericTestEngine(t, cfg)
	resp := &netx.Response{StatusCode: 200, Body: body, URL: genericFixtureEndpoint}

	res, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Response with an unmatched XPath: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("got %d results for the old //div card XPath, want 0 — the settings.yml "+
			"marginalia entry needs a selector that matches today's markup", len(res.Results))
	}
}

func TestGenericResponseUnescapesAndSkips(t *testing.T) {
	page := `<!doctype html><html><body>
<div class="card"><a class="t" href="/relative/path?a=1&amp;b=2">Relative</a><p class="d">first</p></div>
<div class="card"><a class="t" href="https://www.google.com/url?q=https://example.org/absolute&amp;sa=U">Wrapped</a></div>
<div class="card"><a class="t" href="javascript:alert(1)">Script</a></div>
<div class="card"><p class="d">no link at all</p></div>
<div class="card"><a class="t"></a></div>
</body></html>`

	eng := genericTestEngine(t, config.EngineConfig{
		Name:   "smoke",
		Engine: "generic",
		Extra: map[string]any{
			"base_url":      "https://example.com",
			"search_url":    "https://example.com/search?q={query}",
			"results_xpath": `//div[contains(@class, "card")]`,
			"url_xpath":     `.//a[contains(@class, "t")]/@href`,
			"title_xpath":   `.//a[contains(@class, "t")]`,
			"content_xpath": `.//p[contains(@class, "d")]`,
		},
	})

	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(page),
		URL:        "https://example.com/search?q=smoke",
	}, &models.SearchQuery{Query: "smoke"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) != 2 {
		t.Fatalf("got %d results, want 2 (relative + unwrapped): %+v", len(res.Results), res.Results)
	}
	if got, want := res.Results[0].URL, "https://example.com/relative/path?a=1&b=2"; got != want {
		t.Errorf("relative URL = %q, want %q", got, want)
	}
	if got, want := res.Results[1].URL, "https://example.org/absolute"; got != want {
		t.Errorf("wrapped URL = %q, want the unwrapped target %q", got, want)
	}
}
