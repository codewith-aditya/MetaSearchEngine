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

// baidu is Baidu's web search, the index that still dominates mainland China.
//
// The result page is server rendered. One organic hit is a `div.c-container`
// inside `#content_left`:
//
//	<div class="result c-container …" mu="https://target/">
//	  <h3><a href="http://www.baidu.com/link?url=…">Title</a></h3>
//	  <div data-module="abstract">Snippet</div>
//
// The anchor href is a click tracking redirect whose target cannot be decoded
// offline, so the result URL is the `mu` attribute Baidu writes next to it; the
// redirect stays the fallback for a card without `mu`. Snippets are either the
// `data-module="abstract"` block of the current markup or the older
// `div.c-abstract`, and are truncated to the display budget.
//
// Capture and region status, both measured on 2026-12-27:
//
//   - www.baidu.com is not reachable from this host: a TCP connect to port 443
//     times out (m.baidu.com too), and a rendering proxy that reaches the site
//     is answered with the 安全验证 captcha page instead of results;
//   - the fixture is therefore the byte-for-byte page the Internet Archive
//     stored for https://www.baidu.com/s?wd=test on 2026-12-26 (retrieved as
//     /web/20261226210708id_/…, 1,772,668 bytes of HTML after
//     Content-Encoding: gzip, eight organic hits);
//   - the page's own pager links to `/s?…&pn=10`, `pn=20`, … so `pn` is the
//     offset of the page and the stride is ten, which is the arithmetic the
//     engine uses; the `gpc=stf=…` time range filter is unverified, so it is
//     not claimed.
type baidu struct{ *engine.Base }

const (
	// baiduSearchURL is the search host; "base_url" overrides it.
	baiduSearchURL = "https://www.baidu.com"
	// baiduPerPage is the page size Baidu renders and therefore the `pn` stride.
	baiduPerPage = 10
	// baiduSnippetRunes is the display budget, ellipsis included.
	baiduSnippetRunes = 300
	// baiduResultXPath selects one card per result. The class token match keeps
	// the `c-container`-less wrappers of the page furniture out.
	baiduResultXPath = `//div[@id="content_left"]/div[contains(concat(" ", normalize-space(@class), " "), " c-container ")]`
)

func init() {
	engine.Register("baidu", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newBaiduEngine(cfg), nil
	})
}

// newBaiduEngine builds the engine with its default metadata.
func newBaiduEngine(cfg config.EngineConfig) *baidu {
	return &baidu{Base: engine.NewBase(cfg, engine.Info{
		Name:       "baidu",
		Key:        "baidu",
		Shortcut:   "bd",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

func (b *baidu) baseURL() string {
	return strings.TrimSuffix(b.Config().ExtraStr("base_url", baiduSearchURL), "/")
}

// baiduAcceptLanguage prefers the query language and keeps Simplified Chinese
// first otherwise.
func baiduAcceptLanguage(language string) string {
	lang := strings.ToLower(strings.TrimSpace(language))
	if lang == "" || lang == "auto" || lang == "all" {
		return "zh-CN,zh;q=0.9,en;q=0.8"
	}
	if lang == "zh" {
		return "zh-CN,zh;q=0.9,en;q=0.5"
	}
	return lang + ",zh;q=0.6,en;q=0.5"
}

func (b *baidu) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := b.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}
	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("wd", query)
	if page > 1 {
		// pn is the offset of the first hit of the page.
		args.Set("pn", strconv.Itoa((page-1)*baiduPerPage))
	}

	req := netx.NewRequest(http.MethodGet, b.baseURL()+"/s?"+args.Encode())
	req.SetHeader("Accept-Language", baiduAcceptLanguage(q.Language))
	return req, nil
}

func (b *baidu) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("baidu: parse error, empty document")
	}
	cards := engine.Find(doc, baiduResultXPath)
	if len(cards) == 0 {
		return nil, fmt.Errorf("baidu: unexpected markup: no result cards")
	}

	base := b.baseURL()
	out := &engine.Results{}
	seen := make(map[string]bool)
	for _, card := range cards {
		title := engine.FindText(card, `.//h3`)
		// mu is the target; the href of the same card is the baidu.com/link
		// redirect, kept only when the attribute is missing.
		href := engine.FirstNonEmpty(
			engine.Attr(card, "mu"),
			engine.FindAttr(card, `.//h3//a/@href`),
		)
		href = engine.AbsURL(base, href)
		if title == "" || !strings.HasPrefix(href, "http") || baiduIsModuleLink(href) {
			continue
		}
		if seen[href] {
			continue
		}
		seen[href] = true

		content := engine.FirstNonEmpty(
			engine.FindText(card, `.//div[@data-module="abstract"]`),
			engine.FindText(card, `.//div[contains(@class, "c-abstract")]`),
		)

		out.Add(b.Info().Name, models.Result{
			URL:     href,
			Title:   title,
			Content: baiduClip(content, baiduSnippetRunes),
		})
	}

	return out, nil
}

// baiduIsModuleLink reports whether a target points at one of Baidu's internal
// module hosts instead of at a result site. The two hosts here serve the
// recommendation and "no url" placeholders of the page furniture.
func baiduIsModuleLink(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Host)
	switch {
	case host == "nourl.ubs.baidu.com":
		return true
	case strings.HasSuffix(host, ".recommend_list.baidu.com"):
		return true
	}
	return false
}

// baiduClip truncates s to at most max runes, marking the cut.
func baiduClip(s string, max int) string {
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
