package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// yandex is Yandex's web search, the index that owns the Russian-language
// segment.
//
// The result page is server rendered. One organic hit is a `div.Organic`:
//
//	<div class="Organic organic Typo …">
//	  <a class="Link … OrganicTitle-Link organic__url" href="https://target/">Title</a>
//	  <div class="Path Organic-Path"><a class="Link Path-Item">target.example›path</a></div>
//	  <div class="OrganicText">Snippet</div>
//	</div>
//
// The title anchor holds the target directly (no redirect wrapper), the green
// URL line is `div.Organic-Path` and is kept as the result's site metadata.
//
// Capture and region status, both measured on 2026-12-27:
//
//   - yandex.com answers with 302 to /showcaptchafast and an
//     `X-Yandex-Captcha: captcha` header from this host, yandex.ru resets the
//     connection, and following the 302 only yields the "Verification" page;
//   - the fixture is the byte-for-byte page the Internet Archive stored for
//     https://yandex.com/search/?text=test on 2022-11-09 (retrieved as
//     /web/20221109082958id_/…, 311,814 bytes, ten organic hits). It is an old
//     capture: the 2022 markup is the `Organic`/`OrganicTitle-Link` generation,
//     which is what the parser reads;
//   - because the endpoint is unreachable, nothing about paging (`p=`) or the
//     time range filter could be driven, so neither is claimed. The XPaths of
//     the upstream port (`b-serp-item__title-link`) predate the captured markup
//     and are not used here.
type yandex struct{ *engine.Base }

const (
	// yandexSearchURL is the search host; "base_url" overrides it (a local
	// domain, or yandex.ru, avoids the cross-domain redirect).
	yandexSearchURL = "https://yandex.com"
	// yandexSnippetRunes is the display budget, ellipsis included.
	yandexSnippetRunes = 300
	// yandexResultXPath selects one hit per organic block. The class token match
	// keeps the inner `organic__…` layout elements out.
	yandexResultXPath = `//div[contains(concat(" ", normalize-space(@class), " "), " Organic ")]`
	// yandexTitleLinkXPath selects the heading anchor of a hit.
	yandexTitleLinkXPath = `.//a[contains(@class, "OrganicTitle-Link")]`
)

func init() {
	engine.Register("yandex", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newYandexEngine(cfg), nil
	})
}

// newYandexEngine builds the engine with its default metadata.
func newYandexEngine(cfg config.EngineConfig) *yandex {
	return &yandex{Base: engine.NewBase(cfg, engine.Info{
		Name:       "yandex",
		Key:        "yandex",
		Shortcut:   "yd",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

func (y *yandex) baseURL() string {
	return strings.TrimSuffix(y.Config().ExtraStr("base_url", yandexSearchURL), "/")
}

// yandexAcceptLanguage prefers the query language and keeps English first
// otherwise; the .com host answers in the language it is asked in.
func yandexAcceptLanguage(language string) string {
	lang := strings.ToLower(strings.TrimSpace(language))
	if lang == "" || lang == "auto" || lang == "all" {
		return "en-US,en;q=0.9,ru;q=0.6"
	}
	return lang + ",en;q=0.6"
}

func (y *yandex) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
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
	args.Set("text", query)

	req := netx.NewRequest(http.MethodGet, y.baseURL()+"/search/?"+args.Encode())
	req.SetHeader("Accept-Language", yandexAcceptLanguage(q.Language))
	return req, nil
}

func (y *yandex) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("yandex: parse error, empty document")
	}
	blocks := engine.Find(doc, yandexResultXPath)
	if len(blocks) == 0 {
		return nil, fmt.Errorf("yandex: unexpected markup: no organic results")
	}

	out := &engine.Results{}
	seen := make(map[string]bool)
	for _, block := range blocks {
		link := engine.FindOne(block, yandexTitleLinkXPath)
		if link == nil {
			continue
		}
		title := engine.Text(link)
		href := engine.AbsURL(y.baseURL(), engine.Attr(link, "href"))
		if title == "" || !strings.HasPrefix(href, "http") || yandexIsModuleLink(y.baseURL(), href) {
			continue
		}
		if seen[href] {
			continue
		}
		seen[href] = true

		res := models.Result{
			URL:     href,
			Title:   title,
			Content: yandexClip(engine.FindText(block, `.//div[contains(@class, "OrganicText")]`), yandexSnippetRunes),
		}
		if site := engine.FindText(block, `.//div[contains(@class, "Organic-Path")]`); site != "" {
			res.Metadata = map[string]string{"site": site}
		}

		out.Add(y.Info().Name, res)
	}

	return out, nil
}

// yandexIsModuleLink reports whether a link points back at the search host's
// own modules instead of at a result site. A hit on a *service* of Yandex (the
// internet speed meter, for instance) is an organic result and stays.
func yandexIsModuleLink(base, link string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	if b, err := url.Parse(base); err == nil && strings.EqualFold(u.Host, b.Host) {
		return true
	}
	// yandex.ru is the same index behind a different domain; only its search
	// paths are modules.
	return strings.EqualFold(u.Host, "yandex.ru") && strings.HasPrefix(u.Path, "/search")
}

// yandexClip truncates s to at most max runes, marking the cut.
func yandexClip(s string, max int) string {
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
