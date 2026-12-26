package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// itchio searches the itch.io store through the server rendered search page a
// browser gets. itch.io publishes no search API and needs no key; one request
// returns every hit. A hit is a div.game_cell[data-game_id]:
//
//	<div class="game_cell has_cover lazy_images" data-game_id="428942">
//	  <div class="game_cell_data">
//	    <div class="game_title">
//	      <a class="title game_link" href="https://comigo.itch.io/jsonbabel">JSONBabel</a>
//	    </div>
//	    <div class="game_text" title="...">An online tool for editing JSON ...</div>
//	    <div class="game_author"><a href="https://comigo.itch.io">Cosmo Myzrail Gorynych</a></div>
//	    <div class="game_rating" data-tooltip="4.14 average rating from 7 total ratings">...</div>
//	    <div class="game_platform"><span class="web_flag">Run in browser</span></div>
//	  </div>
//	</div>
//
// The title anchor already points at the author's itch.io subdomain, so no
// redirect has to be unwrapped. The search page is a single page: itch.io
// ignores a page parameter (/search?q=json&page=2 answers 200 with the page 1
// hits in the same order - verified on 2026-12-26), so Paging stays off and
// page 2 is not requested at all.
type itchio struct{ *engine.Base }

const (
	// itchioBase resolves relative hrefs, should the markup ever use them.
	itchioBase = "https://itch.io"
	// itchioSearchURL is the store search page.
	itchioSearchURL = itchioBase + "/search"
	// itchioCells selects result cards only. The page reuses "game_cell" as a
	// class prefix (game_cell_data, game_cell_tools), so the class is matched
	// on word boundaries, and a card always carries its numeric game id.
	itchioCells = `//div[contains(concat(' ', normalize-space(@class), ' '), ' game_cell ')][@data-game_id]`
	// itchioTimeout outlives the 4 s default: one answer is ~120 kB of HTML.
	itchioTimeout = 8 * time.Second
)

func init() {
	engine.Register("itchio", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &itchio{Base: engine.NewBase(cfg, engine.Info{
			Name:       "itchio",
			Key:        "itchio",
			Shortcut:   "itch",
			Categories: engine.JoinCategories("general"),
			Paging:     false,
			MaxPage:    1,
			Weight:     1.0,
			Timeout:    itchioTimeout,
		})}, nil
	})
}

func (i *itchio) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	// Single page: page 2..N is never asked for, the engine reports no hits.
	if max := i.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)

	req := netx.NewRequest(http.MethodGet, itchioSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8")
	return req, nil
}

func (i *itchio) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	// A bot wall arrives as a normal page, so netx cannot classify it.
	if strings.Contains(resp.Text(), "Just a moment...") {
		return nil, fmt.Errorf("itchio: Cloudflare challenge instead of results")
	}

	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("itchio: parse error, empty document")
	}

	out := &engine.Results{}
	for _, cell := range engine.Find(doc, itchioCells) {
		// The title anchor is the canonical link; the thumbnail repeats it.
		link := engine.FindOne(cell, `.//div[contains(@class,"game_title")]//a`)
		if link == nil {
			link = engine.FindOne(cell, `.//a[contains(@class,"game_link")]`)
		}
		title := engine.Text(link)
		href := engine.AbsURL(itchioBase, engine.Attr(link, "href"))
		if title == "" || !strings.HasPrefix(href, "http") {
			continue
		}

		// Five of the 54 cards of the capture carry no description, so the
		// snippet falls back to the author and the price.
		text := engine.FindOne(cell, `.//div[contains(@class,"game_text")]`)
		description := engine.Text(text)
		if description == "" {
			description = engine.CleanSpace(engine.Attr(text, "title"))
		}
		author := engine.FindText(cell, `.//div[contains(@class,"game_author")]/a`)
		price := engine.FindText(cell, `.//div[contains(@class,"price_tag")]//div[contains(@class,"price_value")]`)

		platforms := make([]string, 0, 2)
		for _, flag := range engine.Find(cell, `.//div[contains(@class,"game_platform")]//span`) {
			if value := engine.Text(flag); value != "" {
				platforms = append(platforms, value)
			}
		}

		rating := itchioRating(engine.Attr(engine.FindOne(cell, `.//div[contains(@class,"game_rating")]`), "data-tooltip"))

		res := models.Result{
			URL:     href,
			Title:   title,
			Content: itchioContent(description, author, platforms, price),
		}
		if meta := itchioMeta(author, platforms, price, rating); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(i.Info().Name, res)
	}

	return out, nil
}

// itchioContent renders "description · by author · Run in browser · $2.99".
func itchioContent(description, author string, platforms []string, price string) string {
	parts := make([]string, 0, 4)
	if description != "" {
		parts = append(parts, description)
	}
	if author != "" {
		parts = append(parts, "by "+author)
	}
	if len(platforms) > 0 {
		parts = append(parts, strings.Join(platforms, ", "))
	}
	if price != "" {
		parts = append(parts, price)
	}
	if len(parts) == 0 {
		return "on itch.io"
	}
	return strings.Join(parts, " · ")
}

// itchioMeta keeps the fields the snippet only names in passing.
func itchioMeta(author string, platforms []string, price, rating string) map[string]string {
	meta := map[string]string{}
	if author != "" {
		meta["author"] = author
	}
	if len(platforms) > 0 {
		meta["platforms"] = strings.Join(platforms, ", ")
	}
	if price != "" {
		meta["price"] = price
	}
	if rating != "" {
		meta["rating"] = rating
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// itchioRating trims the star tooltip ("4.14 average rating from 7 total
// ratings") down to the average. The star widths render the same number, but
// only as a CSS percentage.
func itchioRating(tooltip string) string {
	tooltip = engine.CleanSpace(tooltip)
	if idx := strings.Index(tooltip, " average rating"); idx > 0 {
		return strings.TrimSpace(tooltip[:idx])
	}
	return ""
}
