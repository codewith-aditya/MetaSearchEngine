package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// lobsters scrapes the site's own search page, because search.json does not
// exist: /search answers 404 with the HTML 404 page, while /search?q= returns
// the rendered result list.
//
// lobste.rs runs an Anubis proof-of-work wall that challenges every
// browser-shaped User-Agent (Chrome, Firefox, Safari, Edge all get the
// "Making sure you're not a bot!" page with a 200 status) and serves the real
// result list to a client that names itself. The engine therefore presents its
// own agent instead of netx's rotating browser identity; without it the parser
// would find no <ol class="stories"> and the engine would answer empty rather
// than fail.
//
// One hit is an <li id="story_…"> inside that list: the headline links to the
// submitted page, and the byline carries tags, domain, submitter, date, votes
// and the comment count.
type lobsters struct{ *engine.Base }

const (
	// lobstersSearchURL is the server rendered search endpoint.
	lobstersSearchURL = "https://lobste.rs/search"
	// lobstersSiteURL resolves the relative links of the listing.
	lobstersSiteURL = "https://lobste.rs"
	// lobstersUA is a truthful, non-browser agent: Anubis walled the browser
	// ones, and a named client gets the page without solving the challenge.
	lobstersUA = "metasucherengine/0.1 (metasearch; no JavaScript)"
	// lobstersMaxPage keeps the fan-out bounded; the site pages well beyond it.
	lobstersMaxPage = 5
	// lobstersSnippetRunes is the display budget, ellipsis included.
	lobstersSnippetRunes = 300
)

func init() {
	engine.Register("lobsters", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newLobstersEngine(cfg), nil
	})
}

// newLobstersEngine builds the engine with its default metadata. The test calls
// it directly, so it asserts the same Info the registry serves.
func newLobstersEngine(cfg config.EngineConfig) *lobsters {
	return &lobsters{Base: engine.NewBase(cfg, engine.Info{
		Name:       "lobsters",
		Key:        "lobsters",
		Shortcut:   "lob",
		Categories: engine.JoinCategories(models.CategoryIT, models.CategoryNews),
		Paging:     true,
		MaxPage:    lobstersMaxPage,
		Weight:     1.0,
	})}
}

func (l *lobsters) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > l.Info().MaxPage {
		return nil, nil
	}
	if strings.TrimSpace(q.Query) == "" {
		return nil, nil
	}

	// what=stories narrows the search to submissions (the site also indexes
	// comments), order=relevance asks for the ranking the site's own "Relevance"
	// radio button uses.
	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("what", "stories")
	args.Set("order", "relevance")
	if page > 1 {
		args.Set("page", strconv.Itoa(page))
	}

	req := netx.NewRequest(http.MethodGet, lobstersSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	req.SetHeader("User-Agent", lobstersUA)
	return req, nil
}

func (l *lobsters) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("lobsters: parse error: no document")
	}

	items := engine.Find(doc, `//ol[contains(@class,'stories')]/li[contains(@class,'story')]`)
	if len(items) == 0 {
		// The listing has kept the same <li id="story_…"> shape through two
		// redesigns; without either selector the page is a wall, not a result
		// list, so say so instead of answering "no results".
		items = engine.Find(doc, `//li[starts-with(@id,'story_')]`)
	}
	if len(items) == 0 && !lobstersListingPresent(resp.Body) {
		return nil, fmt.Errorf("lobsters: unexpected markup: no story list")
	}

	out := &engine.Results{}
	for _, item := range items {
		titleAnchor := engine.FindOne(item, `.//h2[contains(@class,'link')]/a`)
		if titleAnchor == nil {
			titleAnchor = engine.FindOne(item, `.//a[contains(@class,'u-url')]`)
		}
		title := engine.Text(titleAnchor)
		link := engine.CleanSpace(engine.UnwrapSearchURL(engine.AbsURL(lobstersSiteURL, engine.Attr(titleAnchor, "href"))))
		if title == "" || !strings.HasPrefix(link, "http") {
			continue
		}

		tags := make([]string, 0, 4)
		for _, tag := range engine.Find(item, `.//ul[contains(@class,'tags')]/li/a`) {
			if value := engine.Text(tag); value != "" {
				tags = append(tags, value)
			}
		}
		domain := engine.CleanSpace(engine.FindText(item, `.//a[contains(@class,'domain')]`))
		author := engine.CleanSpace(engine.FindText(item, `.//a[contains(@class,'u-author')]`))
		votes := engine.CleanSpace(engine.FindText(item, `.//div[contains(@class,'voters')]/a`))
		comments := engine.CleanSpace(engine.FindText(item, `.//span[contains(@class,'comments_label')]/a`))
		discussion := engine.AbsURL(lobstersSiteURL, engine.FindAttr(item, `.//span[contains(@class,'comments_label')]/a/@href`))

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: lobstersClip(lobstersContent(domain, tags, votes, comments, author), lobstersSnippetRunes),
			Metadata: lobstersMeta(map[string]string{
				"domain":     domain,
				"author":     author,
				"votes":      votes,
				"comments":   comments,
				"tags":       strings.Join(tags, ", "),
				"discussion": discussion,
			}),
		}
		if published := engine.ParseDate(engine.FindAttr(item, `.//time/@datetime`)); published != nil {
			res.PublishedDate = published
		}
		out.Add(l.Info().Name, res)
	}

	return out, nil
}

// lobstersListingPresent reports whether the body is a Lobsters search page:
// an empty search still renders the results box and an (empty) stories list, so
// their absence means the answer was a different page (the Anubis wall, a
// captive portal) rather than "no hits".
func lobstersListingPresent(body []byte) bool {
	doc := engine.ParseHTML(body)
	return engine.FindOne(doc, `//div[contains(@class,'searchresults')]`) != nil ||
		engine.FindOne(doc, `//ol[contains(@class,'stories')]`) != nil
}

// lobstersContent rebuilds a snippet: a link aggregator ships no description, so
// the domain, the tags, the vote and comment counters and the submitter stand in
// for one.
func lobstersContent(domain string, tags []string, votes, comments, author string) string {
	parts := make([]string, 0, 5)
	if domain != "" {
		parts = append(parts, domain)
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
	if author != "" {
		parts = append(parts, "via "+author)
	}
	return strings.Join(parts, " · ")
}

// lobstersMeta drops the empty entries so the UI shows only what the story has.
func lobstersMeta(values map[string]string) map[string]string {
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

// lobstersClip truncates s to at most max runes, marking the cut.
func lobstersClip(s string, max int) string {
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
