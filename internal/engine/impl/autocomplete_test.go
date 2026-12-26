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

// autocompleteBackend describes one engine's suggestion endpoint for the
// table-driven checks below.
type autocompleteBackend struct {
	engineKey   string
	displayName string
	fixture     string
	// host is the endpoint the request must target.
	host string
	// needQueryParams are parameters the request must carry.
	needQueryParams []string
	// wantFirst is the suggestion the parser must return first.
	wantFirst string
}

func autocompleteBackends() []autocompleteBackend {
	return []autocompleteBackend{
		{
			engineKey:       "google",
			displayName:     "google",
			fixture:         "testdata/autocomplete_google.json",
			host:            "suggestqueries.google.com",
			needQueryParams: []string{"client=firefox", "q=", "hl="},
			wantFirst:       "golang generics",
		},
		{
			engineKey:       "duckduckgo",
			displayName:     "duckduckgo",
			fixture:         "testdata/autocomplete_duckduckgo.json",
			host:            "duckduckgo.com",
			needQueryParams: []string{"type=list", "q=", "kl="},
			wantFirst:       "golang generics",
		},
		{
			engineKey:       "brave",
			displayName:     "brave",
			fixture:         "testdata/autocomplete_brave.json",
			host:            "search.brave.com",
			needQueryParams: []string{"q=", "count="},
			wantFirst:       "golang generics",
		},
		{
			engineKey:       "bing",
			displayName:     "bing",
			fixture:         "testdata/autocomplete_bing.json",
			host:            "api.bing.com",
			needQueryParams: []string{"query="},
			wantFirst:       "golang generics",
		},
		{
			engineKey:       "wikipedia",
			displayName:     "wikipedia",
			fixture:         "testdata/autocomplete_wikipedia.json",
			host:            "wikipedia.org",
			needQueryParams: []string{"action=opensearch", "search=", "limit="},
			wantFirst:       "Menahem Golan",
		},
	}
}

// buildAutocompleteEngine instantiates an engine and exposes its suggestion
// half.
func buildAutocompleteEngine(t *testing.T, key string) engine.Autocomplete {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       key,
		Engine:     key,
		Categories: []string{"general"},
	})
	if err != nil {
		t.Fatalf("build %q: %v", key, err)
	}
	suggester, ok := eng.(engine.Autocomplete)
	if !ok {
		t.Fatalf("%q does not implement engine.Autocomplete", key)
	}
	return suggester
}

func TestAutocompleteRequests(t *testing.T) {
	query := &models.SearchQuery{
		Query:    "golang gen",
		Language: "de-DE",
		Locale:   "de-DE",
		PageNo:   1,
	}

	for _, tc := range autocompleteBackends() {
		t.Run(tc.engineKey, func(t *testing.T) {
			suggester := buildAutocompleteEngine(t, tc.engineKey)

			req, err := suggester.AutocompleteRequest(context.Background(), query)
			if err != nil {
				t.Fatalf("AutocompleteRequest: %v", err)
			}
			if req == nil {
				t.Fatal("nil request")
			}
			if req.Method != "GET" {
				t.Errorf("method = %q, want GET", req.Method)
			}
			parsed, err := url.Parse(req.URL)
			if err != nil {
				t.Fatalf("parse request URL %q: %v", req.URL, err)
			}
			if !strings.Contains(parsed.Host, tc.host) {
				t.Errorf("host = %q, want it to contain %q", parsed.Host, tc.host)
			}
			for _, want := range tc.needQueryParams {
				if !strings.Contains(req.URL, want) {
					t.Errorf("request %q is missing %q", req.URL, want)
				}
			}
			if got := req.Header.Get("Accept"); !strings.Contains(got, "application/json") {
				t.Errorf("Accept = %q, want json", got)
			}
		})
	}
}

func TestAutocompleteParsesFixtures(t *testing.T) {
	for _, tc := range autocompleteBackends() {
		t.Run(tc.engineKey, func(t *testing.T) {
			body, err := os.ReadFile(tc.fixture)
			if err != nil {
				t.Skipf("fixture missing: %v", err)
			}
			suggester := buildAutocompleteEngine(t, tc.engineKey)

			got, err := suggester.AutocompleteResponse(context.Background(), &netx.Response{
				StatusCode: 200,
				Body:       body,
				URL:        "https://example.test/suggest",
			}, &models.SearchQuery{Query: "golang gen", PageNo: 1})
			if err != nil {
				t.Fatalf("AutocompleteResponse: %v", err)
			}
			if len(got) < 3 {
				t.Fatalf("got %d suggestions, want at least 3: %v", len(got), got)
			}
			if got[0] != tc.wantFirst {
				t.Fatalf("first suggestion = %q, want %q", got[0], tc.wantFirst)
			}
			for i, suggestion := range got {
				if strings.TrimSpace(suggestion) == "" {
					t.Errorf("suggestion %d is blank", i)
				}
			}
		})
	}
}

func TestAutocompleteRejectsEmptyQuery(t *testing.T) {
	for _, tc := range autocompleteBackends() {
		t.Run(tc.engineKey, func(t *testing.T) {
			suggester := buildAutocompleteEngine(t, tc.engineKey)
			for _, q := range []*models.SearchQuery{nil, {Query: ""}, {Query: "   "}} {
				if _, err := suggester.AutocompleteRequest(context.Background(), q); err != engine.ErrNoAutocomplete {
					t.Fatalf("empty query error = %v, want ErrNoAutocomplete", err)
				}
			}
		})
	}
}

func TestAutocompleteRejectsErrorPayload(t *testing.T) {
	suggester := buildAutocompleteEngine(t, "duckduckgo")
	_, err := suggester.AutocompleteResponse(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<!doctype html><title>blocked</title>`),
	}, &models.SearchQuery{Query: "golang", PageNo: 1})
	if err == nil {
		t.Fatal("an HTML body must not parse as suggestions")
	}
}

func TestEnginesWithoutSuggestionsSaySo(t *testing.T) {
	// An engine that has no suggestion endpoint keeps the Base behaviour.
	eng, err := engine.New(config.EngineConfig{Name: "arxiv", Engine: "arxiv", Categories: []string{"science"}})
	if err != nil {
		t.Fatalf("build arxiv: %v", err)
	}
	suggester, ok := eng.(engine.Autocomplete)
	if !ok {
		t.Fatal("every engine embeds Base, so all satisfy Autocomplete")
	}
	if _, err := suggester.AutocompleteRequest(context.Background(), &models.SearchQuery{Query: "x", PageNo: 1}); err != engine.ErrNoAutocomplete {
		t.Fatalf("error = %v, want ErrNoAutocomplete", err)
	}
}
