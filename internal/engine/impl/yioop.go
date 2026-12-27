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

// yioop searches Yioop, the open source PHP search engine whose own public
// instance at yioop.com carries a general web index. The answer is server
// rendered HTML, one div per hit:
//
//	<div class='result'>
//	  <div class="result-details">… favicon, breadcrumb, word cloud …</div>
//	  <h2><a href="https://target/" rel="nofollow">Title with <b>query</b></a></h2>
//	  <p>Snippet with <b>query</b> …</p>
//	</div>
//
// The snippet is the first <p> that follows the title heading inside the row, so
// //div[@class="result"] is the row and h2/following-sibling::p[1] is the
// snippet — a plain .//p[1] would pick the word cloud inside .result-details.
//
// Measured with curl on 2026-12-27:
//
//   - the search endpoint is the site root with c=search, exactly what the
//     front page's own form posts: https://yioop.com/?q=golang+concurrency&c=search
//     answers 200 with nine rows;
//   - the site refuses cookie-less visitors: without a cookie the same URL
//     answers 403 and a page titled "Search paused for visitors without
//     cookies", explaining that the instance only answers visitors who send
//     one. The cookie is the consent cookie the front page's "Allow Cookies"
//     link (/?cookieconsent=true) sets, named yioopbiscuit. Its value is not
//     validated — a fresh 64 hex digit value is answered exactly like the one
//     the consent link issues — so the engine sends a fixed value instead of
//     spending a second request on the handshake the one-request engine
//     contract has no room for;
//   - paging is "limit" in page numbers, zero based: the page's own next link
//     is ?q=…&its=…&limit=1 for the second batch, and limit=1 answers nine
//     different rows. "its" is the index timestamp of the answer and is not
//     needed to page, so it is left off.
type yioop struct{ *engine.Base }

const (
	// yioopURL is the instance origin; "base_url" in settings points the engine
	// at another Yioop instance.
	yioopURL = "https://yioop.com"
	// yioopConsentCookie is the consent cookie the front page's "Allow Cookies"
	// link sets. The instance only checks that it is present.
	yioopConsentCookie = "yioopbiscuit"
	// yioopConsentValue is the value sent with the consent cookie. The server
	// does not validate it: any 64 hex digit string is answered with results.
	yioopConsentValue = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	// yioopSnippetRunes is the display budget for a snippet, ellipsis included.
	yioopSnippetRunes = 300
)

func init() {
	engine.Register("yioop", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newYioopEngine(cfg), nil
	})
}

// newYioopEngine builds the engine with its default metadata. The test calls it
// directly so it asserts the same Info the registry serves.
func newYioopEngine(cfg config.EngineConfig) *yioop {
	return &yioop{Base: engine.NewBase(cfg, engine.Info{
		Name:       "yioop",
		Key:        "yioop",
		Shortcut:   "yio",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

func (y *yioop) baseURL() string {
	return strings.TrimSuffix(y.Config().ExtraStr("base_url", yioopURL), "/")
}

func (y *yioop) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := y.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("c", "search")
	// limit counts batches, not hits, and starts at zero: page two is limit=1.
	if page > 1 {
		args.Set("limit", strconv.Itoa(page-1))
	}

	req := netx.NewRequest(http.MethodGet, y.baseURL()+"/?"+args.Encode())
	req.AddCookie(yioopConsentCookie, yioopConsentValue)
	return req, nil
}

func (y *yioop) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("yioop: parse error, empty document")
	}
	base := y.baseURL()
	out := &engine.Results{}

	for _, item := range engine.Find(doc, `//div[@class="result"]`) {
		link := engine.FindOne(item, `.//h2/a`)
		if link == nil {
			continue
		}
		href := engine.AbsURL(base, engine.Attr(link, "href"))
		title := engine.Text(link)
		if title == "" || !strings.HasPrefix(href, "http") {
			continue
		}

		snippet := engine.FindText(item, `.//h2/following-sibling::p[1]`)

		out.Add(y.Info().Name, models.Result{
			URL:     href,
			Title:   title,
			Content: yioopClip(snippet, yioopSnippetRunes),
		})
	}

	return out, nil
}

// yioopClip trims a snippet to max runes, ellipsis included.
func yioopClip(s string, max int) string {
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
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
