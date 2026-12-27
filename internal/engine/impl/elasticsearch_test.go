// SPDX-License-Identifier: AGPL-3.0-or-later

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

// elasticsearchFixtureEndpoint is the call the saved payload documents:
//
//	GET http://localhost:9200/docs/_search?q=widget&size=10
//
// The fixture is **synthetic**: it is written from the shape the Elasticsearch
// search API documents (hits.total.value, hits.max_score, hits.hits[] with
// _index/_id/_score/_source). An Elasticsearch cluster is by definition the
// operator's own, so no public endpoint could be captured. The document keeps
// the three shapes the parser must survive: a `_source` with a url and an HTML
// decorated body, a `_source` with link/name/summary instead, and a `_source`
// without any URL field at all, which falls back to the document API.
const elasticsearchFixtureEndpoint = "http://localhost:9200/docs/_search?q=widget&size=10"

func elasticsearchTestEngine(t *testing.T, extra map[string]any) engine.Engine {
	t.Helper()
	if extra == nil {
		extra = map[string]any{"base_url": "http://localhost:9200", "index": "docs"}
	}
	eng, err := engine.New(config.EngineConfig{Name: "elasticsearch", Engine: "elasticsearch", Extra: extra})
	if err != nil {
		t.Fatalf("engine.New(elasticsearch): %v", err)
	}
	return eng
}

// TestElasticsearchMissingSettings proves the cluster URL and the index are read
// from the settings entry and that each absence is a clear error.
func TestElasticsearchMissingSettings(t *testing.T) {
	cases := map[string]struct {
		extra map[string]any
		want  string
	}{
		"no base_url": {map[string]any{"index": "docs"}, "base_url"},
		"no index":    {map[string]any{"base_url": "http://localhost:9200"}, "index"},
		"bad scheme":  {map[string]any{"base_url": "localhost:9200", "index": "docs"}, "base_url"},
		"bad page":    {map[string]any{"base_url": "http://localhost:9200", "index": "docs", "page_size": 0}, "page_size"},
	}
	for name, tc := range cases {
		_, err := engine.New(config.EngineConfig{Name: "elasticsearch", Engine: "elasticsearch", Extra: tc.extra})
		if err == nil {
			t.Errorf("%s: engine.New succeeded, want an error", name)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want it to name %q", name, err, tc.want)
		}
	}
}

func TestElasticsearchRequest(t *testing.T) {
	eng := elasticsearchTestEngine(t, map[string]any{
		"base_url":  "http://localhost:9200/",
		"index":     "docs",
		"api_key":   "Zm9vOmJhcg==",
		"page_size": 5,
	})

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "  install   widget ", PageNo: 3})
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
	if got, want := parsed.Path, "/docs/_search"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	params := parsed.Query()
	for key, want := range map[string]string{
		"q":    "install widget",
		"size": "5",
		"from": "10",
	} {
		if got := params.Get(key); got != want {
			t.Errorf("query param %s = %q, want %q", key, got, want)
		}
	}
	if got, want := req.Header.Get("Authorization"), "ApiKey Zm9vOmJhcg=="; got != want {
		t.Errorf("Authorization = %q, want %q", got, want)
	}
}

// TestElasticsearchRequestAnonymous proves no Authorization header is sent when
// the operator configured no key: a cluster with security disabled rejects one.
func TestElasticsearchRequestAnonymous(t *testing.T) {
	eng := elasticsearchTestEngine(t, nil)
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "widget", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if got := req.Header.Get("Authorization"); got != "" {
		t.Errorf("Authorization = %q, want none", got)
	}
	if got, want := req.URL, "http://localhost:9200/docs/_search?q=widget&size=10"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
}

// TestElasticsearchResponse parses the synthetic payload: the URL field varies
// per document, the snippet falls back from prose to a field listing, and a
// document without a URL field links to the document API.
func TestElasticsearchResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/elasticsearch.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture testdata/elasticsearch.json is empty")
	}

	eng := elasticsearchTestEngine(t, nil)
	res, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body},
		&models.SearchQuery{Query: "widget"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(res.Results))
	}
	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("result %d has no title: %+v", i, r)
		}
		if !strings.HasPrefix(r.URL, "http") {
			t.Errorf("result %d URL = %q, want an absolute http URL", i, r.URL)
		}
		if got := len([]rune(r.Content)); got > elasticsearchSnippet {
			t.Errorf("result %d content = %d runes, want at most %d", i, got, elasticsearchSnippet)
		}
	}

	first := res.Results[0]
	if got, want := first.URL, "https://docs.example.com/widget/install"; got != want {
		t.Errorf("first URL = %q, want %q", got, want)
	}
	if got, want := first.Title, "Installing the widget"; got != want {
		t.Errorf("first title = %q, want %q", got, want)
	}
	if strings.Contains(first.Content, "<b>") {
		t.Errorf("first content kept the markup: %q", first.Content)
	}
	if first.PublishedDate == nil {
		t.Error("first result has no published date")
	}
	if got, want := first.Metadata["id"], "42"; got != want {
		t.Errorf("first id = %q, want %q", got, want)
	}
	if first.Content == "" {
		t.Error("first result has no content, want the body field")
	}

	if got, want := res.Results[1].URL, "https://docs.example.com/widget/releases"; got != want {
		t.Errorf("second URL = %q, want %q", got, want)
	}
	if got, want := res.Results[1].Title, "Widget release notes"; got != want {
		t.Errorf("second title = %q, want %q", got, want)
	}

	// The third document has no URL field: the document API is the fallback and
	// the metadata says so. The snippet lists the remaining fields.
	third := res.Results[2]
	if got, want := third.URL, "http://localhost:9200/docs/_doc/44"; got != want {
		t.Errorf("third URL = %q, want %q", got, want)
	}
	if got := third.Metadata["link_source"]; got == "" {
		t.Error("third result does not say its link is the document API")
	}
	if !strings.Contains(third.Content, "status: open") || !strings.Contains(third.Content, "views: 1289") {
		t.Errorf("third content = %q, want the field listing", third.Content)
	}
}

// TestElasticsearchClusterError proves the cluster's error member is reported.
func TestElasticsearchClusterError(t *testing.T) {
	eng := elasticsearchTestEngine(t, nil)
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 400,
		Body: []byte(`{"error":{"root_cause":[{"type":"query_shard_exception","reason":"failed to create query"}],` +
			`"type":"search_phase_execution_exception","reason":"all shards failed"},"status":400}`),
	}, &models.SearchQuery{Query: "widget"})
	if err == nil {
		t.Fatal("a cluster error was not reported")
	}
	if !strings.Contains(err.Error(), "search_phase_execution_exception") {
		t.Errorf("error = %v, want the cluster error type", err)
	}
}

// TestElasticsearchRejectsHTML proves a proxy or login page is an error, not an
// empty result set.
func TestElasticsearchRejectsHTML(t *testing.T) {
	eng := elasticsearchTestEngine(t, nil)
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`<!doctype html><html><body>Kibana login</body></html>`),
	}, &models.SearchQuery{Query: "widget"})
	if err == nil {
		t.Fatal("an HTML page was not reported as an error")
	}
}

// TestElasticsearchEmptyHits proves an index with no match is an empty result
// set.
func TestElasticsearchEmptyHits(t *testing.T) {
	eng := elasticsearchTestEngine(t, nil)
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"took":1,"hits":{"total":{"value":0,"relation":"eq"},"max_score":null,"hits":[]}}`),
	}, &models.SearchQuery{Query: "zzqqxx"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) != 0 {
		t.Fatalf("got %d results, want none", len(res.Results))
	}
}

// TestElasticsearchSnippetCap proves the 300 rune budget, ellipsis included.
func TestElasticsearchSnippetCap(t *testing.T) {
	clipped := elasticsearchClip(strings.Repeat("é", 400), elasticsearchSnippet)
	if got := len([]rune(clipped)); got != elasticsearchSnippet {
		t.Errorf("clipped content = %d runes, want %d", got, elasticsearchSnippet)
	}
}

// TestElasticsearchLive queries a real cluster. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 and ELASTICSEARCH_BASE_URL plus
// ELASTICSEARCH_INDEX are set.
func TestElasticsearchLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1, ELASTICSEARCH_BASE_URL and ELASTICSEARCH_INDEX to query a live cluster")
	}
	base := strings.TrimSpace(os.Getenv("ELASTICSEARCH_BASE_URL"))
	index := strings.TrimSpace(os.Getenv("ELASTICSEARCH_INDEX"))
	if base == "" || index == "" {
		t.Skip("set ELASTICSEARCH_BASE_URL and ELASTICSEARCH_INDEX to query a live cluster")
	}
	extra := map[string]any{"base_url": base, "index": index}
	if key := strings.TrimSpace(os.Getenv("ELASTICSEARCH_API_KEY")); key != "" {
		extra["api_key"] = key
	}
	eng, err := engine.New(config.EngineConfig{Name: "elasticsearch", Engine: "elasticsearch", Extra: extra})
	if err != nil {
		t.Fatalf("engine.New(elasticsearch): %v", err)
	}

	q := &models.SearchQuery{Query: "widget", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, q)
	if err != nil {
		t.Fatalf("elasticsearch: Request: %v", err)
	}
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("elasticsearch: live request: %v", err)
	}
	out, err := eng.Response(ctx, resp, q)
	if err != nil {
		t.Fatalf("elasticsearch: Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("elasticsearch: live response gave %d results, want at least 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("elasticsearch: live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("elasticsearch live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
