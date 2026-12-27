package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// techcrunch scrapes the site search, a WordPress query loop rendered on the
// server: the answer is one `ul.wp-block-post-template` whose `li.wp-block-post`
// items carry a `h3.loop-card__title > a.loop-card__title-link`, a `time` with
// the machine readable date, and the category and author next to it.
//
// The page holds a second, unrelated post list ("Latest"), so the parser walks
// the first template only; taking every li on the page would append a handful
// of stories the query never asked for. There is no excerpt in a card, so the
// snippet is built from the category and the byline — the two facts the card
// actually shows.
type techcrunch struct{ *engine.Base }

const (
	// techcrunchSearchURL is the search endpoint; paging is appended as
	// /page/<n>/.
	techcrunchSearchURL = "https://techcrunch.com"
	// techcrunchMaxPage keeps the fan-out bounded; the site pages further.
	techcrunchMaxPage = 5
	// techcrunchSnippetRunes is the display budget, ellipsis included.
	techcrunchSnippetRunes = 300
	// techcrunchListXPath selects the result list. The head of the page also
	// carries a "Latest" loop; [1] is the search answer.
	techcrunchListXPath = `(//ul[contains(concat(" ", normalize-space(@class), " "), " wp-block-post-template ")])[1]`
	// techcrunchItemXPath is the fallback when the list wrapper changed: every
	// post card of the document, deduplicated by URL afterwards.
	techcrunchItemXPath = `//li[contains(concat(" ", normalize-space(@class), " "), " wp-block-post ")]`
)

func init() {
	engine.Register("techcrunch", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newTechcrunchEngine(cfg), nil
	})
}

// newTechcrunchEngine builds the engine with its default metadata.
func newTechcrunchEngine(cfg config.EngineConfig) *techcrunch {
	return &techcrunch{Base: engine.NewBase(cfg, engine.Info{
		Name:       "techcrunch",
		Key:        "techcrunch",
		Shortcut:   "tc",
		Categories: engine.JoinCategories(models.CategoryNews, models.CategoryIT),
		Paging:     true,
		MaxPage:    techcrunchMaxPage,
		Weight:     1.0,
	})}
}

func (t *techcrunch) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > t.Info().MaxPage {
		return nil, nil
	}
	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("s", query)

	// WordPress puts paging in the path, not in the query string.
	target := techcrunchSearchURL + "/"
	if page > 1 {
		target += "page/" + strconv.Itoa(page) + "/"
	}

	req := netx.NewRequest(http.MethodGet, target+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (t *techcrunch) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("techcrunch: parse error, empty document")
	}

	items := engine.Find(doc, techcrunchListXPath+`/li`)
	if len(items) == 0 {
		items = engine.Find(doc, techcrunchItemXPath)
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("techcrunch: unexpected markup: no post cards")
	}
	// The listing mixes articles with other post types (a tc_battlefield
	// company profile has no category and no byline, so it would be a
	// headline without a snippet). Keep type-post items when there are any.
	if posts := techcrunchPosts(items); len(posts) > 0 {
		items = posts
	}

	out := &engine.Results{}
	seen := map[string]struct{}{}
	for _, item := range items {
		anchor := engine.FirstNonEmpty(
			engine.FindAttr(item, `.//a[contains(@class,"loop-card__title-link")]/@href`),
			engine.FindAttr(item, `.//h3//a/@href`),
		)
		link := engine.AbsURL(techcrunchSearchURL, anchor)
		title := engine.CleanSpace(engine.FirstNonEmpty(
			engine.FindText(item, `.//a[contains(@class,"loop-card__title-link")]`),
			engine.FindText(item, `.//h3//a`),
		))
		if title == "" || !strings.HasPrefix(link, "http") {
			continue
		}
		if _, dup := seen[link]; dup {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: techcrunchClip(techcrunchContent(item), techcrunchSnippetRunes),
		}
		if published := engine.ParseDate(engine.FindAttr(item, `.//time/@datetime`)); published != nil {
			res.PublishedDate = published
		}
		if category := engine.FindText(item, `.//a[contains(@class,"loop-card__cat")]`); category != "" {
			res.Metadata = map[string]string{"section": category}
		}

		seen[link] = struct{}{}
		out.Add(t.Info().Name, res)
	}

	return out, nil
}

// techcrunchPosts keeps the items WordPress marks as regular posts.
func techcrunchPosts(items []*html.Node) []*html.Node {
	out := make([]*html.Node, 0, len(items))
	for _, item := range items {
		class := engine.Attr(item, "class")
		if class == "" || strings.Contains(" "+class+" ", " type-post ") {
			out = append(out, item)
		}
	}
	return out
}

// techcrunchContent builds the snippet from what a card carries: the category
// and the byline.
func techcrunchContent(item *html.Node) string {
	parts := make([]string, 0, 2)
	for _, expr := range []string{
		`.//a[contains(@class,"loop-card__cat")]`,
		`.//a[contains(@class,"loop-card__author")]`,
	} {
		if value := engine.CleanSpace(engine.FindText(item, expr)); value != "" && !techcrunchHas(parts, value) {
			parts = append(parts, value)
		}
	}
	return strings.Join(parts, " · ")
}

// techcrunchHas reports whether value is already in list, case insensitively.
func techcrunchHas(list []string, value string) bool {
	for _, seen := range list {
		if strings.EqualFold(seen, value) {
			return true
		}
	}
	return false
}

// techcrunchClip truncates s to at most max runes, marking the cut.
func techcrunchClip(s string, max int) string {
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
