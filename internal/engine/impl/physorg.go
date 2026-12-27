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

// physorg scrapes the site search, which is server rendered: one hit is a
// `div.sorted-article-content` holding the section ("Sustainability") and the
// publication date ("Dec 24, 2026") in two spans, the headline in
// `h4 > a.news-link`, and a standfirst in the following `p`.
//
// The site pages in the path: /search/?search=q&sort=date for page one and
// /search/page2.html?search=q&sort=date afterwards. Both were verified live.
type physorg struct{ *engine.Base }

const (
	// physorgSearchURL is the search endpoint without the paging suffix.
	physorgSearchURL = "https://phys.org/search/"
	// physorgSiteURL resolves the absolute links the cards already carry.
	physorgSiteURL = "https://phys.org"
	// physorgMaxPage keeps the fan-out bounded; the site pages further.
	physorgMaxPage = 5
	// physorgSnippetRunes is the display budget, ellipsis included.
	physorgSnippetRunes = 300
	// physorgCardXPath selects one hit. The wrapper class has been stable
	// through the 2024 and 2026 redesigns of the listing.
	physorgCardXPath = `//div[contains(@class,"sorted-article-content")]`
)

func init() {
	engine.Register("physorg", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newPhysorgEngine(cfg), nil
	})
}

// newPhysorgEngine builds the engine with its default metadata.
func newPhysorgEngine(cfg config.EngineConfig) *physorg {
	return &physorg{Base: engine.NewBase(cfg, engine.Info{
		Name:       "physorg",
		Key:        "physorg",
		Shortcut:   "phys",
		Categories: engine.JoinCategories(models.CategoryNews, models.CategoryScience),
		Paging:     true,
		MaxPage:    physorgMaxPage,
		Weight:     1.0,
	})}
}

func (p *physorg) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > p.Info().MaxPage {
		return nil, nil
	}
	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("search", query)
	// Newest first: the search index is small enough that relevance order
	// buries this week's coverage under a decade of press releases.
	args.Set("sort", "date")

	target := physorgSearchURL
	if page > 1 {
		target += "page" + strconv.Itoa(page) + ".html"
	}

	req := netx.NewRequest(http.MethodGet, target+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (p *physorg) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("physorg: parse error, empty document")
	}
	cards := engine.Find(doc, physorgCardXPath)
	if len(cards) == 0 {
		return nil, fmt.Errorf("physorg: unexpected markup: no result cards")
	}

	out := &engine.Results{}
	seen := map[string]struct{}{}
	for _, card := range cards {
		link := engine.AbsURL(physorgSiteURL, engine.FirstNonEmpty(
			engine.FindAttr(card, `.//a[contains(@class,"news-link")]/@href`),
			engine.FindAttr(card, `.//h4//a/@href`),
		))
		title := engine.CleanSpace(engine.FirstNonEmpty(
			engine.FindText(card, `.//a[contains(@class,"news-link")]`),
			engine.FindText(card, `.//h4//a`),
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
			Content: physorgClip(engine.FindText(card, `.//p`), physorgSnippetRunes),
		}
		if published := engine.ParseDate(physorgDateLabel(card)); published != nil {
			res.PublishedDate = published
		}
		if section := engine.CleanSpace(engine.FindText(card, `.//span[contains(@class,"text-info")]`)); section != "" {
			res.Metadata = map[string]string{"section": section}
		}

		seen[link] = struct{}{}
		out.Add(p.Info().Name, res)
	}

	return out, nil
}

// physorgDateLabel returns the human date of a card ("Dec 24, 2026"). The
// label sits in the upper-case span of the two-span header line; the section is
// the plain one, so the styles distinguish them.
func physorgDateLabel(card *html.Node) string {
	if label := engine.FindText(card, `.//span[contains(@class,"text-uppercase")]`); label != "" {
		return label
	}
	return ""
}

// physorgClip truncates s to at most max runes, marking the cut.
func physorgClip(s string, max int) string {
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
