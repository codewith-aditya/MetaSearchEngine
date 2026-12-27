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

// theConversation scrapes the site's own search page, which is server rendered:
// one hit is `<article class="result published">` with the headline in
// `h3 > a`, the publication timestamp in `time[datetime]`, the author and
// affiliation in `p.byline`, and a standfirst in the remaining `p`.
//
// The site answers ten hits per page and pages with `&page=N`; both were
// verified live, and page 2 of "climate" repeats no URL of page 1.
type theConversation struct{ *engine.Base }

const (
	// theConversationSearchURL is the server rendered search endpoint.
	theConversationSearchURL = "https://theconversation.com/us/search"
	// theConversationSiteURL resolves the relative headline links.
	theConversationSiteURL = "https://theconversation.com"
	// theConversationMaxPage keeps the fan-out bounded.
	theConversationMaxPage = 5
	// theConversationSnippetRunes is the display budget, ellipsis included.
	theConversationSnippetRunes = 300
	// theConversationCardXPath selects a result. "result" is a whole token on
	// the article, so "results-summary" and friends are not cards.
	theConversationCardXPath = `//article[contains(concat(" ", normalize-space(@class), " "), " result ")]`
)

func init() {
	engine.Register("theconversation", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newTheConversationEngine(cfg), nil
	})
}

// newTheConversationEngine builds the engine with its default metadata.
func newTheConversationEngine(cfg config.EngineConfig) *theConversation {
	return &theConversation{Base: engine.NewBase(cfg, engine.Info{
		Name:       "theconversation",
		Key:        "theconversation",
		Shortcut:   "conv",
		Categories: engine.JoinCategories(models.CategoryNews),
		Paging:     true,
		MaxPage:    theConversationMaxPage,
		Weight:     1.0,
	})}
}

func (c *theConversation) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > c.Info().MaxPage {
		return nil, nil
	}
	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", query)
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, theConversationSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (c *theConversation) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("theconversation: parse error, empty document")
	}
	cards := engine.Find(doc, theConversationCardXPath)
	if len(cards) == 0 {
		return nil, fmt.Errorf("theconversation: unexpected markup: no result articles")
	}

	out := &engine.Results{}
	seen := map[string]struct{}{}
	for _, card := range cards {
		link := engine.AbsURL(theConversationSiteURL, engine.FirstNonEmpty(
			engine.FindAttr(card, `.//h3/a/@href`),
			engine.FindAttr(card, `.//h2/a/@href`),
		))
		title := engine.CleanSpace(engine.FirstNonEmpty(
			engine.FindText(card, `.//h3/a`),
			engine.FindText(card, `.//h2/a`),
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
			Content: theConversationClip(theConversationSnippet(card), theConversationSnippetRunes),
		}
		if published := engine.ParseDate(engine.FindAttr(card, `.//time/@datetime`)); published != nil {
			res.PublishedDate = published
		}
		// The byline is "Author, University"; it is provenance, not a snippet,
		// so it goes to Metadata and stays out of the headline text.
		if byline := engine.CleanSpace(engine.FindText(card, `.//p[contains(@class,"byline")]`)); byline != "" {
			res.Metadata = map[string]string{"author": byline}
		}

		seen[link] = struct{}{}
		out.Add(c.Info().Name, res)
	}

	return out, nil
}

// theConversationSnippet returns the standfirst: the first paragraph of the
// card that is not the byline.
func theConversationSnippet(card *html.Node) string {
	for _, node := range engine.Find(card, `.//p`) {
		if strings.Contains(engine.Attr(node, "class"), "byline") {
			continue
		}
		if text := engine.Text(node); text != "" {
			return text
		}
	}
	return ""
}

// theConversationClip truncates s to at most max runes, marking the cut.
func theConversationClip(s string, max int) string {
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
