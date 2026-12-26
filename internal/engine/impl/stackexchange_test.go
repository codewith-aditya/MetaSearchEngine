package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// newStackexchange builds the engine through the registry with the settings
// entry settings.yml carries (site: stackoverflow).
func newStackexchange(t *testing.T, extra map[string]any) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "stackexchange",
		Engine:     "stackexchange",
		Shortcut:   "se",
		Categories: []string{"it"},
		Extra:      extra,
	})
	if err != nil {
		t.Fatalf("engine.New(stackexchange): %v", err)
	}
	return eng
}

func TestStackexchangeInfo(t *testing.T) {
	info := newStackexchange(t, map[string]any{"site": "stackoverflow"}).Info()
	if info.Key != "stackexchange" {
		t.Errorf("key = %q, want stackexchange", info.Key)
	}
	if info.Shortcut != "se" {
		t.Errorf("shortcut = %q, want se", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if len(info.Categories) != 1 || info.Categories[0] != "it" {
		t.Errorf("categories = %v, want [it]", info.Categories)
	}
}

func TestStackexchangeRequestSite(t *testing.T) {
	cases := []struct {
		name  string
		extra map[string]any
		want  string
	}{
		{"settings entry", map[string]any{"site": "stackoverflow"}, "stackoverflow"},
		{"other site", map[string]any{"site": "ServerFault"}, "serverfault"},
		{"blank falls back", map[string]any{"site": "  "}, "stackoverflow"},
		{"missing falls back", nil, "stackoverflow"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := newStackexchange(t, tc.extra).Request(context.Background(), &models.SearchQuery{Query: "nginx 502", PageNo: 1})
			if err != nil {
				t.Fatalf("Request: %v", err)
			}
			if req == nil {
				t.Fatal("Request returned nil for page 1")
			}
			u, err := url.Parse(req.URL)
			if err != nil {
				t.Fatalf("parse request url: %v", err)
			}
			if got := u.Query().Get("site"); got != tc.want {
				t.Errorf("site = %q, want %q", got, tc.want)
			}
			if got := u.Query().Get("q"); got != "nginx 502" {
				t.Errorf("q = %q, want %q", got, "nginx 502")
			}
		})
	}
}

func TestStackexchangeRequestPaging(t *testing.T) {
	eng := newStackexchange(t, map[string]any{"site": "stackoverflow"})

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "go", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("page"); got != "2" {
		t.Errorf("page = %q, want 2", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "go", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestStackexchangeResponse(t *testing.T) {
	eng := newStackexchange(t, map[string]any{"site": "stackoverflow"})
	resp := &netx.Response{
		StatusCode: 200,
		URL:        stackExchangeAPI + "?q=golang&site=stackoverflow&page=2",
		Body:       stackExchangeFixture(t, "stackexchange.json"),
	}

	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang", PageNo: 2})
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
		if res.URL == "" {
			t.Errorf("result %d: empty url", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q does not start with http", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d: empty content", i)
		}
		// The result must be attributed to the configured engine, not to the
		// stackoverflow engine whose parser it shares.
		if res.Engine != "stackexchange" {
			t.Errorf("result %d: engine = %q, want stackexchange", i, res.Engine)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d: PublishedDate not parsed from creation_date", i)
		}
	}

	// The fixture is the live page 2 answer for q=golang.
	first := out.Results[0]
	if first.Title != "Golang tests in sub-directory" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://stackoverflow.com/questions/19200235/golang-tests-in-sub-directory" {
		t.Errorf("first url = %q", first.URL)
	}
}
