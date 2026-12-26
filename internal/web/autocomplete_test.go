package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
	"metasucherengine/internal/prefs"
	"metasucherengine/internal/search"
)

// Autocomplete support for the fake engine used by the HTTP tests. The search
// URL and the suggestion URL are configured separately, so a test can make one
// of them fail without touching the other.
func (f *webFakeEngine) AutocompleteRequest(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	endpoint := f.Config().ExtraStr("suggest_url", "")
	if endpoint == "" {
		return nil, engine.ErrNoAutocomplete
	}
	args := url.Values{}
	args.Set("q", q.Query)
	if q.Language != "" {
		args.Set("language", q.Language)
	}
	return netx.NewRequest(http.MethodGet, endpoint+"?"+args.Encode()), nil
}

func (f *webFakeEngine) AutocompleteResponse(ctx context.Context, resp *netx.Response, q *models.SearchQuery) ([]string, error) {
	return engine.ParseOpenSearchSuggestions(resp.Body)
}

// suggestRecorder captures what the fake suggestion endpoint was asked.
type suggestRecorder struct {
	mu    sync.Mutex
	lastQ string
	lastL string
	hits  int
}

func (s *suggestRecorder) snapshot() (string, string, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastQ, s.lastL, s.hits
}

// newAutocompleteHandler wires a server whose fake engine has suggestions
// enabled (or not, when suggestURL is empty).
func newAutocompleteHandler(t *testing.T, autocomplete string, suggestURL string, rec *suggestRecorder) http.Handler {
	t.Helper()

	searchEndpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "https://example.test/one|Alpha|snippet\n")
	}))
	t.Cleanup(searchEndpoint.Close)

	extra := map[string]any{"url": searchEndpoint.URL + "/results"}
	if suggestURL != "" {
		extra["suggest_url"] = suggestURL
	}

	cfg := config.Default()
	cfg.Server.SecretKey = prefsTestSecret
	cfg.Search.Autocomplete = autocomplete
	cfg.Engines = []config.EngineConfig{{
		Name:       "fake",
		Engine:     webFakeEngineKey,
		Shortcut:   "fk",
		Categories: []string{models.CategoryGeneral},
		Extra:      extra,
	}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}

	searcher, err := search.New(cfg, nil)
	if err != nil {
		t.Fatalf("searcher: %v", err)
	}
	srv, err := New(cfg, searcher, nil)
	if err != nil {
		t.Fatalf("server: %v", err)
	}
	return srv.Handler()
}

// suggestEndpoint is a loopback suggestion backend answering in the OpenSearch
// shape all real backends use.
func suggestEndpoint(t *testing.T, status int, body string, rec *suggestRecorder) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rec != nil {
			rec.mu.Lock()
			rec.lastQ = r.URL.Query().Get("q")
			rec.lastL = r.URL.Query().Get("language")
			rec.hits++
			rec.mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func decodeSuggestions(t *testing.T, body []byte) []string {
	t.Helper()
	var out []string
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("suggestions are not a JSON array: %v (%q)", err, string(body))
	}
	return out
}

func TestAutocompleterDisabled(t *testing.T) {
	h := newAutocompleteHandler(t, "", "", nil)

	rec := request(t, h, http.MethodGet, "/autocompleter?q=golang", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 when disabled", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want JSON", ct)
	}
}

func TestAutocompleterReturnsSuggestions(t *testing.T) {
	var r suggestRecorder
	endpoint := suggestEndpoint(t, http.StatusOK, `["golang",["golang generics","golang generic struct"]]`, &r)
	h := newAutocompleteHandler(t, "fake", endpoint, &r)

	rec := request(t, h, http.MethodGet, "/autocompleter?q=golang+gen", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	got := decodeSuggestions(t, rec.Body.Bytes())
	want := []string{"golang generics", "golang generic struct"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}

	if q, _, hits := r.snapshot(); hits != 1 || q != "golang gen" {
		t.Fatalf("backend saw hits=%d q=%q", hits, q)
	}
	if cache := rec.Header().Get("Cache-Control"); !strings.Contains(cache, "max-age") {
		t.Errorf("Cache-Control = %q, want a max-age", cache)
	}
}

func TestAutocompleterTooShortReturnsEmptyArray(t *testing.T) {
	var r suggestRecorder
	endpoint := suggestEndpoint(t, http.StatusOK, `["x",["nope"]]`, &r)
	h := newAutocompleteHandler(t, "fake", endpoint, &r)

	rec := request(t, h, http.MethodGet, "/autocompleter?q=go", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 for a short query", rec.Code)
	}
	got := decodeSuggestions(t, rec.Body.Bytes())
	if len(got) != 0 {
		t.Fatalf("got %v, want no suggestions for a short query", got)
	}
	if _, _, hits := r.snapshot(); hits != 0 {
		t.Fatalf("a short query reached the backend %d times", hits)
	}
}

func TestAutocompleterEmptyQuery(t *testing.T) {
	var r suggestRecorder
	endpoint := suggestEndpoint(t, http.StatusOK, `["x",["nope"]]`, &r)
	h := newAutocompleteHandler(t, "fake", endpoint, &r)

	rec := request(t, h, http.MethodGet, "/autocompleter", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := decodeSuggestions(t, rec.Body.Bytes()); len(got) != 0 {
		t.Fatalf("got %v, want an empty array", got)
	}
}

func TestAutocompleterUpstreamFailureDegrades(t *testing.T) {
	var r suggestRecorder
	endpoint := suggestEndpoint(t, http.StatusInternalServerError, "boom", &r)
	h := newAutocompleteHandler(t, "fake", endpoint, &r)

	rec := request(t, h, http.MethodGet, "/autocompleter?q=golang", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 even when the backend fails", rec.Code)
	}
	if got := decodeSuggestions(t, rec.Body.Bytes()); len(got) != 0 {
		t.Fatalf("got %v, want an empty array", got)
	}
}

func TestAutocompleterPassesLanguage(t *testing.T) {
	var r suggestRecorder
	endpoint := suggestEndpoint(t, http.StatusOK, `["q",["weiter"]]`, &r)
	h := newAutocompleteHandler(t, "fake", endpoint, &r)

	rec := request(t, h, http.MethodGet, "/autocompleter?q=golang&language=de", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if _, lang, _ := r.snapshot(); lang != "de" {
		t.Fatalf("backend saw language %q, want de", lang)
	}
}

func TestAutocompleterUsesStoredLanguage(t *testing.T) {
	var r suggestRecorder
	endpoint := suggestEndpoint(t, http.StatusOK, `["q",["suggestion"]]`, &r)
	h := newAutocompleteHandler(t, "fake", endpoint, &r)

	cookie := prefCookie(t, prefs.Preferences{Language: "fr", SafeSearch: prefs.UnsetSafeSearch})
	rec := request(t, h, http.MethodGet, "/autocompleter?q=golang", map[string]string{
		"Cookie": "metasucherengine_prefs=" + cookie,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if _, lang, _ := r.snapshot(); lang != "fr" {
		t.Fatalf("backend saw language %q, want fr from the cookie", lang)
	}
}

func TestConfigAdvertisesAutocomplete(t *testing.T) {
	var r suggestRecorder
	endpoint := suggestEndpoint(t, http.StatusOK, `["q",["x"]]`, &r)
	h := newAutocompleteHandler(t, "fake", endpoint, &r)

	rec := request(t, h, http.MethodGet, "/config", nil)
	var payload struct {
		Autocomplete    []string `json:"autocomplete"`
		AutocompleteMin int      `json:"autocomplete_min"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("config is not JSON: %v", err)
	}
	if len(payload.Autocomplete) != 1 || payload.Autocomplete[0] != "fake" {
		t.Fatalf("autocomplete = %v, want [fake]", payload.Autocomplete)
	}
	if payload.AutocompleteMin != 3 {
		t.Fatalf("autocomplete_min = %d, want 3", payload.AutocompleteMin)
	}
}

func TestStatsReportsSuggest(t *testing.T) {
	var r suggestRecorder
	endpoint := suggestEndpoint(t, http.StatusOK, `["q",["x"]]`, &r)
	h := newAutocompleteHandler(t, "fake", endpoint, &r)

	request(t, h, http.MethodGet, "/autocompleter?q=golang", nil)
	rec := request(t, h, http.MethodGet, "/stats", nil)

	var payload struct {
		Suggest map[string]any `json:"suggest"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("stats is not JSON: %v", err)
	}
	if enabled, ok := payload.Suggest["enabled"].(bool); !ok || !enabled {
		t.Fatalf("suggest stats = %v", payload.Suggest)
	}
}
