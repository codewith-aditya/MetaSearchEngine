package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// pubmedFixture loads the live Europe PMC answer saved in testdata/.
func pubmedFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	if len(body) == 0 {
		t.Fatalf("fixture %s is empty", name)
	}
	return body
}

// newPubmed builds the engine through the registry, so registration and the
// settings mapping are covered too.
func newPubmed(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "pubmed",
		Engine:     "pubmed",
		Shortcut:   "pm",
		Categories: []string{"science"},
	})
	if err != nil {
		t.Fatalf("engine.New(pubmed): %v", err)
	}
	return eng
}

func TestPubmedInfo(t *testing.T) {
	info := newPubmed(t).Info()
	if info.Key != "pubmed" {
		t.Errorf("key = %q, want %q", info.Key, "pubmed")
	}
	if info.Shortcut != "pm" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "pm")
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage < 2 {
		t.Errorf("max page = %d, want >= 2", info.MaxPage)
	}
	if len(info.Categories) != 1 || info.Categories[0] != "science" {
		t.Errorf("categories = %v, want [science]", info.Categories)
	}
}

func TestPubmedRequest(t *testing.T) {
	eng := newPubmed(t)

	for _, page := range []int{1, 2, 5} {
		req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "crispr cas9", PageNo: page})
		if err != nil {
			t.Fatalf("Request(page %d): %v", page, err)
		}
		if req == nil {
			t.Fatalf("Request(page %d) returned nil", page)
		}
		if req.Method != "GET" {
			t.Errorf("method = %q, want GET", req.Method)
		}
		u, err := url.Parse(req.URL)
		if err != nil {
			t.Fatalf("parse request url %q: %v", req.URL, err)
		}
		if u.Scheme+"://"+u.Host+u.Path != pubmedEndpoint {
			t.Errorf("url = %q, want endpoint %q", req.URL, pubmedEndpoint)
		}
		args := u.Query()
		if got := args.Get("query"); got != "crispr cas9" {
			t.Errorf("query = %q, want %q", got, "crispr cas9")
		}
		if got := args.Get("resultType"); got != "lite" {
			t.Errorf("resultType = %q, want %q", got, "lite")
		}
		wantSize := strconv.Itoa(page * pubmedPageSize)
		if got := args.Get("pageSize"); got != wantSize {
			t.Errorf("pageSize = %q, want %q", got, wantSize)
		}
	}

	// Beyond MaxPage the engine opts out instead of refetching page one.
	over, err := eng.Request(context.Background(), &models.SearchQuery{Query: "crispr cas9", PageNo: 99})
	if err != nil {
		t.Fatalf("Request(page 99): %v", err)
	}
	if over != nil {
		t.Errorf("Request(page 99) = %q, want nil", over.URL)
	}
}

func TestPubmedResponse(t *testing.T) {
	eng := newPubmed(t)
	body := pubmedFixture(t, "pubmed.json")

	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        pubmedEndpoint + "?query=crispr+cas9&format=json&pageSize=10&resultType=lite",
	}, &models.SearchQuery{Query: "crispr cas9", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	for i, res := range out.Results {
		if strings.TrimSpace(res.Title) == "" {
			t.Errorf("result %d has no title", i)
		}
		if strings.TrimSpace(res.URL) == "" {
			t.Errorf("result %d has no url", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d url = %q, want http(s)", i, res.URL)
		}
		if !strings.Contains(res.URL, "europepmc.org/article/") {
			t.Errorf("result %d url = %q, want a europepmc article url", i, res.URL)
		}
		if strings.TrimSpace(res.Content) == "" {
			t.Errorf("result %d has no snippet", i)
		}
		if !strings.Contains(res.Content, "PubMed") {
			t.Errorf("result %d snippet = %q, want the source database", i, res.Content)
		}
		if res.Engine != "pubmed" {
			t.Errorf("result %d engine = %q, want pubmed", i, res.Engine)
		}
	}
	if first := out.Results[0]; !strings.HasPrefix(first.URL, "https://europepmc.org/article/MED/") {
		t.Errorf("first url = %q, want the MED record page", first.URL)
	}
	if first := out.Results[0]; first.PublishedDate == nil {
		t.Error("first result has no published date, want one from firstPublicationDate")
	}
}

// TestPubmedResponsePageWindow checks the local window: the request for page N
// asks for N*10 records and the parser keeps records [ (N-1)*10, N*10 ).
func TestPubmedResponsePageWindow(t *testing.T) {
	eng := newPubmed(t)

	records := make([]string, 0, 25)
	for i := 1; i <= 25; i++ {
		records = append(records, fmt.Sprintf(`{"id":"%d","source":"MED","pmid":"%d","title":"Paper %d","journalTitle":"J Test","pubYear":"2024"}`, i, i, i))
	}
	body := []byte(`{"hitCount":900,"resultList":{"result":[` + strings.Join(records, ",") + `]}}`)

	cases := []struct {
		page  int
		first string
		count int
	}{
		{page: 1, first: "Paper 1", count: 10},
		{page: 2, first: "Paper 11", count: 10},
		{page: 3, first: "Paper 21", count: 5},
	}
	for _, tc := range cases {
		out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{PageNo: tc.page})
		if err != nil {
			t.Fatalf("Response(page %d): %v", tc.page, err)
		}
		if len(out.Results) != tc.count {
			t.Fatalf("page %d: results = %d, want %d", tc.page, len(out.Results), tc.count)
		}
		if out.Results[0].Title != tc.first {
			t.Errorf("page %d: first title = %q, want %q", tc.page, out.Results[0].Title, tc.first)
		}
	}
}

// TestPubmedRecordURL covers the preprints case: no pmid, so the record's own
// source and id build the landing page.
func TestPubmedRecordURL(t *testing.T) {
	cases := []struct {
		name string
		rec  pubmedRecord
		want string
	}{
		{"medline", pubmedRecord{PMID: "26780180", DOI: "10.1038/nbt.3437"}, "https://europepmc.org/article/MED/26780180"},
		{"preprint", pubmedRecord{ID: "PPR1396041", Source: "PPR"}, "https://europepmc.org/article/PPR/PPR1396041"},
		{"doi only", pubmedRecord{DOI: "10.1038/nbt.3437"}, "https://doi.org/10.1038/nbt.3437"},
		{"nothing", pubmedRecord{Title: "no identifiers"}, ""},
	}
	for _, tc := range cases {
		if got := pubmedRecordURL(tc.rec); got != tc.want {
			t.Errorf("%s: url = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestPubmedResponseBadJSON(t *testing.T) {
	eng := newPubmed(t)
	if _, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: []byte("<html>gateway</html>")}, &models.SearchQuery{}); err == nil {
		t.Fatal("Response accepted a non-JSON body")
	}
}

// TestPubmedFixtureShape makes the fixture's content expectations explicit so
// a re-captured response cannot silently drop the fields the parser needs.
func TestPubmedFixtureShape(t *testing.T) {
	var api pubmedResponse
	if err := json.Unmarshal(pubmedFixture(t, "pubmed.json"), &api); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}
	if api.HitCount == 0 {
		t.Error("fixture hitCount = 0")
	}
	if len(api.ResultList.Result) == 0 {
		t.Fatal("fixture has no records")
	}
	for i, rec := range api.ResultList.Result {
		if rec.Title == "" || rec.Source == "" {
			t.Errorf("record %d is missing title/source", i)
		}
	}
}
