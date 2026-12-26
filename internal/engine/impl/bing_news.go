package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/net/html"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// bingNews is Bing's news engine. /news/search answers with server rendered
// cards: `div.news-card.newsitem` carrying the target in data-url, an
// `a.title` anchor around the headline, a `div.source` label and a timestamp
// whose span has the absolute date in aria-label ("27/03/2019") next to the
// relative age ("5y").
type bingNews struct{ *engine.Base }

const (
	// bingNewsPageSize is the paging stride: Bing numbers news results from 1.
	bingNewsPageSize = 10

	// bingNewsCardXPath selects the result cards. Both class names are matched
	// as whole tokens, so "news-card-body" is not a card and neither is a
	// future "news-card-v2" wrapper.
	bingNewsCardXPath = `//div[contains(concat(" ", normalize-space(@class), " "), " newsitem ")
		or contains(concat(" ", normalize-space(@class), " "), " news-card ")]`
)

func init() {
	engine.Register("bing_news", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &bingNews{Base: engine.NewBase(cfg, engine.Info{
			Name:       "bing_news",
			Key:        "bing_news",
			Shortcut:   "bin",
			Categories: engine.JoinCategories("news"),
			Paging:     true,
			MaxPage:    10,
			TimeRange:  true,
			Weight:     1.0,
		})}, nil
	})
}

// bingNewsTimeRange maps the generic range onto the interval values of Bing's
// date filter. The menu stops at "Past 30 days", so a year has no filter and
// is requested unfiltered rather than silently narrowed.
var bingNewsTimeRange = map[string]string{
	"day":   "7",
	"week":  "8",
	"month": "9",
}

func (b *bingNews) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := b.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("first", fmt.Sprint((page-1)*bingNewsPageSize+1))
	if interval := engine.TimeRangeParam(q.TimeRange, bingNewsTimeRange); interval != "" {
		args.Set("qft", `interval="`+interval+`"`)
	}

	req := netx.NewRequest(http.MethodGet, "https://www.bing.com/news/search?"+args.Encode())
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	return req, nil
}

func (b *bingNews) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("bing_news: parse error, empty document")
	}
	out := &engine.Results{}
	seen := map[string]struct{}{}

	for _, card := range engine.Find(doc, bingNewsCardXPath) {
		href := engine.FirstNonEmpty(
			engine.FindAttr(card, `(.//a[contains(concat(" ", normalize-space(@class), " "), " title ")])[1]/@href`),
			engine.Attr(card, "data-url"),
			engine.Attr(card, "url"),
		)
		title := engine.FirstNonEmpty(
			engine.FindText(card, `(.//a[contains(concat(" ", normalize-space(@class), " "), " title ")])[1]//h2`),
			engine.FindText(card, `(.//a[contains(concat(" ", normalize-space(@class), " "), " title ")])[1]`),
			engine.Attr(card, "data-title"),
			engine.Attr(card, "title"),
		)
		if href == "" || title == "" {
			continue
		}
		link := engine.UnwrapBingURL(engine.AbsURL("https://www.bing.com", href))
		if _, dup := seen[link]; dup {
			continue
		}

		content := engine.FirstNonEmpty(
			engine.FindText(card, `.//div[contains(concat(" ", normalize-space(@class), " "), " snippet ")]`),
			engine.FindAttr(card, `.//div[contains(concat(" ", normalize-space(@class), " "), " snippet ")]/@title`),
			engine.FindText(card, `.//div[contains(concat(" ", normalize-space(@class), " "), " source ")]/a`),
		)

		seen[link] = struct{}{}
		result := models.Result{
			URL:     link,
			Title:   engine.CleanSpace(title),
			Content: engine.CleanSpace(content),
		}
		if published := bingNewsDate(card); published != nil {
			result.PublishedDate = published
		}
		out.Add(b.Info().Name, result)
	}

	return out, nil
}

// bingNewsDate returns the machine readable date of a card, or nil. Only real
// dates count: the relative label ("5y", "9 days ago") is not converted,
// because doing so would invent an absolute date from an approximation.
func bingNewsDate(card *html.Node) *time.Time {
	for _, attr := range engine.Find(card, `.//*[@datetime]/@datetime`) {
		if published := engine.ParseDate(engine.Text(attr)); published != nil {
			return published
		}
	}
	for _, span := range engine.Find(card, `.//span[@aria-label]`) {
		if published := engine.ParseDate(engine.Attr(span, "aria-label")); published != nil {
			return published
		}
	}
	return nil
}
