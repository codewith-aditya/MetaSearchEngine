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

// reloado searches reloado.com, a German small-web index ("das Web, wie es sein
// sollte") that serves plain server rendered HTML, one div per hit:
//
//	<div class="result-item">
//	  <span class="result-display-url">de.wikipedia.org › wiki › Go_(Programmiersprache)</span>
//	  <h2 class="result-title h6 m-0"><a href="https://target/">Title</a></h2>
//	  <div class="result-excerpt">Snippet with <b>query</b> …</div>
//	</div>
//
// The title anchor is selected through h2[contains(@class,"result-title")]
// rather than through a positional index, because every row also carries a
// "result-extra" block (related hits) whose anchors would otherwise be picked up
// as a second target for the same row.
//
// Measured with curl on 2026-12-27 (Chrome user agent, status 200, 85960 bytes,
// 35 rows for "golang"):
//
//   - the query parameter is "q" and the endpoint is /search;
//   - "page" is 1-based and works: page=2 answers a different result set. Page
//     one is requested without the parameter, which is what the site's own form
//     does;
//   - the interface is German and the index is German-first (the first hit for
//     "golang" is the German Wikipedia article), so the engine reports no
//     language parameter: it answers in the language of the sites it crawled.
type reloado struct{ *engine.Base }

const (
	// reloadoURL is the search endpoint; "base_url" in settings overrides the
	// host.
	reloadoURL = "https://reloado.com/search"
	// reloadoSnippetRunes is the display budget for a snippet, ellipsis
	// included.
	reloadoSnippetRunes = 300
)

func init() {
	engine.Register("reloado", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newReloadoEngine(cfg), nil
	})
}

// newReloadoEngine builds the engine with its default metadata. The test calls
// it directly so it asserts the same Info the registry serves.
func newReloadoEngine(cfg config.EngineConfig) *reloado {
	return &reloado{Base: engine.NewBase(cfg, engine.Info{
		Name:       "reloado",
		Key:        "reloado",
		Shortcut:   "rel",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

func (r *reloado) baseURL() string {
	return strings.TrimSuffix(r.Config().ExtraStr("base_url", reloadoURL), "/")
}

func (r *reloado) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := r.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	// Page one is the bare query; the site's pager adds page= from the second
	// page on.
	if page > 1 {
		args.Set("page", strconv.Itoa(page))
	}

	req := netx.NewRequest(http.MethodGet, r.baseURL()+"?"+args.Encode())
	req.SetHeader("Accept-Language", "de-DE,de;q=0.9,en;q=0.8")
	return req, nil
}

func (r *reloado) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("reloado: parse error, empty document")
	}
	base := r.baseURL()
	out := &engine.Results{}

	for _, item := range engine.Find(doc, `//div[@class="result-item"]`) {
		link := engine.FindOne(item, `.//h2[contains(@class,"result-title")]/a`)
		if link == nil {
			continue
		}
		href := engine.AbsURL(base, engine.Attr(link, "href"))
		title := engine.Text(link)
		if title == "" || !strings.HasPrefix(href, "http") {
			continue
		}

		out.Add(r.Info().Name, models.Result{
			URL:     href,
			Title:   title,
			Content: reloadoClip(engine.FindText(item, `.//div[@class="result-excerpt"]`), reloadoSnippetRunes),
		})
	}

	return out, nil
}

// reloadoClip trims a snippet to max runes, ellipsis included.
func reloadoClip(s string, max int) string {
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
