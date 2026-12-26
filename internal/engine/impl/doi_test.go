package impl

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// doiCrossrefFixtureEndpoint is the URL the saved Crossref payload came from:
// the single work 10.1038/s41586-020-2649-2, whose abstract is JATS.
const doiCrossrefFixtureEndpoint = "https://api.crossref.org/works/10.1038/s41586-020-2649-2"

// doiHandleFixtureEndpoint is the URL the saved handle payload came from: the
// handle system's answer for 10.1038/nature12373.
const doiHandleFixtureEndpoint = "https://doi.org/api/handles/10.1038/nature12373"

func doiTestEngine(t *testing.T, extra map[string]any) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "doi", Engine: "doi", Extra: extra})
	if err != nil {
		t.Fatalf("engine.New(doi): %v", err)
	}
	return eng
}

func TestDOIRequestShapes(t *testing.T) {
	cases := []struct {
		name    string
		extra   map[string]any
		query   string
		page    int
		wantNil bool
		wantURL string
	}{
		{
			name:    "bare DOI goes to Crossref",
			query:   "10.1038/nature12373",
			page:    1,
			wantURL: "https://api.crossref.org/works/10.1038/nature12373",
		},
		{
			name:    "doi: prefix",
			query:   "doi:10.1038/nature12373",
			page:    1,
			wantURL: "https://api.crossref.org/works/10.1038/nature12373",
		},
		{
			name:    "upper case prefix with a space",
			query:   "DOI: 10.1038/nature12373",
			page:    1,
			wantURL: "https://api.crossref.org/works/10.1038/nature12373",
		},
		{
			name:    "resolver URL",
			query:   "https://doi.org/10.1038/nature12373",
			page:    1,
			wantURL: "https://api.crossref.org/works/10.1038/nature12373",
		},
		{
			name:    "dx.doi.org URL",
			query:   "http://dx.doi.org/10.1038/nature12373",
			page:    1,
			wantURL: "https://api.crossref.org/works/10.1038/nature12373",
		},
		{
			name:    "DOI embedded in a pasted citation",
			query:   "Nanometre-scale thermometry 10.1038/nature12373.",
			page:    1,
			wantURL: "https://api.crossref.org/works/10.1038/nature12373",
		},
		{
			name:    "SICI punctuation survives escaping",
			query:   "10.1016/S0140-6736(20)30183-5",
			page:    1,
			wantURL: "https://api.crossref.org/works/10.1016/S0140-6736(20)30183-5",
		},
		{
			name:    "DataCite prefix asks the handle system",
			query:   "10.5281/zenodo.1000000",
			page:    1,
			wantURL: "https://doi.org/api/handles/10.5281/zenodo.1000000",
		},
		{
			name:    "resolver handle forces the handle system",
			extra:   map[string]any{"resolver": "handle"},
			query:   "10.1038/nature12373",
			page:    1,
			wantURL: "https://doi.org/api/handles/10.1038/nature12373",
		},
		{
			name:    "resolver crossref forces Crossref",
			extra:   map[string]any{"resolver": "crossref"},
			query:   "10.5281/zenodo.1000000",
			page:    1,
			wantURL: "https://api.crossref.org/works/10.5281/zenodo.1000000",
		},
		{
			name:    "mailto reaches the Crossref polite pool",
			extra:   map[string]any{"mailto": "ops@example.org"},
			query:   "10.1038/nature12373",
			page:    1,
			wantURL: "https://api.crossref.org/works/10.1038/nature12373?mailto=ops%40example.org",
		},
		{name: "page 2 of a single document", query: "10.1038/nature12373", page: 2, wantNil: true},
		{name: "prose without an identifier", query: "transformer architecture", page: 1, wantNil: true},
		{name: "a URL that is not a resolver", query: "https://example.org/paper/10.1038/x", page: 1, wantNil: true},
		{name: "empty query", query: "   ", page: 1, wantNil: true},
		{name: "no suffix", query: "10.12345/", page: 1, wantNil: true},
	}

	for _, tc := range cases {
		eng := doiTestEngine(t, tc.extra)
		req, err := eng.Request(context.Background(), &models.SearchQuery{Query: tc.query, PageNo: tc.page})
		if err != nil {
			t.Errorf("%s: Request: %v", tc.name, err)
			continue
		}
		if tc.wantNil {
			if req != nil {
				t.Errorf("%s: Request = %q, want nil so the engine is skipped", tc.name, req.URL)
			}
			continue
		}
		if req == nil {
			t.Errorf("%s: Request returned nil, want %q", tc.name, tc.wantURL)
			continue
		}
		if req.URL != tc.wantURL {
			t.Errorf("%s: URL = %q, want %q", tc.name, req.URL, tc.wantURL)
		}
		if got := req.Header.Get("Accept"); got != "application/json" {
			t.Errorf("%s: Accept = %q, want application/json", tc.name, got)
		}
	}
}

func TestDOIResponseCrossref(t *testing.T) {
	body, err := os.ReadFile("testdata/doi.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	out, err := doiTestEngine(t, nil).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        doiCrossrefFixtureEndpoint,
		Body:       body,
	}, &models.SearchQuery{Query: "10.1038/s41586-020-2649-2", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("got %d results, want exactly 1", len(out.Results))
	}

	res := out.Results[0]
	if want := "Array programming with NumPy"; res.Title != want {
		t.Errorf("title = %q, want %q", res.Title, want)
	}
	// The publisher landing page is preferred over the doi.org link.
	if want := "https://www.nature.com/articles/s41586-020-2649-2"; res.URL != want {
		t.Errorf("URL = %q, want %q", res.URL, want)
	}
	if res.Engine != "doi" {
		t.Errorf("engine = %q, want doi", res.Engine)
	}
	if res.PublishedDate == nil || res.PublishedDate.Year() != 2020 || res.PublishedDate.Month() != time.September || res.PublishedDate.Day() != 16 {
		t.Errorf("published date = %v, want 2020-09-16", res.PublishedDate)
	}

	// The abstract is JATS: the tags and the "Abstract" heading must be gone.
	for _, unwanted := range []string{"<", ">", "jats"} {
		if strings.Contains(res.Content, unwanted) {
			t.Errorf("snippet still carries markup (%q): %q", unwanted, res.Content)
		}
	}
	if !strings.HasPrefix(res.Content, "Array programming provides a powerful, compact and expressive syntax") {
		t.Errorf("snippet = %q, want the flattened abstract", res.Content)
	}
	if strings.HasPrefix(res.Content, "Abstract") {
		t.Errorf("snippet still starts with the JATS heading: %q", res.Content)
	}
	if len([]rune(res.Content)) > doiSnippet+1 { // +1 for the ellipsis
		t.Errorf("snippet is %d runes, want at most %d", len([]rune(res.Content)), doiSnippet)
	}

	for key, want := range map[string]string{
		"doi":       "10.1038/s41586-020-2649-2",
		"resolver":  "crossref",
		"type":      "journal-article",
		"publisher": "Springer Science and Business Media LLC",
		"year":      "2020",
		"author":    "Charles R. Harris, K. Jarrod Millman, Stéfan J. van der Walt et al.",
	} {
		if got := res.Metadata[key]; got != want {
			t.Errorf("metadata %s = %q, want %q", key, got, want)
		}
	}
}

func TestDOIResponseHandle(t *testing.T) {
	body, err := os.ReadFile("testdata/doi_handle.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	out, err := doiTestEngine(t, map[string]any{"resolver": "handle"}).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        doiHandleFixtureEndpoint,
		Body:       body,
	}, &models.SearchQuery{Query: "10.1038/nature12373", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("got %d results, want exactly 1", len(out.Results))
	}

	res := out.Results[0]
	if want := "https://www.nature.com/articles/nature12373"; res.URL != want {
		t.Errorf("URL = %q, want %q", res.URL, want)
	}
	if want := "DOI 10.1038/nature12373"; res.Title != want {
		t.Errorf("title = %q, want %q", res.Title, want)
	}
	if !strings.Contains(res.Content, "handle system") {
		t.Errorf("snippet = %q, want it to name the handle system", res.Content)
	}
	if got, want := res.Metadata["resolver"], "handle"; got != want {
		t.Errorf("metadata resolver = %q, want %q", got, want)
	}
	if got, want := res.Metadata["doi"], "10.1038/nature12373"; got != want {
		t.Errorf("metadata doi = %q, want %q", got, want)
	}
	if res.PublishedDate != nil {
		t.Errorf("published date = %v, want none: the handle system carries no metadata", res.PublishedDate)
	}
}

// TestDOIHandleValues covers the handle payload shapes that are easy to break:
// a value whose data is an object (HS_ADMIN), no URL value at all, and a
// resolver error code.
func TestDOIHandleValues(t *testing.T) {
	const objectValue = `{"responseCode":1,"handle":"10.1038/x","values":[` +
		`{"index":100,"type":"HS_ADMIN","data":{"format":"admin","value":{"handle":"0.na/10.1038","index":200,"permissions":"111111110010"}},"ttl":86400}]}`

	out, err := doiTestEngine(t, nil).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(objectValue),
	}, &models.SearchQuery{Query: "10.1038/x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("got %d results, want 1", len(out.Results))
	}
	if want := "https://doi.org/10.1038/x"; out.Results[0].URL != want {
		t.Errorf("URL = %q, want the resolver fallback %q", out.Results[0].URL, want)
	}

	const notFound = `{"responseCode":100,"message":"HandleException (SERVICE_NOT_FOUND)","handle":"10.9999/x"}`
	if _, err := doiTestEngine(t, nil).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(notFound),
	}, &models.SearchQuery{Query: "10.9999/x"}); err == nil || !strings.Contains(err.Error(), "code 100") {
		t.Errorf("error = %v, want it to report the handle code", err)
	}

	// Neither a Crossref work nor a handle answer.
	if _, err := doiTestEngine(t, nil).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"unexpected":true}`),
	}, &models.SearchQuery{Query: "10.1038/x"}); err == nil || !strings.Contains(err.Error(), "unrecognised payload") {
		t.Errorf("error = %v, want an unrecognised payload error", err)
	}
}

// TestDOICrossrefFallbacks covers a work without a title, without a landing
// page and without an abstract.
func TestDOICrossrefFallbacks(t *testing.T) {
	out, err := doiTestEngine(t, nil).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"status":"ok","message":{"DOI":"10.1234/bare"}}`),
	}, &models.SearchQuery{Query: "10.1234/bare"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("got %d results, want 1", len(out.Results))
	}
	res := out.Results[0]
	if want := "DOI 10.1234/bare"; res.Title != want {
		t.Errorf("title = %q, want %q", res.Title, want)
	}
	if want := "https://doi.org/10.1234/bare"; res.URL != want {
		t.Errorf("URL = %q, want the resolver URL %q", res.URL, want)
	}
	if res.Content == "" {
		t.Error("snippet is empty, want the DOI as text")
	}
}

// TestDOIExtract covers the accepted identifier forms directly.
func TestDOIExtract(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"10.1038/nature12373", "10.1038/nature12373", true},
		{"  doi:10.1038/nature12373 ", "10.1038/nature12373", true},
		{"info:doi/10.1038/nature12373", "10.1038/nature12373", true},
		{"urn:doi:10.1038/nature12373", "10.1038/nature12373", true},
		{"https://doi.org/10.1038/nature12373?utm_source=x", "10.1038/nature12373", true},
		{"https://www.doi.org/10.1038/nature12373", "10.1038/nature12373", true},
		{"see 10.1093/mind/LIX.236.433, p. 5", "10.1093/mind/LIX.236.433", true},
		{"10.1038", "", false},
		{"10.12345/", "", false},
		{"doi:", "", false},
		{"10.12/shortregistrant", "", false}, // registrant codes need four digits
		{"transformer", "", false},
		{"", "", false},
		{"https://arxiv.org/abs/1810.04805", "", false},
	}
	for _, tc := range cases {
		got, ok := doiExtract(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("doiExtract(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

// TestDOIEscape checks the path escaping that keeps DOIs readable and valid.
func TestDOIEscape(t *testing.T) {
	cases := []struct{ in, want string }{
		{"10.1038/nature12373", "10.1038/nature12373"},
		{"10.1016/S0140-6736(20)30183-5", "10.1016/S0140-6736(20)30183-5"},
		{"10.1002/(SICI)1097-4571(199806)49:8<693::AID-ASI5>3.0.CO;2-J", "10.1002/(SICI)1097-4571(199806)49:8%3C693::AID-ASI5%3E3.0.CO;2-J"},
		{"10.1234/a b", "10.1234/a%20b"},
	}
	for _, tc := range cases {
		if got := doiEscape(tc.in); got != tc.want {
			t.Errorf("doiEscape(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestDOICitation covers the citation line and the author line for a work that
// carries no abstract.
func TestDOICitation(t *testing.T) {
	work := doiCrossrefWork{
		Title:          []string{"A study of things"},
		ContainerTitle: []string{"Journal of Tests"},
		Author: []doiAuthor{
			{Given: "Ada", Family: "Lovelace"},
			{Given: "Alan", Family: "Turing"},
			{Given: "Grace", Family: "Hopper"},
			{Given: "Edsger", Family: "Dijkstra"},
		},
		Issued: doiDateParts{DateParts: [][]int{{1999, 4, 5}}},
	}

	if got, want := doiAuthorLine(work), "Ada Lovelace, Alan Turing, Grace Hopper et al."; got != want {
		t.Errorf("doiAuthorLine() = %q, want %q", got, want)
	}
	if got, want := doiCitation(work), "Ada Lovelace, Alan Turing, Grace Hopper et al. · Journal of Tests · 1999"; got != want {
		t.Errorf("doiCitation() = %q, want %q", got, want)
	}
	if date := doiCrossrefDate(work); date == nil || date.Year() != 1999 || date.Month() != time.April || date.Day() != 5 {
		t.Errorf("doiCrossrefDate() = %v, want 1999-04-05", date)
	}

	// Organisations fill "name" instead of given/family.
	org := doiCrossrefWork{Author: []doiAuthor{{Name: "Crossref Metadata Consortium"}}}
	if got, want := doiAuthorLine(org), "Crossref Metadata Consortium"; got != want {
		t.Errorf("organisation author = %q, want %q", got, want)
	}

	// An abstract without the JATS heading keeps its text.
	if got, want := doiAbstract("<jats:p>Dose &amp; response</jats:p>"), "Dose & response"; got != want {
		t.Errorf("doiAbstract() = %q, want %q", got, want)
	}
}

// TestDOILive resolves two real DOIs. It is skipped unless METASUCHERENGINE_LIVE_TESTS=1
// so that `go test ./...` stays offline; the first goes through Crossref, the
// second through the handle system.
func TestDOILive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live registries")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()

	for _, tc := range []struct {
		query string
		extra map[string]any
	}{
		{"10.1038/s41586-020-2649-2", nil},
		{"10.48550/arXiv.2103.00112", nil}, // DataCite prefix: the handle system answers
	} {
		eng := doiTestEngine(t, tc.extra)
		q := &models.SearchQuery{Query: tc.query, PageNo: 1}
		req, err := eng.Request(ctx, q)
		if err != nil {
			t.Fatalf("%s: Request: %v", tc.query, err)
		}
		resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
		if err != nil {
			t.Fatalf("%s: live GET %s: %v", tc.query, req.URL, err)
		}
		out, err := eng.Response(ctx, resp, q)
		if err != nil {
			t.Fatalf("%s: Response: %v", tc.query, err)
		}
		if len(out.Results) != 1 {
			t.Fatalf("%s: got %d results, want 1", tc.query, len(out.Results))
		}
		res := out.Results[0]
		if !strings.HasPrefix(res.URL, "http") || res.Title == "" {
			t.Fatalf("%s: incomplete result: %+v", tc.query, res)
		}
		t.Logf("%s -> %q (%s)", tc.query, res.Title, res.URL)
	}
}
