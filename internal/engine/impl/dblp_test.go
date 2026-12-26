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

// dblpFixtureEndpoint is the URL the saved payload documents: page 1 of the
// query "transformer" against https://dblp.org/search/publ/api?format=json.
//
// The fixture is written from DBLP's documented JSON schema rather than
// captured, because dblp.org answers every request from the development host
// with its Anubis proof-of-work gate (HTTP 202 and an HTML challenge for a
// browser identity, HTTP 500 for a tool identity) — the API payload itself
// could not be fetched. The three shapes that gate the parser are all present:
// authors as an array, authors as a bare object, and venue as an array.
const dblpFixtureEndpoint = "https://dblp.org/search/publ/api?q=transformer&format=json&h=30&f=0"

func dblpTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "dblp", Engine: "dblp"})
	if err != nil {
		t.Fatalf("engine.New(dblp): %v", err)
	}
	return eng
}

func TestDBLPRequest(t *testing.T) {
	eng := dblpTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "  transformer ", PageNo: 3})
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
	if got, want := parsed.Host, "dblp.org"; got != want {
		t.Errorf("host = %q, want %q", got, want)
	}
	if got, want := parsed.Path, "/search/publ/api"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	params := parsed.Query()
	for key, want := range map[string]string{
		"q":      "transformer",
		"format": "json",
		"h":      "30",
		"f":      "60", // page 3 starts at (3-1)*30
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
		{"empty query", &models.SearchQuery{Query: "   ", PageNo: 1}},
		{"page beyond the limit", &models.SearchQuery{Query: "transformer", PageNo: dblpMaxPage + 1}},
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

func TestDBLPResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/dblp.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	out, err := dblpTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        dblpFixtureEndpoint,
		Body:       body,
	}, &models.SearchQuery{Query: "transformer", PageNo: 1})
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
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d URL %q is not absolute", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d has no snippet", i)
		}
		if len([]rune(res.Content)) > dblpSnippet+1 { // +1 for the ellipsis
			t.Errorf("result %d snippet is %d runes, want at most %d", i, len([]rune(res.Content)), dblpSnippet)
		}
		if res.Engine != "dblp" {
			t.Errorf("result %d engine = %q, want dblp", i, res.Engine)
		}
		if strings.Contains(res.Title, "<") || strings.Contains(res.Title, "&amp;") {
			t.Errorf("result %d title still has markup: %q", i, res.Title)
		}
	}

	first := out.Results[0]
	if want := "Attention is All you Need"; first.Title != want {
		t.Errorf("first title = %q, want %q (trailing period trimmed)", first.Title, want)
	}
	if want := "https://dblp.org/rec/conf/nips/VaswaniSPUJGKP17.html"; first.URL != want {
		t.Errorf("first URL = %q, want %q", first.URL, want)
	}
	// Eight authors collapse to three plus "et al.".
	if want := "Ashish Vaswani, Noam Shazeer, Niki Parmar et al. · NeurIPS · 2017"; first.Content != want {
		t.Errorf("first snippet = %q, want %q", first.Content, want)
	}
	if first.PublishedDate == nil || first.PublishedDate.Year() != 2017 {
		t.Errorf("first published date = %v, want 2017", first.PublishedDate)
	}
	if got, want := first.Metadata["type"], "Conference and Workshop Papers"; got != want {
		t.Errorf("first metadata type = %q, want %q", got, want)
	}

	// The second record lists two venues and two electronic editions.
	second := out.Results[1]
	if !strings.Contains(second.Content, "NAACL-HLT") {
		t.Errorf("second snippet = %q, want the first venue of the venue array", second.Content)
	}
	if got, want := second.Metadata["doi"], "10.18653/v1/N19-1423"; got != want {
		t.Errorf("second metadata doi = %q, want %q", got, want)
	}
	if got, want := second.Metadata["venue"], "NAACL-HLT"; got != want {
		t.Errorf("second metadata venue = %q, want %q", got, want)
	}

	// The last record has a single author, which DBLP emits as a bare object.
	last := out.Results[len(out.Results)-1]
	if want := "Alan M. Turing · Mind · 1950"; last.Content != want {
		t.Errorf("single author snippet = %q, want %q", last.Content, want)
	}
	if last.PublishedDate == nil || last.PublishedDate.Year() != 1950 {
		t.Errorf("single author published date = %v, want 1950", last.PublishedDate)
	}
	if got, want := last.Metadata["author"], "Alan M. Turing"; got != want {
		t.Errorf("single author metadata = %q, want %q", got, want)
	}
}

// TestDBLPSingleHit checks the other collapse DBLP applies: a result set with
// one publication sends the hit object instead of a hit array.
func TestDBLPSingleHit(t *testing.T) {
	const body = `{
      "result": {
        "hits": {
          "hit": {
            "@score": "3",
            "info": {
              "authors": { "author": "Alan M. Turing" },
              "title": "Computing Machinery and Intelligence.",
              "venue": "Mind",
              "year": "1950",
              "type": "Journal Articles",
              "key": "journals/mind/Turing50",
              "ee": "db/journals/mind/Turing50.html"
            }
          }
        }
      }
    }`

	out, err := dblpTestEngine(t).Response(context.Background(), &netx.Response{StatusCode: 200, Body: []byte(body)}, &models.SearchQuery{Query: "turing"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("got %d results, want 1", len(out.Results))
	}

	res := out.Results[0]
	if want := "Computing Machinery and Intelligence"; res.Title != want {
		t.Errorf("title = %q, want %q", res.Title, want)
	}
	// The legacy relative "ee" is dropped and the record key rebuilds the URL.
	if want := "https://dblp.org/rec/journals/mind/Turing50.html"; res.URL != want {
		t.Errorf("URL = %q, want %q", res.URL, want)
	}
	if want := "Alan M. Turing · Mind · 1950"; res.Content != want {
		t.Errorf("snippet = %q, want %q", res.Content, want)
	}
}

// TestDBLPChallenge checks that the Anubis gate is reported as such instead of
// surfacing as "invalid character '<' looking for beginning of value".
func TestDBLPChallenge(t *testing.T) {
	const challenge = `<!doctype html><html><head><title>Making sure you're not a bot!</title></head>` +
		`<body><script id="anubis_challenge" type="application/json">null</script></body></html>`

	for _, tc := range []struct {
		name string
		resp *netx.Response
	}{
		{"202 with an HTML challenge", &netx.Response{
			StatusCode: 202,
			Header:     map[string][]string{"Content-Type": {"text/html; charset=utf-8"}},
			Body:       []byte(challenge),
		}},
		{"500 with an HTML rejection", &netx.Response{
			StatusCode: 500,
			Header:     map[string][]string{"Content-Type": {"text/html; charset=utf-8"}},
			Body:       []byte(challenge),
		}},
	} {
		_, err := dblpTestEngine(t).Response(context.Background(), tc.resp, &models.SearchQuery{Query: "transformer"})
		if err == nil {
			t.Fatalf("%s: Response returned no error", tc.name)
		}
		if !strings.Contains(err.Error(), "anti-bot challenge") {
			t.Errorf("%s: error = %q, want it to name the anti-bot challenge", tc.name, err)
		}
	}

	// A short HTML body that is not the gate still fails, but as a parse error.
	_, err := dblpTestEngine(t).Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Header:     map[string][]string{"Content-Type": {"application/json"}},
		Body:       []byte("{not json"),
	}, &models.SearchQuery{Query: "transformer"})
	if err == nil || !strings.Contains(err.Error(), "parse error") {
		t.Errorf("malformed JSON: error = %v, want a parse error", err)
	}
}

// TestDBLPRecordURL covers the three URL sources in priority order.
func TestDBLPRecordURL(t *testing.T) {
	cases := []struct {
		name string
		info dblpInfo
		want string
	}{
		{
			name: "record page wins over the electronic edition",
			info: dblpInfo{URL: "https://dblp.org/rec/conf/x/Y.html", EE: dblpStrings{"https://doi.org/10.1/x"}},
			want: "https://dblp.org/rec/conf/x/Y.html",
		},
		{
			name: "electronic edition when the record page is missing",
			info: dblpInfo{EE: dblpStrings{"db/conf/x/Y.html", "https://doi.org/10.1/x"}},
			want: "https://doi.org/10.1/x",
		},
		{
			name: "record key when both are unusable",
			info: dblpInfo{Key: "conf/x/Y", EE: dblpStrings{"db/conf/x/Y.html"}},
			want: "https://dblp.org/rec/conf/x/Y.html",
		},
		{
			name: "nothing to link to",
			info: dblpInfo{Title: "orphan"},
			want: "",
		},
	}
	for _, tc := range cases {
		if got := dblpRecordURL(tc.info); got != tc.want {
			t.Errorf("%s: dblpRecordURL() = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestDBLPDate checks the year-only publication date.
func TestDBLPDate(t *testing.T) {
	date := dblpDate("2017")
	if date == nil || date.Year() != 2017 || date.Month() != time.January || date.Day() != 1 {
		t.Errorf("dblpDate(2017) = %v, want 2017-01-01", date)
	}
	for _, bad := range []string{"", "n/a", "0", "-3"} {
		if got := dblpDate(bad); got != nil {
			t.Errorf("dblpDate(%q) = %v, want nil", bad, got)
		}
	}
}

// TestDBLPLive queries the real API. It is skipped unless METASUCHERENGINE_LIVE_TESTS=1,
// and it is expected to report the Anubis gate on a host the gate does not
// admit; see the fixture comment.
func TestDBLPLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live DBLP API")
	}
	eng := dblpTestEngine(t)
	q := &models.SearchQuery{Query: "transformer", PageNo: 1}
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
		if strings.Contains(err.Error(), "anti-bot challenge") {
			// The gate is outside the engine's control and cannot be solved by
			// a non-JavaScript client; report it rather than failing the suite.
			t.Skipf("dblp.org answered with its proof-of-work gate: %v", err)
		}
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("live response gave %d results, want at least 3", len(out.Results))
	}
	t.Logf("dblp live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
