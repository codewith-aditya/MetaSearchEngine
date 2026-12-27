package web

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
	"metasucherengine/internal/search"
)

// webFakeEngineKey is the registry key of the fake engine used by the HTTP
// tests. The engine registry is global, so it is registered exactly once.
const webFakeEngineKey = "webtestfake"

func init() {
	engine.Register(webFakeEngineKey, func(ec config.EngineConfig) (engine.Engine, error) {
		return &webFakeEngine{Base: engine.NewBase(ec, engine.Info{
			Categories: engine.JoinCategories(models.CategoryGeneral),
			Weight:     1,
		})}, nil
	})
}

// webFakeEngine answers from a loopback endpoint and parses "url|title|content"
// lines, so the whole request/response path is exercised without leaving the
// machine.
type webFakeEngine struct {
	*engine.Base
}

func (f *webFakeEngine) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	url := f.Config().ExtraStr("url", "")
	if url == "" {
		return nil, errors.New("web fake engine has no url configured")
	}
	return netx.NewRequest(http.MethodGet, url), nil
}

func (f *webFakeEngine) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	out := &engine.Results{}
	for _, line := range strings.Split(string(resp.Body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 2 {
			continue
		}
		res := models.Result{URL: parts[0], Title: parts[1]}
		if len(parts) > 2 {
			res.Content = parts[2]
		}
		out.Add(f.Info().Name, res)
	}
	return out, nil
}

// newTestHandler wires a Server with one fake engine over a loopback endpoint.
func newTestHandler(t *testing.T) http.Handler {
	t.Helper()

	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "https://example.test/one|Alpha result|first snippet\n"+
			"https://example.test/two|Beta result|second snippet\n")
	}))
	t.Cleanup(endpoint.Close)

	cfg := config.Default()
	cfg.Engines = []config.EngineConfig{{
		Name:       "fake",
		Engine:     webFakeEngineKey,
		Shortcut:   "fk",
		Categories: []string{models.CategoryGeneral},
		Extra:      map[string]any{"url": endpoint.URL + "/results"},
	}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate config: %v", err)
	}

	searcher, err := search.New(cfg, nil)
	if err != nil {
		t.Fatalf("new searcher: %v", err)
	}
	srv, err := New(cfg, searcher, nil)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	return srv.Handler()
}

// request performs one request against the handler.
func request(t *testing.T, h http.Handler, method, target string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

type jsonSearchResult struct {
	URL     string   `json:"url"`
	Title   string   `json:"title"`
	Content string   `json:"content"`
	Engines []string `json:"engines"`
}

type jsonSearchResponse struct {
	Query           string             `json:"query"`
	NumberOfResults int                `json:"number_of_results"`
	ResultsReturned int                `json:"results_returned"`
	Results         []jsonSearchResult `json:"results"`
}

// jsonSearchPayload decodes the JSON API payload, failing on invalid JSON.
func jsonSearchPayload(t *testing.T, body []byte) jsonSearchResponse {
	t.Helper()
	var payload jsonSearchResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("response is not valid JSON: %v body: %s", err, body)
	}
	return payload
}

func TestSearchJSONFormat(t *testing.T) {
	h := newTestHandler(t)

	rec := request(t, h, http.MethodGet, "/search?q=golang&format=json", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	payload := jsonSearchPayload(t, rec.Body.Bytes())
	if payload.Query != "golang" {
		t.Errorf("query = %q, want golang", payload.Query)
	}
	if len(payload.Results) == 0 {
		t.Fatal("results array is empty, want the fake engine's hits")
	}
	// number_of_results reports what the engines found, results_returned what
	// the response carries; the per-page cap can only ever trim.
	if payload.NumberOfResults < len(payload.Results) {
		t.Errorf("number_of_results = %d, len(results) = %d", payload.NumberOfResults, len(payload.Results))
	}
	if payload.ResultsReturned != len(payload.Results) {
		t.Errorf("results_returned = %d, len(results) = %d", payload.ResultsReturned, len(payload.Results))
	}
	for i, res := range payload.Results {
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("results[%d].url = %q, want it to start with http", i, res.URL)
		}
		if res.Title == "" {
			t.Errorf("results[%d].title is empty", i)
		}
		if len(res.Engines) == 0 || res.Engines[0] != "fake" {
			t.Errorf("results[%d].engines = %v, want [fake]", i, res.Engines)
		}
	}

	// Content negotiation: an Accept header selects the format when no format
	// parameter is given.
	negotiated := request(t, h, http.MethodGet, "/search?q=golang", map[string]string{"Accept": "application/json"})
	if negotiated.Code != http.StatusOK {
		t.Fatalf("negotiated status = %d, want 200", negotiated.Code)
	}
	if ct := negotiated.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("negotiated Content-Type = %q, want application/json", ct)
	}
}

func TestSearchCSVFormat(t *testing.T) {
	h := newTestHandler(t)

	rec := request(t, h, http.MethodGet, "/search?q=golang&format=csv", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Errorf("Content-Type = %q, want text/csv", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "results.csv") {
		t.Errorf("Content-Disposition = %q, want a results.csv attachment", cd)
	}

	records, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("response is not valid CSV: %v\nbody: %s", err, rec.Body.String())
	}
	if len(records) < 2 {
		t.Fatalf("got %d CSV records, want a header and at least one result", len(records))
	}
	wantHeader := []string{"title", "url", "content", "engines"}
	if strings.Join(records[0], ",") != strings.Join(wantHeader, ",") {
		t.Errorf("header = %v, want %v", records[0], wantHeader)
	}
	for i, row := range records[1:] {
		if len(row) != len(wantHeader) {
			t.Errorf("row %d has %d columns, want %d", i, len(row), len(wantHeader))
			continue
		}
		if !strings.HasPrefix(row[1], "http") {
			t.Errorf("row %d url = %q, want it to start with http", i, row[1])
		}
		if row[0] == "" {
			t.Errorf("row %d has an empty title", i)
		}
	}
}

func TestSearchRSSFormat(t *testing.T) {
	h := newTestHandler(t)

	rec := request(t, h, http.MethodGet, "/search?q=golang&format=rss", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/rss+xml") {
		t.Errorf("Content-Type = %q, want application/rss+xml", ct)
	}

	var feed struct {
		XMLName xml.Name `xml:"rss"`
		Channel struct {
			Title string `xml:"title"`
			Items []struct {
				Title string `xml:"title"`
				Link  string `xml:"link"`
				GUID  string `xml:"guid"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(rec.Body.Bytes(), &feed); err != nil {
		t.Fatalf("response is not valid RSS: %v\nbody: %s", err, rec.Body.String())
	}
	if feed.XMLName.Local != "rss" {
		t.Errorf("root element = %q, want rss", feed.XMLName.Local)
	}
	if len(feed.Channel.Items) == 0 {
		t.Fatal("feed has no items, want the fake engine's hits")
	}
	for i, item := range feed.Channel.Items {
		if !strings.HasPrefix(item.Link, "http") {
			t.Errorf("item %d link = %q, want it to start with http", i, item.Link)
		}
		if item.Title == "" {
			t.Errorf("item %d title is empty", i)
		}
		if item.GUID != item.Link {
			t.Errorf("item %d guid = %q, want the link %q", i, item.GUID, item.Link)
		}
	}
}

func TestSearchRejectsDisabledFormat(t *testing.T) {
	h := newTestHandler(t)

	rec := request(t, h, http.MethodGet, "/search?q=golang&format=xml", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 for a format the instance does not serve", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "not enabled") {
		t.Errorf("body does not explain the refusal: %s", rec.Body.String())
	}
}

func TestSearchRejectsInvalidParameters(t *testing.T) {
	tests := []struct {
		name   string
		target string
		code   int
	}{
		{name: "non numeric pageno", target: "/search?q=x&pageno=abc", code: http.StatusBadRequest},
		{name: "pageno above the limit", target: "/search?q=x&pageno=99", code: http.StatusBadRequest},
		{name: "unknown time range", target: "/search?q=x&time_range=decade", code: http.StatusBadRequest},
		{name: "unknown category", target: "/search?q=x&category=nope", code: http.StatusBadRequest},
		{name: "unknown engine", target: "/search?q=x&engines=nope", code: http.StatusBadRequest},
		{name: "bangs only", target: "/search?q=%21week", code: http.StatusBadRequest},
	}

	h := newTestHandler(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := request(t, h, http.MethodGet, tt.target, nil)
			if rec.Code != tt.code {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tt.code, rec.Body.String())
			}
		})
	}
}

func TestHomePage(t *testing.T) {
	h := newTestHandler(t)

	rec := request(t, h, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{"metasucherengine", "Search the web", "1 engines"} {
		if !strings.Contains(body, want) {
			t.Errorf("home page does not mention %q", want)
		}
	}

	// A search request without q renders the home page instead of failing.
	empty := request(t, h, http.MethodGet, "/search", nil)
	if empty.Code != http.StatusOK {
		t.Fatalf("/search without q: status = %d, want 200", empty.Code)
	}
	if ct := empty.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Errorf("/search without q: Content-Type = %q, want text/html", ct)
	}
}

func TestSearchHTMLPage(t *testing.T) {
	h := newTestHandler(t)

	rec := request(t, h, http.MethodGet, "/search?q=golang", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"Alpha result", "example.test", "results"} {
		if !strings.Contains(body, want) {
			t.Errorf("HTML page does not contain %q", want)
		}
	}
}

func TestHealthz(t *testing.T) {
	h := newTestHandler(t)

	rec := request(t, h, http.MethodGet, "/healthz", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var payload map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	if payload["status"] != "ok" {
		t.Errorf("status field = %q, want ok", payload["status"])
	}
}

func TestConfigEndpointListsEngines(t *testing.T) {
	h := newTestHandler(t)

	rec := request(t, h, http.MethodGet, "/config", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	var payload struct {
		InstanceName     string   `json:"instance_name"`
		Categories       []string `json:"categories"`
		Formats          []string `json:"formats"`
		ResultsPerPage   int      `json:"results_per_page"`
		ResultsPerDomain int      `json:"results_per_domain"`
		Engines          []struct {
			Name       string   `json:"name"`
			Shortcut   string   `json:"shortcut"`
			Categories []string `json:"categories"`
			Weight     float64  `json:"weight"`
		} `json:"engines"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	if payload.InstanceName != "metasucherengine" {
		t.Errorf("instance_name = %q, want metasucherengine", payload.InstanceName)
	}
	if payload.ResultsPerPage != 100 {
		t.Errorf("results_per_page = %d, want the default 100", payload.ResultsPerPage)
	}
	if payload.ResultsPerDomain != 2 {
		t.Errorf("results_per_domain = %d, want the default 2", payload.ResultsPerDomain)
	}
	if len(payload.Engines) != 1 {
		t.Fatalf("engines = %+v, want the one fake engine", payload.Engines)
	}
	eng := payload.Engines[0]
	if eng.Name != "fake" || eng.Shortcut != "fk" {
		t.Errorf("engine = %+v, want name fake and shortcut fk", eng)
	}
	if len(eng.Categories) != 1 || eng.Categories[0] != "general" {
		t.Errorf("engine categories = %v, want [general]", eng.Categories)
	}
	if eng.Weight != 1 {
		t.Errorf("engine weight = %v, want 1", eng.Weight)
	}
	if !strings.Contains(strings.Join(payload.Formats, ","), "json") {
		t.Errorf("formats = %v, want json to be listed", payload.Formats)
	}
	if !strings.Contains(strings.Join(payload.Categories, ","), "general") {
		t.Errorf("categories = %v, want general to be listed", payload.Categories)
	}
}

func TestStatsEndpointCountsSearches(t *testing.T) {
	h := newTestHandler(t)

	if rec := request(t, h, http.MethodGet, "/search?q=golang&format=json", nil); rec.Code != http.StatusOK {
		t.Fatalf("search status = %d, want 200", rec.Code)
	}

	rec := request(t, h, http.MethodGet, "/stats", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var payload struct {
		Queries int64 `json:"queries"`
		Engines map[string]struct {
			Requests int64 `json:"requests"`
			Results  int64 `json:"results"`
			Errors   int64 `json:"errors"`
		} `json:"engines"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	if payload.Queries != 1 {
		t.Errorf("queries = %d, want 1", payload.Queries)
	}
	stat, ok := payload.Engines["fake"]
	if !ok {
		t.Fatalf("engines = %v, want the fake engine", payload.Engines)
	}
	if stat.Requests != 1 || stat.Results != 2 || stat.Errors != 0 {
		t.Errorf("fake engine stats = %+v, want 1 request, 2 results, 0 errors", stat)
	}
}

func TestUnknownPathReturns404(t *testing.T) {
	h := newTestHandler(t)

	rec := request(t, h, http.MethodGet, "/no-such-page", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (body: %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "not found") && !strings.Contains(rec.Body.String(), "Not found") {
		t.Errorf("body does not explain the 404: %s", rec.Body.String())
	}
}

func TestSecurityHeaders(t *testing.T) {
	targets := []string{
		"/",
		"/search?q=golang&format=json",
		"/healthz",
		"/config",
	}

	h := newTestHandler(t)
	for _, target := range targets {
		t.Run(target, func(t *testing.T) {
			rec := request(t, h, http.MethodGet, target, nil)
			if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
			}
			csp := rec.Header().Get("Content-Security-Policy")
			if !strings.Contains(csp, "default-src 'self'") {
				t.Errorf("Content-Security-Policy = %q, want default-src 'self'", csp)
			}
			if strings.Contains(csp, "unsafe-inline") {
				t.Errorf("Content-Security-Policy allows inline code: %q", csp)
			}
			if got := rec.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
				t.Errorf("X-Frame-Options = %q, want SAMEORIGIN", got)
			}
			if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
				t.Errorf("Referrer-Policy = %q, want no-referrer", got)
			}
		})
	}
}

func TestRobotsAndOpenSearch(t *testing.T) {
	h := newTestHandler(t)

	robots := request(t, h, http.MethodGet, "/robots.txt", nil)
	if robots.Code != http.StatusOK {
		t.Fatalf("/robots.txt status = %d, want 200", robots.Code)
	}
	if !strings.Contains(robots.Body.String(), "Disallow: /search") {
		t.Errorf("/robots.txt does not disallow /search:\n%s", robots.Body.String())
	}

	osd := request(t, h, http.MethodGet, "/opensearch.xml", nil)
	if osd.Code != http.StatusOK {
		t.Fatalf("/opensearch.xml status = %d, want 200", osd.Code)
	}
	if ct := osd.Header().Get("Content-Type"); !strings.Contains(ct, "opensearchdescription") {
		t.Errorf("/opensearch.xml Content-Type = %q", ct)
	}
	for _, want := range []string{"<OpenSearchDescription", "searchTerms"} {
		if !strings.Contains(osd.Body.String(), want) {
			t.Errorf("/opensearch.xml does not contain %q", want)
		}
	}
}
