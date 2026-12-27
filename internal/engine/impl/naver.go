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

// naver is Naver's web search, the index that dominates South Korea.
//
// The result page is server rendered and every organic hit is one
// `div.fds-web-doc-root` card:
//
//	<div class="… fds-web-doc-root …">
//	  <a href="https://target/" data-heatmap-target=".link">
//	    <span class="… sds-comps-text-type-headline1">Title</span>
//	  </a>
//	  <span class="… sds-comps-text-type-body1">Snippet</span>
//	</div>
//
// The anchor that *wraps the headline* is the link to the target. The first
// anchor of a card is not: Naver puts a "Keep" button and a favicon link in
// front of the headline, so taking the first href would file every result under
// keep.naver.com or twitter.com. The XPath therefore walks up from the headline
// span to its nearest ancestor anchor.
//
// Measured with curl on 2026-12-27 against
// https://search.naver.com/search.naver?query=golang :
//
//   - 200 with ~760 kB and five web documents; the rest of the page is Naver's
//     own modules (news, video, shopping), which are not ported here;
//   - `start`/`where` do *not* page the web tab any more: start=16 and
//     start=31 render the same five hits as page 1, so the engine claims no
//     paging and asks only for page 1;
//   - no bot wall, no cookie warm-up, no JavaScript needed.
type naver struct{ *engine.Base }

const (
	// naverSearchURL is the search host; "base_url" in settings overrides it.
	naverSearchURL = "https://search.naver.com"
	// naverSnippetRunes is the display budget, ellipsis included.
	naverSnippetRunes = 300
	// naverResultXPath selects one card per organic web document. The class
	// token match keeps the inner layout divs (fds-web-doc-root variants) out.
	naverResultXPath = `//div[contains(concat(" ", normalize-space(@class), " "), " fds-web-doc-root ")]`
	// naverHeadlineXPath selects the headline span of a card.
	naverHeadlineXPath = `.//span[contains(@class, "sds-comps-text-type-headline1")]`
	// naverBodyXPath selects the snippet span of a card.
	naverBodyXPath = `.//span[contains(@class, "sds-comps-text-type-body1")]`
)

func init() {
	engine.Register("naver", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newNaverEngine(cfg), nil
	})
}

// newNaverEngine builds the engine with its default metadata.
func newNaverEngine(cfg config.EngineConfig) *naver {
	return &naver{Base: engine.NewBase(cfg, engine.Info{
		Name:       "naver",
		Key:        "naver",
		Shortcut:   "nvr",
		Categories: engine.JoinCategories(models.CategoryGeneral, "web"),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

func (n *naver) baseURL() string {
	return strings.TrimSuffix(n.Config().ExtraStr("base_url", naverSearchURL), "/")
}

// naverAcceptLanguage prefers the query language and keeps Korean first
// otherwise: the index answers in Korean when nothing else is asked for.
func naverAcceptLanguage(language string) string {
	lang := strings.ToLower(strings.TrimSpace(language))
	if lang == "" || lang == "auto" || lang == "all" {
		return "ko-KR,ko;q=0.9,en;q=0.8"
	}
	if lang == "ko" {
		return "ko-KR,ko;q=0.9,en;q=0.5"
	}
	return lang + ",ko;q=0.6,en;q=0.5"
}

func (n *naver) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := n.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}
	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("query", query)
	args.Set("where", "web")

	req := netx.NewRequest(http.MethodGet, n.baseURL()+"/search.naver?"+args.Encode())
	req.SetHeader("Accept-Language", naverAcceptLanguage(q.Language))
	return req, nil
}

func (n *naver) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("naver: parse error, empty document")
	}
	cards := engine.Find(doc, naverResultXPath)
	if len(cards) == 0 {
		return nil, fmt.Errorf("naver: unexpected markup: no web documents")
	}

	out := &engine.Results{}
	seen := make(map[string]bool)
	for _, card := range cards {
		title := engine.FindText(card, naverHeadlineXPath)
		if title == "" {
			// Cards without a headline are Naver's own modules (image, video,
			// place); they are not web documents.
			continue
		}

		href := ""
		if link := engine.FindOne(card, naverHeadlineXPath+`/ancestor::a[1]`); link != nil {
			href = engine.Attr(link, "href")
		}
		if href == "" {
			href = engine.FindAttr(card, `.//a[starts-with(@href, "http")][not(contains(@href, "keep.naver.com"))]/@href`)
		}
		href = engine.AbsURL(n.baseURL(), href)
		if !strings.HasPrefix(href, "http") || naverIsModuleLink(href) {
			continue
		}
		if seen[href] {
			continue
		}
		seen[href] = true

		out.Add(n.Info().Name, models.Result{
			URL:     href,
			Title:   title,
			Content: naverClip(engine.FindText(card, naverBodyXPath), naverSnippetRunes),
		})
	}

	return out, nil
}

// naverIsModuleLink reports whether a URL points at Naver itself (Keep, the
// search host, the image CDN) instead of at a result site.
func naverIsModuleLink(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Host)
	switch {
	case host == "", strings.HasSuffix(host, ".pstatic.net"):
		return true
	case host == "search.naver.com", host == "keep.naver.com", host == "naver.com":
		return true
	}
	return false
}

// naverClip truncates s to at most max runes, marking the cut.
func naverClip(s string, max int) string {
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
