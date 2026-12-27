// SPDX-License-Identifier: AGPL-3.0-or-later

package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// elasticsearch queries an Elasticsearch cluster by its URI search API, so an
// operator can put their own index (a documentation mirror, a ticket archive, a
// product catalogue) into the metasearch result list.
//
// Request shape (the endpoint SearXNG's elasticsearch.py posts to, with the
// `q` parameter this project uses instead of a JSON query body):
//
//	GET <base_url>/<index>/_search?q=<query>&size=<page_size>&from=<offset>
//	[Authorization: ApiKey <api_key>]
//
// Response shape (search API, hits.hits[]._source):
//
//	{"took":7,"timed_out":false,"_shards":{"total":1,"successful":1,"skipped":0,"failed":0},
//	 "hits":{"total":{"value":3,"relation":"eq"},"max_score":1.4,"hits":[
//	   {"_index":"docs","_id":"42","_score":1.4,
//	    "_source":{"title":"Installing the widget","url":"https://docs.example/install",
//	               "body":"Run the installer...","published":"2024-05-06T09:00:00Z"}}]}}
//
// Unlike the engines around it, the document shape is the operator's, not the
// API's: `_source` carries whatever the index was given. The parser therefore
// looks for a URL, a title and a snippet among the field names the upstream
// engine and common indices use, and falls back to the document API URL so a
// hit without a `url` field is still clickable.
type elasticsearch struct {
	*engine.Base

	baseURL  string
	index    string
	apiKey   string
	pageSize int
}

const (
	// elasticsearchDefaultPageSize is the window requested per page; the URI
	// search API caps `size` at 10000, ten is the search-engine norm.
	elasticsearchDefaultPageSize = 10
	// elasticsearchMaxPage caps deep paging.
	elasticsearchMaxPage = 10
	// elasticsearchSnippet caps the field listing shown under the title.
	elasticsearchSnippet = 300
)

// elasticsearchURLFields are the `_source` keys that hold a clickable address,
// most specific first.
var elasticsearchURLFields = []string{
	"url", "link", "href", "uri", "permalink", "loc", "location",
	"source_url", "canonical_url", "html_url", "web_url", "path",
}

// elasticsearchTitleFields are the `_source` keys that hold a headline.
var elasticsearchTitleFields = []string{
	"title", "name", "headline", "subject", "label", "question",
	"docname", "heading", "caption",
}

// elasticsearchContentFields are the `_source` keys that hold prose.
var elasticsearchContentFields = []string{
	"description", "summary", "abstract", "content", "body", "text",
	"snippet", "excerpt", "highlight",
}

// elasticsearchDateFields are the `_source` keys that hold a date.
var elasticsearchDateFields = []string{
	"publishedDate", "published", "published_at", "date", "created", "created_at",
	"updated", "updated_at", "timestamp", "last_modified",
}

func init() {
	engine.Register("elasticsearch", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newElasticsearch(cfg)
	})
}

// newElasticsearch validates the settings entry: the cluster URL and the index
// are mandatory, because the URI search path needs both.
func newElasticsearch(cfg config.EngineConfig) (*elasticsearch, error) {
	raw := strings.TrimSpace(cfg.ExtraStr("base_url", ""))
	if raw == "" {
		return nil, fmt.Errorf(`elasticsearch: option "base_url" is required, e.g. "http://localhost:9200"`)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("elasticsearch: base_url %q is not a URL: %w", raw, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("elasticsearch: base_url %q needs an http or https scheme", raw)
	}
	if parsed.Host == "" {
		return nil, fmt.Errorf("elasticsearch: base_url %q has no host", raw)
	}
	index := strings.Trim(strings.TrimSpace(cfg.ExtraStr("index", "")), "/")
	if index == "" {
		return nil, fmt.Errorf(`elasticsearch: option "index" is required, e.g. "my-index" (comma separated patterns work too)`)
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""

	pageSize := cfg.ExtraInt("page_size", elasticsearchDefaultPageSize)
	if pageSize < 1 {
		return nil, fmt.Errorf("elasticsearch: page_size = %d, want at least 1", pageSize)
	}
	if pageSize > 100 {
		// The URI search API allows more, but a metasearch engine never needs
		// it and the answer would dominate the merge.
		pageSize = 100
	}

	return &elasticsearch{
		Base: engine.NewBase(cfg, engine.Info{
			Name:       "elasticsearch",
			Key:        "elasticsearch",
			Shortcut:   "els",
			Categories: engine.JoinCategories(models.CategoryGeneral),
			Paging:     true,
			MaxPage:    elasticsearchMaxPage,
			Weight:     1.0,
		}),
		baseURL:  strings.TrimSuffix(parsed.String(), "/"),
		index:    index,
		apiKey:   strings.TrimSpace(cfg.ExtraStr("api_key", "")),
		pageSize: pageSize,
	}, nil
}

func (e *elasticsearch) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > e.Info().MaxPage {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", text)
	args.Set("size", strconv.Itoa(e.pageSize))
	if page > 1 {
		args.Set("from", strconv.Itoa((page-1)*e.pageSize))
	}

	req := netx.NewRequest(http.MethodGet, e.baseURL+"/"+elasticsearchIndexPath(e.index)+"/_search?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	if e.apiKey != "" {
		req.SetHeader("Authorization", "ApiKey "+e.apiKey)
	}
	return req, nil
}

// elasticsearchAnswer is the search response envelope.
type elasticsearchAnswer struct {
	Took int `json:"took"`
	Hits struct {
		Total struct {
			Value    int    `json:"value"`
			Relation string `json:"relation"`
		} `json:"total"`
		MaxScore *float64                `json:"max_score"`
		Hits     []elasticsearchDocument `json:"hits"`
	} `json:"hits"`
}

// elasticsearchDocument is one hit.
type elasticsearchDocument struct {
	Index  string         `json:"_index"`
	ID     string         `json:"_id"`
	Score  *float64       `json:"_score"`
	Source map[string]any `json:"_source"`
}

func (e *elasticsearch) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	body := strings.TrimSpace(string(resp.Body))
	if body == "" {
		return nil, fmt.Errorf("elasticsearch: empty response from %s", e.baseURL)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return nil, fmt.Errorf("elasticsearch: parse error: %w", err)
	}
	if errorBody, ok := raw["error"]; ok && len(errorBody) > 0 && string(errorBody) != "null" {
		return nil, fmt.Errorf("elasticsearch: cluster error: %s", elasticsearchErrorText(errorBody))
	}

	var answer elasticsearchAnswer
	if err := json.Unmarshal([]byte(body), &answer); err != nil {
		return nil, fmt.Errorf("elasticsearch: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, doc := range answer.Hits.Hits {
		link := elasticsearchLink(doc, e.baseURL, e.index)
		if link == "" {
			continue
		}
		title := elasticsearchTitle(doc)
		if title == "" {
			// A document without a headline falls back to its identity, which
			// keeps the hit usable instead of dropping it silently.
			title = strings.TrimSpace(strings.Join([]string{doc.Index, doc.ID}, " "))
		}
		if title == "" {
			continue
		}

		res := models.Result{
			URL:           link,
			Title:         title,
			Content:       elasticsearchClip(elasticsearchContent(doc), elasticsearchSnippet),
			Engine:        e.Info().Name,
			PublishedDate: engine.ParseDate(elasticsearchDate(doc)),
		}
		meta := map[string]string{}
		if doc.Index != "" {
			meta["index"] = doc.Index
		}
		if doc.ID != "" {
			meta["id"] = doc.ID
		}
		if doc.Score != nil {
			meta["score"] = strconv.FormatFloat(*doc.Score, 'f', -1, 64)
		}
		if _, ok := doc.Source["url"]; !ok {
			// The link is the document API, not a page the author published.
			meta["link_source"] = "document API"
		}
		if len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(e.Info().Name, res)
	}
	return out, nil
}

// elasticsearchErrorText renders the `error` member, which is a string in older
// clusters and an object with root_cause in newer ones.
func elasticsearchErrorText(body json.RawMessage) string {
	var text string
	if err := json.Unmarshal(body, &text); err == nil {
		return engine.CleanSpace(text)
	}
	var structured struct {
		Type      string `json:"type"`
		Reason    string `json:"reason"`
		RootCause []struct {
			Type   string `json:"type"`
			Reason string `json:"reason"`
		} `json:"root_cause"`
	}
	if err := json.Unmarshal(body, &structured); err == nil {
		message := engine.CleanSpace(structured.Type + ": " + structured.Reason)
		if message == ":" || message == "" {
			for _, cause := range structured.RootCause {
				if cause.Reason != "" {
					return engine.CleanSpace(cause.Type + ": " + cause.Reason)
				}
			}
		}
		if message != "" && message != ":" {
			return message
		}
	}
	return engine.CleanSpace(string(body))
}

// elasticsearchLink returns the document's own address when the index carries
// one, else the document API URL, which a browser can open as well.
func elasticsearchLink(doc elasticsearchDocument, baseURL, index string) string {
	for _, field := range elasticsearchURLFields {
		if value := elasticsearchString(doc.Source[field]); value != "" {
			if strings.HasPrefix(value, "http") {
				return value
			}
			if strings.HasPrefix(value, "/") {
				// An absolute path belongs to the cluster's host, but that is
				// rarely the site the document describes; keep it as a page
				// path only when the index also carries a base URL.
				if host := elasticsearchString(doc.Source["base_url"]); strings.HasPrefix(host, "http") {
					return strings.TrimSuffix(host, "/") + value
				}
			}
		}
	}
	name := elasticsearchIndexPath(engine.FirstNonEmpty(doc.Index, index))
	if name == "" || doc.ID == "" {
		return ""
	}
	return strings.TrimSuffix(baseURL, "/") + "/" + name + "/_doc/" + url.PathEscape(doc.ID)
}

// elasticsearchIndexPath renders the index for a URL path. Index names may be
// comma separated patterns ("logs-*,metrics-*") and may hold a wildcard, so the
// name is not percent-encoded wholesale; only the characters that would break
// the path are dropped.
func elasticsearchIndexPath(index string) string {
	var b strings.Builder
	b.Grow(len(index))
	for _, r := range index {
		switch r {
		case '?', '#', ' ', '\t', '\n', '\r', '\\':
			continue
		}
		b.WriteRune(r)
	}
	return strings.Trim(b.String(), "/")
}

// elasticsearchTitle picks the headline of a document.
func elasticsearchTitle(doc elasticsearchDocument) string {
	for _, field := range elasticsearchTitleFields {
		if value := elasticsearchString(doc.Source[field]); value != "" {
			return elasticsearchClip(elasticsearchStripTags(value), elasticsearchSnippet)
		}
	}
	return ""
}

// elasticsearchContent builds the snippet: the prose field when the index has
// one, else the remaining scalar fields as "key: value" pairs, which is what
// the upstream engine shows.
func elasticsearchContent(doc elasticsearchDocument) string {
	for _, field := range elasticsearchContentFields {
		if value := elasticsearchString(doc.Source[field]); value != "" {
			return engine.CleanSpace(elasticsearchStripTags(value))
		}
	}

	keys := make([]string, 0, len(doc.Source))
	for key := range doc.Source {
		if elasticsearchSkipField(key) {
			continue
		}
		if elasticsearchString(doc.Source[key]) == "" {
			// Nested objects and arrays are not flattened into the snippet.
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+": "+elasticsearchString(doc.Source[key]))
	}
	return strings.Join(parts, " · ")
}

// elasticsearchSkipField hides the fields the title, the date and the URL were
// already taken from.
func elasticsearchSkipField(key string) bool {
	for _, field := range elasticsearchURLFields {
		if key == field {
			return true
		}
	}
	for _, field := range elasticsearchTitleFields {
		if key == field {
			return true
		}
	}
	for _, field := range elasticsearchDateFields {
		if key == field {
			return true
		}
	}
	return false
}

// elasticsearchDate reads the first date-like field of a document.
func elasticsearchDate(doc elasticsearchDocument) string {
	for _, field := range elasticsearchDateFields {
		if value := elasticsearchString(doc.Source[field]); value != "" {
			return value
		}
	}
	return ""
}

// elasticsearchString renders a JSON scalar as text; numbers keep their digits,
// booleans become true/false, and nested values are ignored.
func elasticsearchString(value any) string {
	switch v := value.(type) {
	case string:
		return engine.CleanSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	case json.Number:
		return v.String()
	}
	return ""
}

// elasticsearchStripTags removes markup an indexed field may still carry.
func elasticsearchStripTags(s string) string {
	if !strings.ContainsAny(s, "<>") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	depth := 0
	for _, r := range s {
		switch {
		case r == '<':
			depth++
		case r == '>':
			if depth > 0 {
				depth--
			}
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return engine.Unescape(b.String())
}

// elasticsearchClip truncates on rune boundaries; the ellipsis counts against
// the budget.
func elasticsearchClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	if limit == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:limit-1])) + "…"
}
