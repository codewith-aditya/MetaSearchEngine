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

// searchmysite searches Search My Site, an index that only holds independent,
// non-commercial sites — personal blogs, hand written documentation — and serves
// plain server rendered HTML, one div per hit:
//
//	<div class="search-result sms-b-72">
//	  <h2 class="sms-h2 sms-b-8 sms-result-title">
//	    <a href="https://target/" class="result-title">
//	      <span class="result-title-txt">Title</span></a></h2>
//	  <p class="sms-p3"><a href="https://target/" class="result-link">https://target/</a></p>
//	  <p id="result-hightlight" class="sms-p1">… snippet with <b>query</b> …</p>
//	  <p class="sms-p3 sms-subresult"><a href="?q=…&domain=…" class="result-title-other">…</a></p>
//	</div>
//
// The target URL is the result-link anchor rather than the title anchor: both
// carry it, but only the link anchor prints it unescaped. The per-domain
// "All N results from …" rows are also .result-title-other anchors inside the
// same div, which is why the row is selected by class and the target by
// a.result-link instead of "the first anchor".
//
// Measured with curl on 2026-12-27 (Chrome user agent, status 200, 24818 bytes,
// 10 rows):
//
//   - the query parameter is "q" and the endpoint is /search/ — the slash-less
//     form redirects;
//   - "page" is in the site's own pager, but page=2 answers 403 from Cloudflare
//     for a scripted client, with and without the cookie the first page sets.
//     Paging is therefore off: the engine asks for page one and reports no
//     further pages rather than a per-page "unresponsive" every time.
type searchmysite struct{ *engine.Base }

const (
	// searchmysiteSearchURL is the search endpoint; "base_url" in settings
	// overrides the host.
	searchmysiteSearchURL = "https://searchmysite.net/search/"
	// searchmysiteSnippetRunes is the display budget for a snippet, ellipsis
	// included.
	searchmysiteSnippetRunes = 300
)

func init() {
	engine.Register("searchmysite", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newSearchmysiteEngine(cfg), nil
	})
}

// newSearchmysiteEngine builds the engine with its default metadata. The test
// calls it directly so it asserts the same Info the registry serves.
func newSearchmysiteEngine(cfg config.EngineConfig) *searchmysite {
	return &searchmysite{Base: engine.NewBase(cfg, engine.Info{
		Name:       "searchmysite",
		Key:        "searchmysite",
		Shortcut:   "sms",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

func (s *searchmysite) baseURL() string {
	return strings.TrimSuffix(s.Config().ExtraStr("base_url", searchmysiteSearchURL), "/")
}

func (s *searchmysite) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > s.Info().MaxPage {
		// Page two is behind a Cloudflare challenge; asking again would only
		// burn a request to be refused.
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)

	req := netx.NewRequest(http.MethodGet, s.baseURL()+"/?"+args.Encode())
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	return req, nil
}

func (s *searchmysite) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("searchmysite: parse error, empty document")
	}
	base := s.baseURL()
	out := &engine.Results{}

	for _, item := range engine.Find(doc, `//div[contains(@class,"search-result")]`) {
		href := engine.AbsURL(base, engine.FindAttr(item, `.//a[contains(@class,"result-link")]/@href`))
		title := engine.FindText(item, `.//span[@class="result-title-txt"]`)
		if title == "" || !strings.HasPrefix(href, "http") {
			continue
		}

		out.Add(s.Info().Name, models.Result{
			URL:     href,
			Title:   title,
			Content: searchmysiteClip(engine.FindText(item, `.//p[@id="result-hightlight"]`), searchmysiteSnippetRunes),
		})
	}

	return out, nil
}

// searchmysiteClip trims a snippet to max runes, ellipsis included.
func searchmysiteClip(s string, max int) string {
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
