package impl

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// generic is a configuration driven engine: the request URL and the XPath
// selectors of the result list come from the settings entry, so a new HTML
// engine is a settings.yml block instead of a new Go file.
//
//   - name: marginalia
//     engine: generic
//     shortcut: mg
//     base_url: "https://old-search.marginalia.nu"
//     search_url: "https://old-search.marginalia.nu/search?query={query}"
//     results_xpath: '//section[contains(@class, "card")]'
//     url_xpath: './/a[contains(@class, "title")]/@href'
//     title_xpath: './/a[contains(@class, "title")]'
//     content_xpath: './/p[contains(@class, "description")]'
//
// search_url placeholders: {query} (required), {pageno}, {time_range} and
// {language}. Options: base_url (defaults to the origin of search_url),
// results_xpath (one expression, or a list tried in order so one engine can
// follow several layouts), url_xpath, title_xpath, content_xpath, date_xpath,
// first_page_num, time_range_map, headers.
type generic struct {
	*engine.Base

	searchURL    string
	baseURL      string
	resultsXPath []string
	urlXPath     string
	titleXPath   string
	contentXPath string
	dateXPath    string
	firstPageNum int
	timeRangeMap map[string]string
	headers      map[string]string
}

// genericPlaceholders are the only substitutions search_url may contain.
var genericPlaceholders = []string{"{query}", "{pageno}", "{time_range}", "{language}"}

func init() {
	engine.Register("generic", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newGeneric(cfg)
	})
}

// newGeneric validates the settings entry and builds the engine. A broken
// entry fails here, which makes the search package skip it with a warning at
// start-up instead of failing every query later.
func newGeneric(cfg config.EngineConfig) (*generic, error) {
	searchURL := strings.TrimSpace(cfg.ExtraStr("search_url", ""))
	if searchURL == "" {
		return nil, errors.New(`generic: option "search_url" is required, e.g. "https://example.com/search?q={query}"`)
	}
	if !strings.Contains(searchURL, "{query}") {
		return nil, errors.New(`generic: option "search_url" must contain the {query} placeholder`)
	}
	if bad := genericUnknownPlaceholder(searchURL); bad != "" {
		return nil, fmt.Errorf("generic: unknown placeholder %s in search_url, want one of %s",
			bad, strings.Join(genericPlaceholders, " "))
	}
	resultsXPath := genericResultXPaths(cfg)
	if len(resultsXPath) == 0 {
		return nil, errors.New(`generic: option "results_xpath" is required`)
	}

	// Paging and the optional placeholders only exist if search_url can carry
	// them; advertising them otherwise would send the same page twice.
	paging := cfg.Paging != nil && *cfg.Paging
	if paging && !strings.Contains(searchURL, "{pageno}") {
		paging = false
	}
	timeRange := cfg.ExtraBool("time_range", false) && strings.Contains(searchURL, "{time_range}")
	language := cfg.ExtraBool("language", false) && strings.Contains(searchURL, "{language}")

	maxPage := 1
	if paging {
		maxPage = 10
	}

	// A typo in a selector has to fail at start-up: htmlquery panics on an
	// expression it cannot compile, and settings.yml is not the place to find
	// that out once per query.
	urlXPath := engine.FirstNonEmpty(cfg.ExtraStr("url_xpath", ""), ".//a/@href")
	titleXPath := engine.FirstNonEmpty(cfg.ExtraStr("title_xpath", ""), ".//a")
	contentXPath := strings.TrimSpace(cfg.ExtraStr("content_xpath", ""))
	dateXPath := strings.TrimSpace(cfg.ExtraStr("date_xpath", ""))
	selectors := append([]string{}, resultsXPath...)
	selectors = append(selectors, urlXPath, titleXPath, contentXPath, dateXPath)
	if err := genericCheckXPaths(selectors...); err != nil {
		return nil, err
	}

	g := &generic{
		Base: engine.NewBase(cfg, engine.Info{
			Name:       "generic",
			Key:        "generic",
			Categories: engine.JoinCategories("general"),
			Paging:     paging,
			MaxPage:    maxPage,
			TimeRange:  timeRange,
			Language:   language,
			Weight:     1.0,
		}),
		searchURL:    searchURL,
		resultsXPath: resultsXPath,
		urlXPath:     urlXPath,
		titleXPath:   titleXPath,
		contentXPath: contentXPath,
		dateXPath:    dateXPath,
		firstPageNum: cfg.ExtraInt("first_page_num", 1),
		timeRangeMap: genericStringMap(cfg.ExtraMap("time_range_map")),
		headers:      genericStringMap(cfg.ExtraMap("headers")),
	}
	g.baseURL = genericBaseURL(cfg.ExtraStr("base_url", ""), searchURL)
	return g, nil
}

// Request fills the placeholders and builds the GET call.
func (g *generic) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	if g.searchURL == "" || len(g.resultsXPath) == 0 {
		return nil, errors.New(`generic: engine is missing "search_url" or "results_xpath"`)
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if g.Info().Paging {
		if g.Info().MaxPage > 0 && page > g.Info().MaxPage {
			return nil, nil
		}
	} else {
		page = 1
	}

	timeRange := ""
	if g.Info().TimeRange {
		timeRange = g.timeRangeValue(q.TimeRange)
	}
	language := ""
	if g.Info().Language && q.Language != "" &&
		!strings.EqualFold(q.Language, "auto") && !strings.EqualFold(q.Language, "all") {
		language = q.Language
	}

	raw := strings.NewReplacer(
		"{query}", url.QueryEscape(q.Query),
		"{pageno}", strconv.Itoa(g.firstPageNum+page-1),
		"{time_range}", url.QueryEscape(timeRange),
		"{language}", url.QueryEscape(language),
	).Replace(g.searchURL)

	req := netx.NewRequest(http.MethodGet, raw)
	for key, value := range g.headers {
		req.SetHeader(key, value)
	}
	return req, nil
}

// Response walks the configured result nodes. Nodes without a usable title or
// URL are dropped, which is what keeps teaser blocks and ads out.
func (g *generic) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("generic: parse error, empty document from %s", resp.URL)
	}

	out := &engine.Results{}
	name := g.Info().Name

	for _, node := range g.resultNodes(doc) {
		rawURL := genericAttribute(node, g.urlXPath)
		title := genericText(node, g.titleXPath)
		if rawURL == "" || title == "" {
			continue
		}
		link := engine.UnwrapSearchURL(engine.AbsURL(g.baseURL, rawURL))
		if !genericIsHTTPURL(link) {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: genericText(node, g.contentXPath),
		}
		if g.dateXPath != "" {
			if published := engine.ParseDate(genericText(node, g.dateXPath)); published != nil {
				res.PublishedDate = published
			}
		}
		out.Add(name, res)
	}

	return out, nil
}

// resultNodes returns the nodes matched by the first results_xpath that
// matches anything, so a settings entry can list several layouts.
func (g *generic) resultNodes(doc *html.Node) []*html.Node {
	for _, expr := range g.resultsXPath {
		if nodes := engine.Find(doc, expr); len(nodes) > 0 {
			return nodes
		}
	}
	return nil
}

// timeRangeValue maps the query's time range onto the engine's own vocabulary.
func (g *generic) timeRangeValue(timeRange string) string {
	if timeRange == "" {
		return ""
	}
	if mapped, ok := g.timeRangeMap[timeRange]; ok && mapped != "" {
		return mapped
	}
	return timeRange
}

// genericResultXPaths collects results_xpath as a single string or as a list,
// under either the singular or the plural option name.
func genericResultXPaths(cfg config.EngineConfig) []string {
	out := make([]string, 0, 4)
	seen := map[string]bool{}
	add := func(expr string) {
		expr = strings.TrimSpace(expr)
		if expr == "" || seen[expr] {
			return
		}
		seen[expr] = true
		out = append(out, expr)
	}
	add(cfg.ExtraStr("results_xpath", ""))
	for _, expr := range cfg.ExtraList("results_xpath") {
		add(expr)
	}
	add(cfg.ExtraStr("results_xpaths", ""))
	for _, expr := range cfg.ExtraList("results_xpaths") {
		add(expr)
	}
	return out
}

// genericUnknownPlaceholder reports the first {token} search_url contains that
// the engine cannot fill.
func genericUnknownPlaceholder(searchURL string) string {
	rest := searchURL
	for {
		start := strings.IndexByte(rest, '{')
		if start < 0 {
			return ""
		}
		end := strings.IndexByte(rest[start:], '}')
		if end < 0 {
			return ""
		}
		token := rest[start : start+end+1]
		if !slices.Contains(genericPlaceholders, token) {
			return token
		}
		rest = rest[start+end+1:]
	}
}

// genericCheckXPaths compiles every configured expression against a throwaway
// document, turning a broken selector into a clear configuration error.
func genericCheckXPaths(exprs ...string) error {
	doc := engine.ParseHTML([]byte(`<html><body><div><a href="/x">x</a><p>p</p></div></body></html>`))
	if doc == nil {
		return errors.New("generic: could not build the XPath check document")
	}
	for _, expr := range exprs {
		if strings.TrimSpace(expr) == "" {
			continue
		}
		if err := genericTryXPath(doc, expr); err != nil {
			return err
		}
	}
	return nil
}

// genericTryXPath evaluates expr and reports the panic htmlquery raises for an
// expression it cannot compile.
func genericTryXPath(doc *html.Node, expr string) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("generic: invalid XPath %q: %v", expr, recovered)
		}
	}()
	engine.Find(doc, expr)
	return nil
}

// genericBaseURL prefers the configured base_url and falls back to the origin
// of search_url, which is what relative result links resolve against.
func genericBaseURL(baseURL, searchURL string) string {
	if base := strings.TrimSpace(baseURL); base != "" {
		return base
	}
	parsed, err := url.Parse(searchURL)
	if err != nil || parsed.Host == "" {
		return searchURL
	}
	return parsed.Scheme + "://" + parsed.Host
}

// genericStringMap converts a YAML map option into a plain string map.
func genericStringMap(raw map[string]any) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]string, len(raw))
	for key, value := range raw {
		out[key] = fmt.Sprint(value)
	}
	return out
}

// genericText evaluates a configured selector and returns its text. An
// attribute selector (".../@title") yields the attribute instead.
func genericText(node *html.Node, expr string) string {
	if expr == "" || node == nil {
		return ""
	}
	if strings.Contains(expr, "/@") {
		return engine.CleanSpace(engine.FindAttr(node, expr))
	}
	return engine.FindText(node, expr)
}

// genericAttribute evaluates a configured selector for a URL: an attribute
// selector yields the attribute, a node selector yields its href, and as a
// last resort the node's text (engines that print the URL as text).
func genericAttribute(node *html.Node, expr string) string {
	if expr == "" || node == nil {
		return ""
	}
	if strings.Contains(expr, "/@") {
		return strings.TrimSpace(engine.FindAttr(node, expr))
	}
	target := engine.FindOne(node, expr)
	if target == nil {
		return ""
	}
	if href := strings.TrimSpace(engine.Attr(target, "href")); href != "" {
		return href
	}
	return engine.Text(target)
}

// genericIsHTTPURL rejects javascript:, mailto: and other non-web links.
func genericIsHTTPURL(raw string) bool {
	lower := strings.ToLower(raw)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}
