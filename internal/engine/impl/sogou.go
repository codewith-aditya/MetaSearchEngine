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

// sogou is Sogou's web search, the index behind WeChat's search box.
//
// The result page is server rendered. One hit is a `div.vrwrap` whose heading is
// an `h3`:
//
//	<div class="vrwrap" id="sogou_vr_…">
//	  <h3 class="vr-title"><a href="/link?url=hedJjaC…">Title</a></h3>
//	  <div class="space-txt">Snippet</div>
//
// href of an organic hit is a `/link?url=…` redirect that cannot be decoded, so
// the target is the `data-url` attribute Sogou writes into the same card. When
// the heading href is *already* absolute (WeChat articles, the translation card)
// it is the target and `data-url` is only a counter pixel — which is why the
// absolute href wins over the attribute.
//
// A `h3` may carry a subtitle in `p.title-summary` ("go" + "计算机编程语言" for the
// 百科 card); it is cut from the title so the result reads like a headline.
//
// Capture and region status, both measured on 2026-12-27:
//
//   - www.sogou.com does not answer from this host: the TCP connect times out;
//   - the fixture is the byte-for-byte page the Internet Archive stored for
//     https://www.sogou.com/web?query=golang on 2025-01-13 (retrieved as
//     /web/20250113212215id_/…, 398,791 bytes, twelve titled hits);
//   - the page's own pager links to `?query=…&page=2`, `page=3`, … so `page`
//     is the page number, not an offset, which is what the engine sends; the
//     `s_from=inttime_day` filter is unverified, so no time range support.
type sogou struct{ *engine.Base }

const (
	// sogouSearchURL is the search host; "base_url" overrides it.
	sogouSearchURL = "https://www.sogou.com"
	// sogouSnippetRunes is the display budget, ellipsis included.
	sogouSnippetRunes = 300
	// sogouResultXPath selects the hits of the river. The class token match
	// keeps the shorter inner wrappers out.
	sogouResultXPath = `//div[contains(concat(" ", normalize-space(@class), " "), " vrwrap ")]`
)

func init() {
	engine.Register("sogou", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newSogouEngine(cfg), nil
	})
}

// newSogouEngine builds the engine with its default metadata.
func newSogouEngine(cfg config.EngineConfig) *sogou {
	return &sogou{Base: engine.NewBase(cfg, engine.Info{
		Name:       "sogou",
		Key:        "sogou",
		Shortcut:   "sogou",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

func (s *sogou) baseURL() string {
	return strings.TrimSuffix(s.Config().ExtraStr("base_url", sogouSearchURL), "/")
}

// sogouAcceptLanguage prefers the query language and keeps Simplified Chinese
// first otherwise.
func sogouAcceptLanguage(language string) string {
	lang := strings.ToLower(strings.TrimSpace(language))
	if lang == "" || lang == "auto" || lang == "all" {
		return "zh-CN,zh;q=0.9,en;q=0.8"
	}
	if lang == "zh" {
		return "zh-CN,zh;q=0.9,en;q=0.5"
	}
	return lang + ",zh;q=0.6,en;q=0.5"
}

func (s *sogou) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := s.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}
	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("query", query)
	if page > 1 {
		// page is the page number, not an offset.
		args.Set("page", strconv.Itoa(page))
	}

	req := netx.NewRequest(http.MethodGet, s.baseURL()+"/web?"+args.Encode())
	req.SetHeader("Accept-Language", sogouAcceptLanguage(q.Language))
	return req, nil
}

func (s *sogou) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("sogou: parse error, empty document")
	}
	cards := engine.Find(doc, sogouResultXPath)
	if len(cards) == 0 {
		return nil, fmt.Errorf("sogou: unexpected markup: no result cards")
	}

	base := s.baseURL()
	out := &engine.Results{}
	seen := make(map[string]bool)
	for _, card := range cards {
		if engine.FindOne(card, `.//h3`) == nil {
			continue
		}
		title := sogouTitle(engine.FindText(card, `.//h3`), engine.FindText(card, `.//p[contains(@class, "title-summary")]`))
		href := sogouTarget(card, base)
		if title == "" || !strings.HasPrefix(href, "http") {
			continue
		}
		if seen[href] {
			continue
		}
		seen[href] = true

		content := engine.FirstNonEmpty(
			engine.FindText(card, `.//div[contains(@class, "space-txt")]`),
			engine.FindText(card, `.//div[contains(@class, "text-layout")]`),
			engine.FindText(card, `.//div[contains(@class, "attrib")]`),
		)

		out.Add(s.Info().Name, models.Result{
			URL:     href,
			Title:   title,
			Content: sogouClip(content, sogouSnippetRunes),
		})
	}

	return out, nil
}

// sogouTitle cuts the subtitle a 百科 heading carries ("go 计算机编程语言") from
// the headline.
func sogouTitle(title, subtitle string) string {
	title = engine.CleanSpace(title)
	subtitle = engine.CleanSpace(subtitle)
	if title == "" || subtitle == "" {
		return title
	}
	if trimmed := strings.TrimSpace(strings.TrimSuffix(title, subtitle)); trimmed != "" {
		return trimmed
	}
	return title
}

// sogouTarget picks the target of a card: an absolute heading href is the
// result itself, otherwise the `data-url` attribute wins over the /link
// redirect.
func sogouTarget(card *html.Node, base string) string {
	if link := engine.FindOne(card, `.//h3//a`); link != nil {
		if href := strings.TrimSpace(engine.Attr(link, "href")); strings.HasPrefix(href, "http") {
			return engine.AbsURL(base, href)
		}
	}
	if raw := engine.FindAttr(card, `.//*[@data-url]/@data-url`); strings.HasPrefix(raw, "http") {
		return engine.AbsURL(base, raw)
	}
	if link := engine.FindOne(card, `.//h3//a`); link != nil {
		return engine.AbsURL(base, engine.Attr(link, "href"))
	}
	return ""
}

// sogouClip truncates s to at most max runes, marking the cut.
func sogouClip(s string, max int) string {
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
