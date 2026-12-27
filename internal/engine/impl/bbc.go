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

// bbc scrapes the BBC's own search, which is server rendered: every hit is a
// `div[data-testid="default-promo"]` card carrying an `a.PromoLink` around a
// `p.PromoHeadline`, a short `p.Paragraph` standfirst and a metadata strip with
// the publication label ("17 December").
//
// The search covers the whole corporation, so one page mixes news articles with
// iPlayer episodes, Sounds programmes and topic hubs. Only news pages are kept:
// the iPlayer cards answer a different question, and a topic hub ("Climate") is
// an index rather than a story. That filter is why a page yields four to six
// hits instead of ten, which is the honest picture of what the site offers.
//
// The publication label carries no year ("17 December"), so it is not turned
// into a date; inventing a year would age a two-day-old story by twelve months
// in January. It is preserved verbatim in Metadata["published"] instead.
type bbc struct{ *engine.Base }

const (
	// bbcSearchURL is the server rendered search endpoint.
	bbcSearchURL = "https://www.bbc.co.uk/search"
	// bbcSiteURL resolves nothing today (the cards link absolutely) but keeps
	// AbsURL honest if a relative link ever shows up.
	bbcSiteURL = "https://www.bbc.co.uk"
	// bbcMaxPage keeps the fan-out bounded; the site pages further.
	bbcMaxPage = 5
	// bbcSnippetRunes is the display budget, ellipsis included.
	bbcSnippetRunes = 300
	// bbcCardXPath selects a result card. The data-testid survived the 2023 and
	// 2025 redesigns, unlike the hashed ssrcss-* class names next to it.
	bbcCardXPath = `//div[@data-testid="default-promo"]`
)

func init() {
	engine.Register("bbc", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newBbcEngine(cfg), nil
	})
}

// newBbcEngine builds the engine with its default metadata.
func newBbcEngine(cfg config.EngineConfig) *bbc {
	return &bbc{Base: engine.NewBase(cfg, engine.Info{
		Name:       "bbc",
		Key:        "bbc",
		Shortcut:   "bbc",
		Categories: engine.JoinCategories(models.CategoryNews),
		Paging:     true,
		MaxPage:    bbcMaxPage,
		Weight:     1.0,
	})}
}

func (b *bbc) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > b.Info().MaxPage {
		return nil, nil
	}
	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	// d=news_gnl is the scope the news tab of the site uses; the endpoint
	// accepts it and still mixes other services into the listing, which is why
	// Response filters on the link.
	args := url.Values{}
	args.Set("q", query)
	args.Set("d", "news_gnl")
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, bbcSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	req.SetHeader("Accept-Language", "en-GB,en;q=0.9")
	return req, nil
}

func (b *bbc) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("bbc: parse error, empty document")
	}
	cards := engine.Find(doc, bbcCardXPath)
	if len(cards) == 0 {
		return nil, fmt.Errorf("bbc: unexpected markup: no result cards")
	}

	out := &engine.Results{}
	seen := map[string]struct{}{}
	for _, card := range cards {
		link := engine.AbsURL(bbcSiteURL, engine.FirstNonEmpty(
			engine.FindAttr(card, `.//a[contains(@class,"PromoLink")]/@href`),
			engine.FindAttr(card, `.//a[@href]/@href`),
		))
		if !bbcIsNews(link) {
			continue
		}
		title := bbcTitle(card)
		if title == "" {
			continue
		}
		if _, dup := seen[link]; dup {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: bbcClip(engine.FindText(card, `.//p[contains(@class,"Paragraph")]`), bbcSnippetRunes),
		}
		// The strip holds a year-less publication label; it stays a label.
		if label := engine.FindText(card, `.//span[@type="published"]`); label != "" {
			res.Metadata = map[string]string{"published": label}
		}

		seen[link] = struct{}{}
		out.Add(b.Info().Name, res)
	}

	return out, nil
}

// bbcTitle returns the headline of a card. Video and audio cards repeat the
// text inside the accessible headline ("Why is flooding in Gaza so bad? Watch
// NowWhy is flooding in Gaza so bad?"), so the media marker is dropped and a
// doubled phrase collapsed back to one.
func bbcTitle(card *html.Node) string {
	title := engine.CleanSpace(engine.FirstNonEmpty(
		engine.FindText(card, `.//p[contains(@class,"PromoHeadline")]/span[@aria-hidden="false"]`),
		engine.FindText(card, `.//p[contains(@class,"PromoHeadline")]`),
		engine.FindText(card, `.//a[contains(@class,"PromoLink")]`),
	))
	for _, marker := range []string{"Watch Now", "Listen Now"} {
		title = engine.CleanSpace(strings.ReplaceAll(title, marker, " "))
	}
	return bbcCollapseDoubled(title)
}

// bbcCollapseDoubled turns "abc abc" into "abc", which is what the media cards
// produce: their accessible headline repeats the phrase, sometimes with a space
// or a full stop between the copies.
func bbcCollapseDoubled(title string) string {
	runes := []rune(title)
	norm := func(s string) string { return strings.TrimRight(strings.TrimSpace(s), ".!?…, ") }
	for i := 1; i < len(runes); i++ {
		left := strings.TrimSpace(string(runes[:i]))
		right := strings.TrimSpace(string(runes[i:]))
		if left != "" && norm(left) == norm(right) {
			// Keep the copy that ends with punctuation, when only one does.
			if strings.HasSuffix(right, ".") && !strings.HasSuffix(left, ".") {
				return right
			}
			return left
		}
	}
	return title
}

// bbcIsNews reports whether link is a BBC story or video rather than a topic
// hub, an iPlayer episode or a radio programme page.
func bbcIsNews(link string) bool {
	u, err := url.Parse(link)
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	if host != "bbc.co.uk" && host != "bbc.com" {
		return false
	}
	path := u.Path
	if !strings.HasPrefix(path, "/news/") {
		return false
	}
	// /news/topics/<id> is a hub, /news/articles/<id> and /news/videos/<id>
	// are stories.
	return !strings.HasPrefix(path, "/news/topics/")
}

// bbcClip truncates s to at most max runes, marking the cut.
func bbcClip(s string, max int) string {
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
