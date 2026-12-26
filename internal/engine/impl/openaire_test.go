package impl

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// openaireFixture loads the saved live answer of the OpenAIRE search API.
func openaireFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "openaire.json"))
	if err != nil {
		t.Fatalf("read fixture openaire.json: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture openaire.json is empty")
	}
	return body
}

func newOpenaire(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "openaire", Engine: "openaire"})
	if err != nil {
		t.Fatalf("engine.New(openaire): %v", err)
	}
	return eng
}

func TestOpenaireInfo(t *testing.T) {
	info := newOpenaire(t).Info()
	if info.Key != "openaire" {
		t.Errorf("key = %q, want openaire", info.Key)
	}
	if info.Shortcut != "oair" {
		t.Errorf("shortcut = %q, want oair", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if info.MaxPage != openaireMaxPage {
		t.Errorf("max page = %d, want %d", info.MaxPage, openaireMaxPage)
	}
	// The API answers in 4-60 s; the 4 s default would abort every request.
	if info.Timeout != openaireTimeout {
		t.Errorf("timeout = %v, want the engine's %v", info.Timeout, openaireTimeout)
	}
	if openaireTimeout <= 4*time.Second {
		t.Errorf("timeout = %v, want more than the shared 4s default", openaireTimeout)
	}
	want := map[string]bool{"science": true, "scientific publications": true}
	for _, category := range info.Categories {
		delete(want, category)
	}
	if len(want) != 0 {
		t.Errorf("categories %v miss %v", info.Categories, want)
	}
}

func TestOpenaireRequest(t *testing.T) {
	eng := newOpenaire(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "graph neural network", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, openaireEndpoint+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, openaireEndpoint+"?")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"keywords": "graph neural network",
		"format":   "json",
		"size":     "20",
		"page":     "2",
	} {
		if got := parsed.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if got := req.Header.Get("Accept"); got != "application/json" {
		t.Errorf("accept = %q, want application/json", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "graph", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestOpenaireResponse(t *testing.T) {
	eng := newOpenaire(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        openaireEndpoint,
		Body:       openaireFixture(t),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "graph neural network"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 20 {
		t.Fatalf("results = %d, want the 20 records of the fixture", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" || res.URL == "" || res.Content == "" {
			t.Errorf("result %d (%s): empty field %+v", i, res.URL, res)
		}
		if !strings.HasPrefix(res.URL, "http://") && !strings.HasPrefix(res.URL, "https://") {
			t.Errorf("result %d: url %q is not absolute", i, res.URL)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
		if runes := []rune(res.Content); len(runes) > openaireSnippet+1 {
			t.Errorf("result %d: snippet is %d runes, want <= %d", i, len(runes), openaireSnippet+1)
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d: PublishedDate not parsed from dateofacceptance", i)
		}
	}

	first := out.Results[0]
	if !strings.HasPrefix(first.Title, "基于距离编码") {
		t.Errorf("first title = %q, want the main title of the first record", first.Title)
	}
	if first.URL != "http://xwxt.sict.ac.cn/CN/Y2023/V44/I12/2663" {
		t.Errorf("first url = %q, want the deposited copy", first.URL)
	}
	if !strings.HasPrefix(first.Content, "图神经网络方法") {
		t.Errorf("first content = %q, want the description", first.Content)
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2023-01-01" {
		t.Errorf("first published date = %q, want 2023-01-01", got)
	}
	if got := first.Metadata["journal"]; got != "小型微型计算机系统" {
		t.Errorf("first metadata journal = %q", got)
	}
	if got := first.Metadata["language"]; got != "Chinese" {
		t.Errorf("first metadata language = %q", got)
	}
	// "unspecified" is not an access right and must not reach the result.
	if got := first.Metadata["access"]; got != "" {
		t.Errorf("first metadata access = %q, want none for an unspecified record", got)
	}

	openAccess := 0
	for _, res := range out.Results {
		if res.Metadata["access"] == "Open Access" {
			openAccess++
		}
	}
	if openAccess < 3 {
		t.Errorf("results marked Open Access = %d, want the 3 of the fixture", openAccess)
	}
}

// TestOpenaireSingleResult covers the transcription quirk that a search with one
// hit returns result as an object instead of an array.
func TestOpenaireSingleResult(t *testing.T) {
	body := []byte(`{"response":{"results":{"result":{
		"metadata":{"oaf:entity":{"oaf:result":{
			"title":{"@classid":"main title","$":"A single hit"},
			"creator":[{"@rank":1,"$":"Ada Lovelace"}],
			"description":{"$":"The only abstract."},
			"dateofacceptance":{"$":"2022-05-06"},
			"bestaccessright":{"@classid":"OPEN","@classname":"Open Access"},
			"pid":{"@classid":"doi","$":"10.1234/single"},
			"children":{"instance":{"url":{"$":"https://example.org/single"}}}
		}}}
	}}}}`)
	var payload openaireAnswer
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	eng := newOpenaire(t)
	resp := &netx.Response{StatusCode: 200, Body: body}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "single"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(out.Results))
	}
	res := out.Results[0]
	if res.Title != "A single hit" {
		t.Errorf("title = %q", res.Title)
	}
	if res.URL != "https://example.org/single" {
		t.Errorf("url = %q", res.URL)
	}
	if res.Content != "The only abstract." {
		t.Errorf("content = %q", res.Content)
	}
	if res.PublishedDate == nil || res.PublishedDate.UTC().Format("2006-01-02") != "2022-05-06" {
		t.Errorf("published date = %v", res.PublishedDate)
	}
	if got := res.Metadata["doi"]; got != "10.1234/single" {
		t.Errorf("metadata doi = %q", got)
	}
	if got := res.Metadata["access"]; got != "Open Access" {
		t.Errorf("metadata access = %q", got)
	}
	if got := res.Metadata["author"]; got != "Ada Lovelace" {
		t.Errorf("metadata author = %q", got)
	}
	// A plain publication carries no type label.
	if got := res.Metadata["type"]; got != "" {
		t.Errorf("metadata type = %q, want none for a publication", got)
	}
}

// TestOpenaireCitationFallback covers the snippet built for records without a
// description and the DOI used when no copy was deposited.
func TestOpenaireCitationFallback(t *testing.T) {
	result := openaireResult{
		Creators: openaireLeaves{
			{Value: "Ada Lovelace"},
			{Value: "Grace Hopper"},
			{Value: "Alan Turing"},
			{Value: "Edsger Dijkstra"},
		},
		Journals: openaireLeaves{{Value: "Journal of Tests"}},
		PIDs:     openaireLeaves{{ClassID: "doi", Value: "10.1234/tests"}},
		Accepted: openaireLeaves{{Value: "2001-02-03"}},
	}
	if got := openaireCitation(result); got != "Ada Lovelace, Grace Hopper, Alan Turing et al. · Journal of Tests · 2001" {
		t.Errorf("citation = %q", got)
	}
	if got := openaireURL(result); got != "https://doi.org/10.1234/tests" {
		t.Errorf("url = %q, want the DOI resolver", got)
	}
	if got := openaireDOI(result); got != "10.1234/tests" {
		t.Errorf("doi = %q", got)
	}
}

// TestOpenaireLive queries the real API. It is skipped unless METASUCHERENGINE_LIVE_TESTS=1
// so that `go test ./...` stays offline and deterministic; the generous context
// mirrors the measured 4-60 s answer time of the service.
func TestOpenaireLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live OpenAIRE API")
	}
	eng := newOpenaire(t)
	q := &models.SearchQuery{Query: "graph neural network", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		if errors.Is(err, netx.ErrBlocked) {
			t.Skipf("live OpenAIRE refused the request: %v", err)
		}
		t.Fatalf("live GET %s: %v", req.URL, err)
	}

	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("live answer gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || res.URL == "" || res.Content == "" {
			t.Errorf("live result %d (%s): empty field", i, res.URL)
		}
	}
	t.Logf("live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
