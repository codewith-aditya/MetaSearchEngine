package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// nineToFiveMac scrapes the site search, a WordPress query rendered on the
// server: one hit is `<article class="article feature search … is-clickable-card">`
// with the headline in `h3 > a.article__title-link`, the date label in
// `span.meta__post-date` ("Dec 18 2026") and a standfirst in the following
// `p`.
//
// The listing is Apple centric and frequently links to the sister site, so a
// hit may point at 9to5google.com; the absolute URL of the card is kept as is.
type nineToFiveMac struct{ *engine.Base }

const (
	// nineToFiveSearchURL is the search endpoint; paging is /page/<n>/.
	nineToFiveSearchURL = "https://9to5mac.com"
	// nineToFiveMaxPage keeps the fan-out bounded; the site pages further.
	nineToFiveMaxPage = 5
	// nineToFiveSnippetRunes is the display budget, ellipsis included.
	nineToFiveSnippetRunes = 300
	// nineToFiveCardXPath selects the hits of the search river. "article" alone
	// would also match the header and footer teasers, which are not results;
	// the sidebar variant is a strip of 9to5toys deal cards, not stories.
	nineToFiveCardXPath = `//main//article[contains(concat(" ", normalize-space(@class), " "), " is-clickable-card ")
		and not(contains(concat(" ", normalize-space(@class), " "), " sidebar "))]`
	// nineToFiveDateLayout is the label format of meta__post-date.
	nineToFiveDateLayout = "Jan 2 2006"
)

func init() {
	engine.Register("9to5mac", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newNineToFiveEngine(cfg), nil
	})
}

// newNineToFiveEngine builds the engine with its default metadata.
func newNineToFiveEngine(cfg config.EngineConfig) *nineToFiveMac {
	return &nineToFiveMac{Base: engine.NewBase(cfg, engine.Info{
		Name:       "9to5mac",
		Key:        "9to5mac",
		Shortcut:   "9to5",
		Categories: engine.JoinCategories(models.CategoryNews, models.CategoryIT),
		Paging:     true,
		MaxPage:    nineToFiveMaxPage,
		Weight:     1.0,
	})}
}

func (n *nineToFiveMac) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > n.Info().MaxPage {
		return nil, nil
	}
	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("s", query)

	target := nineToFiveSearchURL + "/"
	if page > 1 {
		target += "page/" + strconv.Itoa(page) + "/"
	}

	req := netx.NewRequest(http.MethodGet, target+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (n *nineToFiveMac) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("9to5mac: parse error, empty document")
	}
	cards := engine.Find(doc, nineToFiveCardXPath)
	if len(cards) == 0 {
		return nil, fmt.Errorf("9to5mac: unexpected markup: no result cards")
	}

	out := &engine.Results{}
	seen := map[string]struct{}{}
	for _, card := range cards {
		link := engine.AbsURL(nineToFiveSearchURL, engine.FirstNonEmpty(
			engine.FindAttr(card, `.//h3/a[contains(@class,"article__title-link")]/@href`),
			engine.FindAttr(card, `.//h3//a/@href`),
		))
		title := engine.CleanSpace(engine.FirstNonEmpty(
			engine.FindText(card, `.//a[contains(@class,"article__title-link")]`),
			engine.FindText(card, `.//h3//a`),
		))
		if title == "" || !strings.HasPrefix(link, "http") {
			continue
		}
		if _, dup := seen[link]; dup {
			continue
		}

		author := engine.CleanSpace(engine.FindText(card, `.//span[contains(@class,"author__link")]`))
		res := models.Result{
			URL:   link,
			Title: title,
			// Some cards of the listing are headline-only; the byline is the
			// only descriptive text they carry, so it stands in for a snippet.
			Content: nineToFiveClip(nineToFiveSnippet(card, author), nineToFiveSnippetRunes),
		}
		if published := nineToFiveDate(engine.FindText(card, `.//span[contains(@class,"meta__post-date")]`)); published != nil {
			res.PublishedDate = published
		}
		if author != "" {
			res.Metadata = map[string]string{"author": author}
		}

		seen[link] = struct{}{}
		out.Add(n.Info().Name, res)
	}

	return out, nil
}

// nineToFiveSnippet returns the standfirst of a card, falling back to the
// deal metadata of a promo card and then to the byline.
func nineToFiveSnippet(card *html.Node, author string) string {
	return engine.FirstNonEmpty(
		engine.FindText(card, `.//p`),
		engine.FindText(card, `.//span[contains(@class,"trending-deals__deal-meta")]`),
		author,
	)
}

// nineToFiveDate parses the card label ("Dec 18 2026"), which carries no
// comma and therefore misses every layout of engine.ParseDate.
func nineToFiveDate(value string) *time.Time {
	value = engine.CleanSpace(value)
	if value == "" {
		return nil
	}
	if t, err := time.Parse(nineToFiveDateLayout, value); err == nil {
		utc := t.UTC()
		return &utc
	}
	return engine.ParseDate(value)
}

// nineToFiveClip truncates s to at most max runes, marking the cut.
func nineToFiveClip(s string, max int) string {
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
