package impl

import (
	"context"
	"fmt"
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

// europepmcFixtureEndpoint is the URL the saved lite payload came from: page 1
// of the query "crispr" with pageSize=10 and resultType=lite.
const europepmcFixtureEndpoint = "https://www.ebi.ac.uk/europepmc/webservices/rest/search?query=crispr&format=json&pageSize=10&page=1&resultType=lite"

func europepmcTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "europepmc", Engine: "europepmc"})
	if err != nil {
		t.Fatalf("engine.New(europepmc): %v", err)
	}
	return eng
}

func TestEuropePMCRequest(t *testing.T) {
	eng := europepmcTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "  crispr ", PageNo: 3})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for a supported page")
	}

	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request URL %q: %v", req.URL, err)
	}
	if got, want := parsed.Host, "www.ebi.ac.uk"; got != want {
		t.Errorf("host = %q, want %q", got, want)
	}
	if got, want := parsed.Path, "/europepmc/webservices/rest/search"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	params := parsed.Query()
	for key, want := range map[string]string{
		"query":      "crispr",
		"format":     "json",
		"resultType": "lite",
		"page":       "3",
		// The endpoint drops page, so page N asks for N windows of 25.
		"pageSize": "75",
	} {
		if got := params.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if got := req.Header.Get("Accept"); got != "application/json" {
		t.Errorf("Accept = %q, want application/json", got)
	}

	for _, tc := range []struct {
		name string
		q    *models.SearchQuery
	}{
		{"empty query", &models.SearchQuery{Query: "  ", PageNo: 1}},
		{"page beyond the limit", &models.SearchQuery{Query: "crispr", PageNo: europepmcMaxPage + 1}},
	} {
		req, err := eng.Request(context.Background(), tc.q)
		if err != nil {
			t.Errorf("%s: Request: %v", tc.name, err)
		}
		if req != nil {
			t.Errorf("%s: Request = %q, want nil so the engine is skipped", tc.name, req.URL)
		}
	}
}

func TestEuropePMCResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/europepmc.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	out, err := europepmcTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        europepmcFixtureEndpoint,
		Body:       body,
	}, &models.SearchQuery{Query: "crispr", PageNo: 1})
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
		if !strings.HasPrefix(res.URL, "https://europepmc.org/") && !strings.HasPrefix(res.URL, "https://doi.org/") {
			t.Errorf("result %d URL %q does not point at Europe PMC", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d has no snippet", i)
		}
		if len([]rune(res.Content)) > europepmcSnippet+1 { // +1 for the ellipsis
			t.Errorf("result %d snippet is %d runes, want at most %d", i, len([]rune(res.Content)), europepmcSnippet)
		}
		if strings.Contains(res.Content, "<") {
			t.Errorf("result %d snippet still carries markup: %q", i, res.Content)
		}
		if res.Engine != "europepmc" {
			t.Errorf("result %d engine = %q, want europepmc", i, res.Engine)
		}
	}

	first := out.Results[0]
	if want := "Synthetic Biology Tools and Strategies for Microbial Cell Factory Construction"; first.Title != want {
		t.Errorf("first title = %q, want %q (trailing period trimmed)", first.Title, want)
	}
	if want := "https://europepmc.org/article/MED/42888301"; first.URL != want {
		t.Errorf("first URL = %q, want %q", first.URL, want)
	}
	// resultType=lite carries no abstract, so the snippet is the citation line.
	if want := "Adv Biochem Eng Biotechnol · 2027 · Jiang J, Zhang X, Zhang L, Tan GY"; first.Content != want {
		t.Errorf("first snippet = %q, want %q", first.Content, want)
	}
	if first.PublishedDate == nil || first.PublishedDate.Year() != 2027 || first.PublishedDate.Month() != time.August {
		t.Errorf("first published date = %v, want 2027-08-02", first.PublishedDate)
	}
	if got, want := first.Metadata["pmid"], "42888301"; got != want {
		t.Errorf("first metadata pmid = %q, want %q", got, want)
	}
	if got, want := first.Metadata["doi"], "10.1007/10_2026_363"; got != want {
		t.Errorf("first metadata doi = %q, want %q", got, want)
	}
	if got, want := first.Metadata["journal"], "Adv Biochem Eng Biotechnol"; got != want {
		t.Errorf("first metadata journal = %q, want %q", got, want)
	}

	// The fourth record is a PMC record: no pmid, no doi, so the source and the
	// record id build the link.
	var pmc *models.Result
	for i := range out.Results {
		if out.Results[i].URL == "https://europepmc.org/article/PMC/PMC13862441" {
			pmc = &out.Results[i]
			break
		}
	}
	if pmc == nil {
		t.Fatalf("no result links to the PMC record; got %v", europepmcResultURLs(out.Results))
	}
	if got := pmc.Metadata["source"]; got != "PMC" {
		t.Errorf("PMC record metadata source = %q, want PMC", got)
	}
	if _, ok := pmc.Metadata["pmid"]; ok {
		t.Errorf("PMC record should not claim a pmid: %v", pmc.Metadata)
	}
}

// TestEuropePMCWindow checks the client side paging window: the endpoint
// ignores "page", so page N is cut out of the over-fetched answer.
func TestEuropePMCWindow(t *testing.T) {
	eng := europepmcTestEngine(t)

	parts := make([]string, 0, 30)
	for i := 0; i < 30; i++ {
		parts = append(parts, fmt.Sprintf(
			`{"id":"%d","source":"MED","pmid":"%d","title":"Record %02d.","authorString":"Doe J.","journalTitle":"J Test","pubYear":"2024","firstPublicationDate":"2024-05-06"}`,
			1000+i, 1000+i, i))
	}
	body := []byte(`{"hitCount":30,"resultList":{"result":[` + strings.Join(parts, ",") + `]}}`)

	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "records", PageNo: 2})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != europepmcPageSize-20 {
		t.Fatalf("page 2 gave %d results, want %d (records 25..29)", len(out.Results), europepmcPageSize-20)
	}
	if got, want := out.Results[0].Title, "Record 25"; got != want {
		t.Errorf("page 2 first title = %q, want %q", got, want)
	}
	if got, want := out.Results[len(out.Results)-1].Title, "Record 29"; got != want {
		t.Errorf("page 2 last title = %q, want %q", got, want)
	}

	// A page beyond the fetched window yields nothing rather than a repeat.
	out, err = eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "records", PageNo: 3})
	if err != nil {
		t.Fatalf("Response (page 3): %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("page 3 gave %d results, want none", len(out.Results))
	}
}

// TestEuropePMCCoreAbstract exercises the abstract path on a saved
// resultType=core record, whose abstractText starts with "<h4>Purpose of
// review</h4>" and carries six tags.
func TestEuropePMCCoreAbstract(t *testing.T) {
	body, err := os.ReadFile("testdata/europepmc_core.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	out, err := europepmcTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
	}, &models.SearchQuery{Query: "gut microbiome", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("got %d results, want 1", len(out.Results))
	}

	res := out.Results[0]
	if strings.Contains(res.Content, "<") || strings.Contains(res.Content, ">") {
		t.Errorf("snippet still carries markup: %q", res.Content)
	}
	if !strings.HasPrefix(res.Content, "Purpose of review The gut microbiome") {
		t.Errorf("snippet = %q, want the flattened JATS heading followed by the text", res.Content)
	}
	if len([]rune(res.Content)) > europepmcSnippet+1 {
		t.Errorf("snippet is %d runes, want at most %d", len([]rune(res.Content)), europepmcSnippet)
	}
	if want := "https://europepmc.org/article/MED/43109541"; res.URL != want {
		t.Errorf("URL = %q, want %q", res.URL, want)
	}
	// resultType=core nests the journal under journalInfo.journal.title.
	if got, want := res.Metadata["journal"], "Current opinion in critical care"; got != want {
		t.Errorf("metadata journal = %q, want %q", got, want)
	}
}

// TestEuropePMCPlain covers the tag and entity handling directly, including a
// double escaped tag and a multi-byte cap.
func TestEuropePMCPlain(t *testing.T) {
	cases := []struct{ in, want string }{
		{"<h4>Background</h4>Dose &amp; time", "Background Dose & time"},
		{"&lt;b&gt;bold&lt;/b&gt; text", "bold text"},
		{"<jats:p>\n  line   one\n</jats:p><jats:sup>1</jats:sup>", "line one 1"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := europepmcPlain(tc.in); got != tc.want {
			t.Errorf("europepmcPlain(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// The cap counts runes, not bytes.
	long := strings.Repeat("é", europepmcSnippet+50)
	clipped := europepmcClip(long, europepmcSnippet)
	if want := europepmcSnippet + 1; len([]rune(clipped)) != want {
		t.Errorf("europepmcClip length = %d runes, want %d", len([]rune(clipped)), want)
	}
	if !strings.HasSuffix(clipped, "…") {
		t.Errorf("europepmcClip = %q, want an ellipsis", clipped)
	}
}

// TestEuropePMCPayload covers the malformed answer case.
func TestEuropePMCPayload(t *testing.T) {
	_, err := europepmcTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte("<html>not json</html>"),
	}, &models.SearchQuery{Query: "crispr"})
	if err == nil || !strings.Contains(err.Error(), "europepmc: parse error") {
		t.Errorf("error = %v, want a parse error naming the engine", err)
	}
}

// TestEuropePMCLive queries the real API. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and deterministic.
func TestEuropePMCLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live Europe PMC API")
	}
	eng := europepmcTestEngine(t)
	q := &models.SearchQuery{Query: "crispr", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("live GET %s: %v", req.URL, err)
	}

	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("europepmc live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}

// europepmcResultURLs collects the URLs of a result list for failure messages.
func europepmcResultURLs(results []models.Result) []string {
	urls := make([]string, 0, len(results))
	for _, res := range results {
		urls = append(urls, res.URL)
	}
	return urls
}
