package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// brave is the Brave Search WEB engine. search.brave.com answers a plain GET
// with a fully server rendered page; the organic hits are
// `div.snippet[data-type="web"]` blocks.
//
// One trap: every organic hit currently points at an opaque
// `/go/v1/<token>` "URL cloak", and the token is only decoded by the page's own
// WebAssembly module (see `meta[name="url-cloak-wasm"]`, an OPRF-based scheme).
// The target URL is therefore not in the HTML at all, and the token is not a
// base64 payload that a parser could reverse. What the markup does carry is the
// source-site row: a favicon, the site name and a `cite.snippet-url` breadcrumb
// such as "https://pkg.go.dev › context". The engine rebuilds the link from that
// breadcrumb; a result without one is dropped rather than emitted with an
// unusable URL.
type brave struct{ *engine.Base }

// braveEndpoint is the HTML search endpoint; the same path serves every
// parameter combination this engine uses.
const braveEndpoint = "https://search.brave.com/search"

func init() {
	engine.Register("brave", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &brave{Base: engine.NewBase(cfg, engine.Info{
			Name:       "brave",
			Key:        "brave",
			Shortcut:   "br",
			Categories: engine.JoinCategories("general"),
			Paging:     true,
			MaxPage:    10,
			TimeRange:  true,
			Language:   true,
			SafeSearch: true,
			Weight:     1.0,
		})}, nil
	})
}

// Brave spells the freshness filter out as past day/week/month/year.
var braveTimeRange = map[string]string{"day": "pd", "week": "pw", "month": "pm", "year": "py"}

// Brave takes the level by name instead of a number.
var braveSafeSearch = map[int]string{0: "off", 1: "moderate", 2: "strict"}

// braveClass is the XPath predicate that matches one class token, so that
// "snippet" never also matches "snippet-url" or "search-snippet-title".
func braveClass(class string) string {
	return `contains(concat(" ", normalize-space(@class), " "), " ` + class + ` ")`
}

var (
	// One organic hit: <div class="snippet ..." data-pos="0" data-type="web">.
	braveResultsXPath = "//div[" + braveClass("snippet") + ` and @data-type = "web"]`
	// The whole hit is one anchor around the site row and the title.
	braveLinkXPath = ".//div[" + braveClass("result-content") + "]/a[@href]"
	// <div class="title search-snippet-title" title="...">Title</div>
	braveTitleXPath = ".//div[" + braveClass("title") + "]"
	// Site name row: <div class="site-name-content"><div>Go Packages</div>
	// <div class="url-wrapper"><cite class="snippet-url">...</cite></div></div>
	braveSiteXPath = ".//div[" + braveClass("site-name-content") + "]/div[1]"
	// <cite class="snippet-url">https://pkg.go.dev › context</cite>
	braveCiteXPath = ".//cite[" + braveClass("snippet-url") + "]"
	// <div class="generic-snippet"><div class="content">[date -] snippet</div>
	braveSnippetXPath = ".//div[" + braveClass("generic-snippet") + "]//div[" + braveClass("content") + "]"
	// Fallback body nodes used by the card style hits: the description line of
	// news/video cards and the question of an inline Q&A hit.
	braveDescriptionXPath = ".//div[" + braveClass("snippet-description") + "]"
	braveQuestionXPath    = ".//div[" + braveClass("inline-qa-question") + "]"
	// The date Brave prepends to some snippets: <span class="t-secondary">.
	braveDateXPath = "./span[" + braveClass("t-secondary") + "]"
	// The related-query chips at the bottom of the page.
	braveRelatedXPath = "//a[" + braveClass("related-query") + "]"
)

// braveLang maps the resolved query language to Brave's lang parameter, which
// takes the lowercase BCP 47 form ("en-us", "zh-cn"). An unresolved language is
// left to the endpoint's own geo default.
func braveLang(language string) string {
	switch language {
	case "", "auto", "all":
		return ""
	}
	return strings.ToLower(language)
}

func (b *brave) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > b.Info().MaxPage {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("source", "web")
	// Brave counts pages from zero; its own pagination links also turn
	// spellcheck off once you leave the first page.
	if page > 1 {
		args.Set("offset", fmt.Sprint(page-1))
		args.Set("spellcheck", "0")
	}
	if tf := engine.TimeRangeParam(q.TimeRange, braveTimeRange); tf != "" {
		args.Set("tf", tf)
	}
	// Always send the level: Brave's session default is "moderate", so an
	// explicit "off" is the only way to honour SafeSearch 0.
	args.Set("safesearch", engine.SafeSearchParam(q.SafeSearch, braveSafeSearch))
	lang := braveLang(q.Language)
	if lang != "" {
		args.Set("lang", lang)
	}
	if cc := traitRegion("brave", queryLocale(q)); cc != "" {
		args.Set("country", strings.ToLower(cc))
	}

	req := netx.NewRequest(http.MethodGet, braveEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	if lang != "" {
		req.SetHeader("Accept-Language", lang+","+strings.SplitN(lang, "-", 2)[0]+";q=0.9")
	} else {
		req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	}
	req.SetHeader("Referer", "https://search.brave.com/")
	return req, nil
}

func (b *brave) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("brave: parse error, empty document")
	}
	out := &engine.Results{}

	for _, item := range engine.Find(doc, braveResultsXPath) {
		link := engine.FindOne(item, braveLinkXPath)
		if link == nil {
			link = engine.FindOne(item, `.//a[@href]`)
		}
		target := braveTargetURL(item, engine.Attr(link, "href"))
		if target == "" {
			continue
		}

		site := engine.FindText(item, braveSiteXPath)
		title := engine.FindText(item, braveTitleXPath)
		if title == "" {
			title = engine.Attr(engine.FindOne(item, braveTitleXPath), "title")
		}
		if title == "" {
			title = engine.Attr(link, "title")
		}
		if title == "" {
			title = site
		}
		if title == "" {
			continue
		}

		content, published := braveSnippet(item)
		res := models.Result{
			URL:           target,
			Title:         title,
			Content:       content,
			PublishedDate: published,
		}
		if site != "" {
			// The source-site label row, kept for the UI instead of being
			// glued onto the snippet.
			res.Metadata = map[string]string{"site": site}
		}
		out.Add(b.Info().Name, res)
	}

	for _, a := range engine.Find(doc, braveRelatedXPath) {
		suggestion := braveRelatedQuery(engine.Attr(a, "href"))
		if suggestion == "" {
			suggestion = engine.Text(a)
		}
		if suggestion != "" {
			out.Suggestions = append(out.Suggestions, suggestion)
		}
	}

	// A bot wall or an error page carries no search form, so an empty result
	// list on such a page is an engine failure, not an empty answer.
	if len(out.Results) == 0 && !braveSearchPage(doc) {
		return nil, fmt.Errorf("brave: unexpected page, no search form")
	}

	return out, nil
}

// braveTargetURL returns the real target of a hit. Brave cloaks organic links
// as opaque /go/v1/<token> paths that only its WebAssembly module can decode,
// so the site breadcrumb is the only URL in the markup; the cloak path itself
// is never emitted because it resolves only inside a JavaScript session.
func braveTargetURL(item *html.Node, href string) string {
	if strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") {
		// Some templates (news cards, site links) are not cloaked.
		return engine.AbsURL("https://search.brave.com", href)
	}
	return braveURL(engine.FindText(item, braveCiteXPath))
}

// braveURL rebuilds a URL from Brave's source-site breadcrumb:
//
//	"https://pkg.go.dev › context"                 -> https://pkg.go.dev/context
//	"dev.to › pedro-silva-dev › golang-context-a3g" -> https://dev.to/pedro-silva-dev/golang-context-a3g
//	"reddit.com › r/golang › what even is context?" -> https://reddit.com/r/golang
//
// The last crumb is the page title rather than a path slug often enough that a
// segment holding a character a path cannot carry ends the path there: a
// shorter URL that resolves beats one that 404s.
func braveURL(cite string) string {
	cite = engine.CleanSpace(cite)
	if cite == "" {
		return ""
	}
	parts := strings.Split(cite, "›")

	host := strings.TrimSpace(parts[0])
	scheme := "https"
	if i := strings.Index(host, "://"); i > 0 {
		scheme = strings.ToLower(host[:i])
		host = host[i+3:]
	}
	host = strings.Trim(strings.TrimSpace(host), "/")
	if host == "" || !strings.Contains(host, ".") {
		return ""
	}

	var segments []string
	for _, part := range parts[1:] {
		segment := strings.TrimSpace(part)
		if segment == "" {
			continue
		}
		if !bravePathSegment(segment) {
			break
		}
		segments = append(segments, segment)
	}

	u := url.URL{Scheme: scheme, Host: host}
	if len(segments) > 0 {
		u.Path = "/" + strings.Join(segments, "/")
	}
	return u.String()
}

// bravePathSegment reports whether a breadcrumb can be a URL path segment.
func bravePathSegment(segment string) bool {
	return !strings.ContainsAny(segment, " ?#\t")
}

// braveSnippet returns the snippet text and, when Brave printed an absolute
// date in front of it, the publication date. Relative labels ("5 days ago")
// are dropped rather than guessed at.
func braveSnippet(item *html.Node) (string, *time.Time) {
	node := engine.FindOne(item, braveSnippetXPath)
	if node == nil {
		node = engine.FindOne(item, braveDescriptionXPath)
	}
	if node == nil {
		node = engine.FindOne(item, braveQuestionXPath)
	}
	content := engine.Text(node)
	if content == "" {
		return "", nil
	}

	dateNode := engine.FindOne(node, braveDateXPath)
	if dateNode == nil {
		return content, nil
	}
	label := engine.Text(dateNode)
	if strings.HasPrefix(content, label) {
		content = strings.TrimSpace(strings.TrimPrefix(content, label))
		content = strings.TrimSpace(strings.TrimPrefix(content, "-"))
	}
	return content, engine.ParseDate(strings.TrimSuffix(strings.TrimSpace(label), "-"))
}

// braveRelatedQuery reads the query out of a related-search chip, whose href is
// "/search?q=golang%20context&source=relatedQueries".
func braveRelatedQuery(href string) string {
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(u.Query().Get("q"))
}

// braveSearchPage reports whether the document is a Brave search page at all.
// The literal word "captcha" cannot be used as a bot-wall signal: every page
// ships it inside the embedded i18n string table ("Switch to traditional
// CAPTCHA"). The search form is present on every answer Brave renders and
// absent on a challenge or error page.
func braveSearchPage(doc *html.Node) bool {
	return engine.FindOne(doc, `//*[@data-testid = "searchform"]`) != nil
}
