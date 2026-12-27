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

// threeSixtySearch is 360search, the web index of Qihoo 360 (so.com), one of the
// three large Chinese indexes next to Baidu and Sogou.
//
// The result page is server rendered. One organic hit is an `li.res-list` whose
// heading is `h3.res-title > a`:
//
//	<li class="res-list">
//	  <h3 class="res-title">
//	    <a data-mdurl="https://target/" href="https://www.so.com/link?m=…">Title</a>
//	  </h3>
//	  <p class="res-desc">Snippet</p>                 (one snippet variant)
//	  <span class="res-list-summary">Snippet</span>   (the other)
//
// href is click tracking that cannot be resolved without a second request, so
// the target is read from `data-mdurl`; the redirect stays the fallback for the
// cards that carry no attribute (360's own 百科 hits). Cards without an
// `h3.res-title` — the AI answer box, the "related questions" list — are
// dropped by construction, which is what keeps the AI card's inline script out
// of the results.
//
// Measured with curl on 2026-12-27 against https://www.so.com/s?q=golang :
//
//   - a cold client is answered 302 → the same URL plus `Set-Cookie: WZWS4=…`.
//     The netx client keeps cookies and follows the hop, so the engine never
//     needs a warm-up request of its own;
//   - one page carries six organic hits next to the AI card;
//   - `pn` is the page number (pn=2 renders a different list);
//   - `adv_t=d|w|m|y` is the time range knob of the upstream port, but the
//     result list did not change when it was probed, so the engine does not
//     claim time range support.
type threeSixtySearch struct{ *engine.Base }

const (
	// threeSixtySearchURL is the search host; "base_url" in settings overrides it.
	threeSixtySearchURL = "https://www.so.com"
	// threeSixtySnippetRunes is the display budget, ellipsis included.
	threeSixtySnippetRunes = 300
	// threeSixtyResultXPath selects one hit per list item. The class token
	// match keeps a future "res-list-…" class from being picked up.
	threeSixtyResultXPath = `//li[contains(concat(" ", normalize-space(@class), " "), " res-list ")]`
	// threeSixtyTitleXPath selects the heading anchor of a hit.
	threeSixtyTitleXPath = `.//h3[contains(@class, "res-title")]/a`
)

func init() {
	engine.Register("360search", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newThreeSixtySearch(cfg), nil
	})
}

// newThreeSixtySearch builds the engine with its default metadata. The test
// calls it through the registry so it covers init() as well.
func newThreeSixtySearch(cfg config.EngineConfig) *threeSixtySearch {
	return &threeSixtySearch{Base: engine.NewBase(cfg, engine.Info{
		Name:       "360search",
		Key:        "360search",
		Shortcut:   "360so",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

// baseURL honours the per-engine "base_url" override, like the other adapters.
func (t *threeSixtySearch) baseURL() string {
	return strings.TrimSuffix(t.Config().ExtraStr("base_url", threeSixtySearchURL), "/")
}

// threeSixtyAcceptLanguage prefers the query language and falls back to
// Simplified Chinese, which is the index's own default.
func threeSixtyAcceptLanguage(language string) string {
	lang := strings.ToLower(strings.TrimSpace(language))
	if lang == "" || lang == "auto" || lang == "all" {
		return "zh-CN,zh;q=0.9,en;q=0.8"
	}
	if lang == "zh" {
		return "zh-CN,zh;q=0.9,en;q=0.5"
	}
	return lang + ",zh;q=0.7,en;q=0.5"
}

func (t *threeSixtySearch) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := t.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}
	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", query)
	// pn is the page number, not an offset: pn=2 is the second page.
	args.Set("pn", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, t.baseURL()+"/s?"+args.Encode())
	req.SetHeader("Accept-Language", threeSixtyAcceptLanguage(q.Language))
	return req, nil
}

func (t *threeSixtySearch) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("360search: parse error, empty document")
	}
	items := engine.Find(doc, threeSixtyResultXPath)
	if len(items) == 0 {
		return nil, fmt.Errorf("360search: unexpected markup: no res-list items")
	}

	base := t.baseURL()
	out := &engine.Results{}
	seen := make(map[string]bool)
	for _, item := range items {
		link := engine.FindOne(item, threeSixtyTitleXPath)
		if link == nil {
			continue
		}
		title := engine.Text(link)
		// data-mdurl is the target; the href of the same anchor is the
		// so.com/link redirect, kept only when the attribute is missing.
		href := engine.FirstNonEmpty(engine.Attr(link, "data-mdurl"), engine.Attr(link, "href"))
		href = engine.AbsURL(base, href)
		if title == "" || !strings.HasPrefix(href, "http") {
			continue
		}
		if seen[href] {
			continue
		}
		seen[href] = true

		content := engine.FirstNonEmpty(
			engine.FindText(item, `.//p[@class="res-desc"]`),
			engine.FindText(item, `.//span[contains(@class, "res-list-summary")]`),
		)

		out.Add(t.Info().Name, models.Result{
			URL:     href,
			Title:   title,
			Content: threeSixtyClip(content, threeSixtySnippetRunes),
		})
	}

	return out, nil
}

// threeSixtyClip truncates s to at most max runes, marking the cut.
func threeSixtyClip(s string, max int) string {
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
