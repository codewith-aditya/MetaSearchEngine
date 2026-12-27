package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// yahooJapan is Yahoo! JAPAN's web search (search.yahoo.co.jp), still one of the
// two large indexes in Japan next to Google.
//
// The result page is server rendered. One organic hit is a card whose heading
// is `a.sw-Card__titleInner`:
//
//	<div class="sw-Card Algo …">
//	  <h3 class="sw-Card__titleMain"><span>Title</span></h3>
//	  … <span class="sw-Cite__textSiteName">Site</span><cite>URL</cite> …
//	  <p class="sw-Card__summary">
//	    <span class="util-Text--sub">2026/12/4</span>
//	    <span class="util-Delimiter">-</span>Snippet</p>
//
// The heading is spread over a site-name line and a citation line inside the
// same anchor, which is why the title is read from `h3.sw-Card__titleMain` and
// not from the anchor. The date label of a snippet is a sibling span, so it is
// parsed into PublishedDate and cut from the text.
//
// Measured with curl on 2026-12-27 against
// https://search.yahoo.co.jp/search?p=golang :
//
//   - 200 with ~759 kB and six organic hits, no bot wall, no JavaScript;
//   - `b` is the 1-based rank of the first hit: page 1 carries no b, page 2
//     uses b=11 and renders a different ten hits, i.e. the paging stride is 10.
type yahooJapan struct{ *engine.Base }

const (
	// yahooJapanSearchURL is the search host; "base_url" overrides it.
	yahooJapanSearchURL = "https://search.yahoo.co.jp"
	// yahooJapanPageSize is the paging stride of the `b` parameter.
	yahooJapanPageSize = 10
	// yahooJapanSnippetRunes is the display budget, ellipsis included.
	yahooJapanSnippetRunes = 300
	// yahooJapanCardXPath selects the cards that carry a heading anchor. The
	// class token match keeps the citation wrapper (sw-Card__titleCiteWrapper)
	// and every inner layout div out.
	yahooJapanCardXPath = `//div[contains(concat(" ", normalize-space(@class), " "), " sw-Card ")][.//a[contains(@class, "sw-Card__titleInner")]]`
	// yahooJapanDateLayout is the snippet date label ("2026/12/4").
	yahooJapanDateLayout = "2006/1/2"
)

func init() {
	engine.Register("yahoo_japan", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newYahooJapanEngine(cfg), nil
	})
}

// newYahooJapanEngine builds the engine with its default metadata.
func newYahooJapanEngine(cfg config.EngineConfig) *yahooJapan {
	return &yahooJapan{Base: engine.NewBase(cfg, engine.Info{
		Name:       "yahoo_japan",
		Key:        "yahoo_japan",
		Shortcut:   "yjp",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

func (y *yahooJapan) baseURL() string {
	return strings.TrimSuffix(y.Config().ExtraStr("base_url", yahooJapanSearchURL), "/")
}

// yahooJapanAcceptLanguage prefers the query language and keeps Japanese first
// otherwise.
func yahooJapanAcceptLanguage(language string) string {
	lang := strings.ToLower(strings.TrimSpace(language))
	if lang == "" || lang == "auto" || lang == "all" {
		return "ja-JP,ja;q=0.9,en;q=0.8"
	}
	if lang == "ja" {
		return "ja-JP,ja;q=0.9,en;q=0.5"
	}
	return lang + ",ja;q=0.6,en;q=0.5"
}

func (y *yahooJapan) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := y.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}
	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("p", query)
	if page > 1 {
		// b is the 1-based rank of the first hit of the page.
		args.Set("b", strconv.Itoa((page-1)*yahooJapanPageSize+1))
	}

	req := netx.NewRequest(http.MethodGet, y.baseURL()+"/search?"+args.Encode())
	req.SetHeader("Accept-Language", yahooJapanAcceptLanguage(q.Language))
	return req, nil
}

func (y *yahooJapan) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("yahoo_japan: parse error, empty document")
	}
	cards := engine.Find(doc, yahooJapanCardXPath)
	if len(cards) == 0 {
		return nil, fmt.Errorf("yahoo_japan: unexpected markup: no result cards")
	}

	out := &engine.Results{}
	seen := make(map[string]bool)
	for _, card := range cards {
		link := engine.FindOne(card, `.//a[contains(@class, "sw-Card__titleInner")]`)
		if link == nil {
			continue
		}
		title := engine.FirstNonEmpty(
			engine.FindText(card, `.//h3[contains(@class, "sw-Card__titleMain")]`),
			engine.FindText(card, `.//h3`),
		)
		href := engine.AbsURL(y.baseURL(), engine.Attr(link, "href"))
		if title == "" || !strings.HasPrefix(href, "http") || yahooJapanIsModuleLink(href) {
			continue
		}
		if seen[href] {
			continue
		}
		seen[href] = true

		content := engine.FindText(card, `.//p[contains(@class, "sw-Card__summary")]`)
		var published *time.Time
		if label := engine.FindText(card, `.//p[contains(@class, "sw-Card__summary")]//span[contains(@class, "util-Text--sub")]`); label != "" {
			published = yahooJapanDate(label)
			// The label is the first text of the paragraph; drop it and the
			// delimiter that follows, so the snippet is just the snippet.
			if strings.HasPrefix(content, label) {
				content = strings.TrimSpace(strings.TrimPrefix(content, label))
				content = strings.TrimLeft(content, " -–—")
			}
		}

		res := models.Result{
			URL:     href,
			Title:   title,
			Content: yahooJapanClip(content, yahooJapanSnippetRunes),
		}
		if published != nil {
			res.PublishedDate = published
		}
		if site := engine.FindText(card, `.//span[contains(@class, "sw-Cite__textSiteName")]`); site != "" {
			res.Metadata = map[string]string{"site": site}
		}

		out.Add(y.Info().Name, res)
	}

	return out, nil
}

// yahooJapanDate parses the snippet date label, which has no zero padding
// ("2026/12/4") and therefore misses the shared layouts.
func yahooJapanDate(value string) *time.Time {
	value = engine.CleanSpace(value)
	if value == "" {
		return nil
	}
	if t, err := time.Parse(yahooJapanDateLayout, value); err == nil {
		utc := t.UTC()
		return &utc
	}
	return engine.ParseDate(value)
}

// yahooJapanIsModuleLink reports whether a link points at the search host's own
// modules (video, images, "more" pages) rather than at a result site.
// news.yahoo.co.jp is a real destination and stays.
func yahooJapanIsModuleLink(link string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, "search.yahoo.co.jp")
}

// yahooJapanClip truncates s to at most max runes, marking the cut.
func yahooJapanClip(s string, max int) string {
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
