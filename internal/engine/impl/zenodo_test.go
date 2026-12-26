package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// testZenodo builds the engine through its own constructor, so the assertions
// cover the metadata the registry serves in production.
func testZenodo() *zenodo {
	return newZenodoEngine(config.EngineConfig{Name: "zenodo", Engine: "zenodo"})
}

// TestZenodoInfo pins the contract entry: key, shortcut, category, paging.
func TestZenodoInfo(t *testing.T) {
	info := testZenodo().Info()
	if info.Key != "zenodo" || info.Shortcut != "zen" {
		t.Fatalf("zenodo: key/shortcut = %q/%q, want zenodo/zen", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryScience {
		t.Errorf("zenodo: categories = %v, want [science]", info.Categories)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Errorf("zenodo: paging = %v max_page = %d, want paging with more than one page", info.Paging, info.MaxPage)
	}
	if info.Language {
		t.Error("zenodo: the API takes no language parameter, so the trait must stay off")
	}
}

// TestZenodoRequest checks the search parameters, the relevance sort and the
// page parameter.
func TestZenodoRequest(t *testing.T) {
	eng := testZenodo()

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("zenodo: Request: %v", err)
	}
	if req == nil {
		t.Fatal("zenodo: Request returned nil")
	}
	if !strings.HasPrefix(req.URL, zenodoSearchURL+"?") {
		t.Fatalf("zenodo: unexpected endpoint %q", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("zenodo: parse request URL: %v", err)
	}
	query := u.Query()
	want := map[string]string{
		"q":    "golang",
		"size": "10",
		"sort": "bestmatch",
	}
	for key, expected := range want {
		if got := query.Get(key); got != expected {
			t.Errorf("zenodo: %s = %q, want %q", key, got, expected)
		}
	}
	// The first page is the API default: no page parameter.
	if got := query.Get("page"); got != "" {
		t.Errorf("zenodo: page on page 1 = %q, want none", got)
	}
	if ua := req.Header.Get("User-Agent"); !strings.HasPrefix(ua, "metasucherengine/0.1 (metasearch)") {
		t.Errorf("zenodo: user agent = %q, want the descriptive metasucherengine agent", ua)
	}

	// Page 4 asks for the fourth block of records.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 4})
	if err != nil {
		t.Fatalf("zenodo: Request page 4: %v", err)
	}
	if u, err = url.Parse(req.URL); err != nil {
		t.Fatalf("zenodo: parse page 4 URL: %v", err)
	}
	if got := u.Query().Get("page"); got != "4" {
		t.Errorf("zenodo: page 4 parameter = %q, want 4", got)
	}

	// Past the last page the engine opts out instead of asking for page 99.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("zenodo: Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("zenodo: Request past MaxPage = %q, want nil", req.URL)
	}
}

// zenodoFixture parses the saved answer of
//
//	https://zenodo.org/api/records?q=golang&size=10&sort=bestmatch
//
// (saved 2026-12-27, ten records out of eighty-nine hits, every one with a
// publication date, an https record page and an HTML description).
func zenodoFixture(t *testing.T) *engine.Results {
	t.Helper()
	eng := testZenodo()
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       registryFixture(t, "zenodo.json"),
		URL:        zenodoSearchURL,
	}, &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("zenodo: Response: %v", err)
	}
	return out
}

// TestZenodoResponse parses the saved live answer: absolute record pages, the
// author/type/description snippet with the markup stripped, and the dates.
func TestZenodoResponse(t *testing.T) {
	out := zenodoFixture(t)
	if len(out.Results) != 10 {
		t.Fatalf("zenodo: results = %d, want the 10 records of the fixture", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://zenodo.org/records/") {
			t.Errorf("result %d: url %q is not an absolute record page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d: empty content", i)
		}
		if !utf8.ValidString(res.Content) {
			t.Errorf("result %d: content is not valid UTF-8", i)
		}
		if n := utf8.RuneCountInString(res.Content); n > zenodoSnippetChars {
			t.Errorf("result %d: content is %d runes, want <= %d", i, n, zenodoSnippetChars)
		}
		if strings.ContainsAny(res.Content, "<>") {
			t.Errorf("result %d: content still carries markup: %q", i, res.Content)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d (%s): publication_date was not parsed", i, res.Title)
		}
		if res.Engine != "zenodo" {
			t.Errorf("result %d: engine = %q, want zenodo", i, res.Engine)
		}
	}

	first := out.Results[0]
	if first.Title != "golang-examples" {
		t.Errorf("first title = %q, want golang-examples", first.Title)
	}
	if first.URL != "https://zenodo.org/records/21677192" {
		t.Errorf("first url = %q", first.URL)
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-07-29" {
		t.Errorf("first published date = %q, want 2026-07-29", got)
	}
	if !strings.Contains(first.Content, "Waldherr, Simon") || !strings.Contains(first.Content, "Software") {
		t.Errorf("first content = %q, want the author and the resource type", first.Content)
	}
	if !strings.Contains(first.Content, "What's Changed") {
		t.Errorf("first content = %q, want the rendered description", first.Content)
	}

	// A record with a long author list is shortened instead of overflowing.
	var longList *models.Result
	for i := range out.Results {
		if out.Results[i].URL == "https://zenodo.org/records/4458880" {
			longList = &out.Results[i]
			break
		}
	}
	if longList == nil {
		t.Fatal("zenodo: the eight-author record is missing from the fixture results")
	}
	if !strings.Contains(longList.Content, "and 5 more") {
		t.Errorf("zenodo: eight-author content = %q, want the author list shortened", longList.Content)
	}
	t.Logf("zenodo: %d records, first=%q", len(out.Results), first.Content)
}

// TestZenodoCreators covers the author list rendering.
func TestZenodoCreators(t *testing.T) {
	creator := func(name string) zenodoCreator { return zenodoCreator{Name: name} }
	cases := []struct {
		creators []zenodoCreator
		want     string
	}{
		{nil, ""},
		{[]zenodoCreator{{Name: "  "}, creator("Ada Lovelace")}, "Ada Lovelace"},
		{[]zenodoCreator{creator("A One"), creator("B Two"), creator("C Three")}, "A One, B Two, C Three"},
		{
			[]zenodoCreator{creator("A One"), creator("B Two"), creator("C Three"), creator("D Four"), creator("E Five")},
			"A One, B Two, C Three and 2 more",
		},
	}
	for _, tc := range cases {
		if got := zenodoCreators(tc.creators); got != tc.want {
			t.Errorf("zenodoCreators(%d names) = %q, want %q", len(tc.creators), got, tc.want)
		}
	}
}

// TestZenodoText covers the description rendering: markup, entities, block
// separators and the plain-text fast path.
func TestZenodoText(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"<h2>What's Changed</h2>\n<p><strong>Full Changelog</strong>: https://example.org</p>", "What's Changed Full Changelog: https://example.org"},
		{"<p>Tom &amp; Jerry</p>", "Tom & Jerry"},
		{"<ul><li>one</li><li>two</li></ul>", "one two"},
		{"line one\nline two", "line one line two"},
		{"  ", ""},
	}
	for _, tc := range tests {
		if got := zenodoText(tc.in); got != tc.want {
			t.Errorf("zenodoText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestZenodoSnippet covers the snippet assembly for records without a
// description, without creators and without both.
func TestZenodoSnippet(t *testing.T) {
	cases := []struct {
		meta zenodoMeta
		want string
	}{
		{zenodoMeta{Title: "x"}, "Zenodo record"},
		{zenodoMeta{ResourceType: zenodoResType{Title: "Dataset"}}, "Dataset"},
		{zenodoMeta{Creators: []zenodoCreator{{Name: "Ada Lovelace"}}}, "Ada Lovelace"},
		{
			zenodoMeta{
				Creators:     []zenodoCreator{{Name: "Ada Lovelace"}},
				ResourceType: zenodoResType{Title: "Software"},
				Description:  "<p>A program.</p>",
			},
			"Ada Lovelace · Software · A program.",
		},
	}
	for _, tc := range cases {
		if got := zenodoSnippet(tc.meta); got != tc.want {
			t.Errorf("zenodoSnippet(%+v) = %q, want %q", tc.meta, got, tc.want)
		}
	}

	long := strings.Repeat("a", zenodoSnippetChars+50)
	if n := utf8.RuneCountInString(zenodoClip(long, zenodoSnippetChars)); n != zenodoSnippetChars {
		t.Errorf("zenodoClip = %d runes, want %d", n, zenodoSnippetChars)
	}
}

// TestZenodoResponseFallbacks covers the records the API answered without a
// site link, without a title and without a date.
func TestZenodoResponseFallbacks(t *testing.T) {
	body := []byte(`{"hits":{"total":4,"hits":[
		{"id":42,"metadata":{"title":"No link","publication_date":"2024-01-02","resource_type":{"title":"Dataset"}}},
		{"id":43,"links":{"self_html":"https://zenodo.org/records/43"},"metadata":{"title":"","publication_date":"2024-01-03"}},
		{"id":0,"metadata":{"title":"No id and no link","description":"plain text"}},
		{"id":44,"links":{"self_html":"https://zenodo.org/records/44"},"metadata":{"title":"No date","description":"plain text"}}
	]}}`)
	eng := testZenodo()
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        zenodoSearchURL,
	}, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("zenodo: Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("zenodo: results = %d, want 2 (the title-less and the link-less record are dropped)", len(out.Results))
	}
	if got, want := out.Results[0].URL, "https://zenodo.org/records/42"; got != want {
		t.Errorf("zenodo: id-built url = %q, want %q", got, want)
	}
	if got, want := out.Results[0].Content, "Dataset"; got != want {
		t.Errorf("zenodo: type-only snippet = %q, want %q", got, want)
	}
	if got, want := out.Results[1].Content, "plain text"; got != want {
		t.Errorf("zenodo: plain-text snippet = %q, want %q", got, want)
	}
	if out.Results[1].PublishedDate != nil {
		t.Errorf("zenodo: a record without publication_date must keep a nil date, got %s", out.Results[1].PublishedDate)
	}
}

// TestZenodoLive talks to zenodo.org itself; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestZenodoLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query zenodo.org")
	}

	eng := testZenodo()
	q := &models.SearchQuery{Query: "golang", PageNo: 1}
	req, err := eng.Request(context.Background(), q)
	if err != nil {
		t.Fatalf("zenodo: Request: %v", err)
	}
	client := netx.NewClient(config.Outgoing{RequestTimeout: 30, MaxRequestTimeout: 30})
	resp, err := client.Do(context.Background(), req)
	if err != nil {
		t.Fatalf("zenodo: live fetch: %v", err)
	}
	out, err := eng.Response(context.Background(), resp, q)
	if err != nil {
		t.Fatalf("zenodo: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("zenodo: live results = %d, want >= 3", len(out.Results))
	}
	t.Logf("zenodo live: %d records, first=%s %q", len(out.Results), out.Results[0].URL, out.Results[0].Title)
}
