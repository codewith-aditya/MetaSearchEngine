package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// tildes scrapes Tildes' server rendered search page. No account is needed:
// the page is identical for anonymous visitors (the header just offers a log-in
// link) and for members, so nothing is gated behind the login wall.
//
// The listing is one <ol class="topic-listing"> of <article class="topic">:
// a link topic points at the submitted page, a text topic at its own thread,
// and only text topics carry an excerpt (the site's own abbreviated summary).
// For link topics the snippet is rebuilt from the group, the tags, the vote and
// comment counters, because Tildes publishes no description for them.
//
// One page carries up to fifty topics, which is plenty for a merged result
// list, and the site pages with an `after=<topic id>` cursor ("Next") that a
// numeric page number cannot express: ?page=2 answers the very same listing. The
// only date filter is the fixed 1h/12h/24h/3d select, so month and year have no
// equivalent. Paging and TimeRange are therefore off — the engine reports what
// it can actually do instead of claiming options it would silently ignore.
type tildes struct{ *engine.Base }

const (
	// tildesSearchURL is the server rendered search endpoint.
	tildesSearchURL = "https://tildes.net/search"
	// tildesBaseURL resolves the relative links of the listing.
	tildesBaseURL = "https://tildes.net"
	// tildesSnippetRunes is the display budget, ellipsis included.
	tildesSnippetRunes = 300
)

func init() {
	engine.Register("tildes", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newTildesEngine(cfg), nil
	})
}

// newTildesEngine builds the engine with its default metadata. The test calls it
// directly, so it asserts the same Info the registry serves.
func newTildesEngine(cfg config.EngineConfig) *tildes {
	return &tildes{Base: engine.NewBase(cfg, engine.Info{
		Name:       "tildes",
		Key:        "tildes",
		Shortcut:   "ti",
		Categories: engine.JoinCategories(models.CategorySocialMedia),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

func (t *tildes) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// The listing is one page; the site's own "Next" link carries an opaque
	// after=<topic id> cursor that the numeric page contract cannot express.
	if q.PageNo > 1 {
		return nil, nil
	}
	if strings.TrimSpace(q.Query) == "" {
		return nil, nil
	}

	// No order parameter: the site's own default (newest) is the ranking the
	// search form submits when a visitor just types a query, and the other
	// orders (votes, comments, activity) are popularity filters rather than
	// relevance.
	args := url.Values{}
	args.Set("q", q.Query)

	req := netx.NewRequest(http.MethodGet, tildesSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (t *tildes) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("tildes: parse error: no document")
	}

	items := engine.Find(doc, `//ol[contains(@class,'topic-listing')]/li/article[contains(@class,'topic')]`)
	if len(items) == 0 {
		items = engine.Find(doc, `//article[starts-with(@id,'topic-')]`)
	}
	if len(items) == 0 && !tildesSearchPage(resp.Body) {
		return nil, fmt.Errorf("tildes: unexpected markup: no topic listing")
	}

	out := &engine.Results{}
	for _, item := range items {
		titleAnchor := engine.FindOne(item, `.//h1[contains(@class,'topic-title')]/a`)
		if titleAnchor == nil {
			titleAnchor = engine.FindOne(item, `.//*[contains(@class,'topic-title')]//a`)
		}
		title := engine.Text(titleAnchor)
		link := strings.TrimSpace(engine.UnwrapSearchURL(engine.AbsURL(tildesBaseURL, engine.Attr(titleAnchor, "href"))))
		if title == "" || !strings.HasPrefix(link, "http") {
			continue
		}

		group := engine.CleanSpace(engine.FindText(item, `.//span[contains(@class,'topic-group')]/a`))
		kind := engine.CleanSpace(engine.FindText(item, `.//span[contains(@class,'topic-content-type')]`))
		votes := engine.CleanSpace(engine.FindText(item, `.//span[contains(@class,'topic-voting-votes')]`))
		comments := engine.CleanSpace(engine.FindText(item, `.//div[contains(@class,'topic-info-comments')]`))
		domain := engine.CleanSpace(engine.FindAttr(item, `.//div[contains(@class,'topic-info-source')]/@title`))
		if domain == "" {
			// The attribute is the stable copy; the text also carries the icon
			// div, so it is only the fallback.
			domain = engine.CleanSpace(engine.FindText(item, `.//div[contains(@class,'topic-info-source')]`))
		}
		excerpt := engine.FindText(item, `.//details[contains(@class,'topic-text-excerpt')]/summary/span`)

		tags := make([]string, 0, 4)
		for _, tag := range engine.Find(item, `.//ul[contains(@class,'topic-tags')]/li/a`) {
			if value := engine.Text(tag); value != "" {
				tags = append(tags, value)
			}
		}

		res := models.Result{
			URL:   link,
			Title: title,
			Content: tildesClip(tildesContent(excerpt, domain, group, tags, votes, comments),
				tildesSnippetRunes),
			Metadata: tildesMeta(map[string]string{
				"group":      group,
				"tags":       strings.Join(tags, ", "),
				"votes":      votes,
				"comments":   comments,
				"type":       kind,
				"domain":     domain,
				"author":     engine.CleanSpace(engine.Attr(item, "data-topic-posted-by")),
				"discussion": engine.AbsURL(tildesBaseURL, engine.FindAttr(item, `.//div[contains(@class,'topic-info-comments')]/a/@href`)),
			}),
		}
		if published := engine.ParseDate(engine.FindAttr(item, `.//time/@datetime`)); published != nil {
			res.PublishedDate = published
		}
		out.Add(t.Info().Name, res)
	}

	return out, nil
}

// tildesSearchPage reports whether the body is a Tildes search page. A query
// without hits is not an empty listing: the site drops the <ol> entirely and
// prints "No topics found" under the same search-context header. Both shapes
// mean "no results"; anything else (a block page, an error) is a broken engine
// and must be reported as such instead of as an empty result page.
func tildesSearchPage(body []byte) bool {
	doc := engine.ParseHTML(body)
	for _, marker := range []string{
		`//ol[contains(@class,'topic-listing')]`,
		`//div[contains(@class,'site-header-context')]`,
		`//*[contains(text(),'No topics found')]`,
	} {
		if engine.FindOne(doc, marker) != nil {
			return true
		}
	}
	return false
}

// tildesContent prefers the site's own excerpt for text topics and rebuilds a
// snippet from the metadata for link topics, which carry no description.
func tildesContent(excerpt, domain, group string, tags []string, votes, comments string) string {
	if excerpt != "" {
		return excerpt
	}
	parts := make([]string, 0, 5)
	for _, value := range []string{domain, group} {
		if value != "" {
			parts = append(parts, value)
		}
	}
	if len(tags) > 0 {
		parts = append(parts, strings.Join(tags, ", "))
	}
	if votes != "" {
		parts = append(parts, votes+" votes")
	}
	if comments != "" {
		parts = append(parts, comments)
	}
	return strings.Join(parts, " · ")
}

// tildesMeta drops the empty entries so the UI shows only what the topic has.
func tildesMeta(values map[string]string) map[string]string {
	meta := make(map[string]string, len(values))
	for key, value := range values {
		if value = engine.CleanSpace(value); value != "" {
			meta[key] = value
		}
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// tildesClip truncates s to at most max runes, marking the cut.
func tildesClip(s string, max int) string {
	s = engine.CleanSpace(s)
	if s == "" || max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	// The ellipsis counts against the budget, so a snippet never exceeds max runes.
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
