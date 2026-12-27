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

// fynd searches fynd.bot, a small independent index that serves plain server
// rendered HTML, one div per hit:
//
//	<div class="result-item">
//	  <div class="result-inner">
//	    <div class="result-body">
//	      <div class="title-line"><a href="https://target/">… Title</a></div>
//	      <div class="url-container"><span class="url">https://target/</span></div>
//	      <div class="description">Snippet with <strong>query</strong> …</div>
//	    </div>
//	  </div>
//	</div>
//
// The class names are the ones in the page's own <style> block (".result-item",
// ".result-item .description", ".result-item .url-container", ".result-item
// .url"), so the selectors below are checked against the site's own CSS as well
// as against the saved capture. The title anchor also holds the favicon <span>,
// which carries no text, so the anchor's text is the title alone.
//
// Measured with curl on 2026-12-27 (Chrome user agent, status 200, 62632 bytes,
// 10 rows): the query parameter is "search" and paging is an offset in hits —
// the site's own "next" link is offset=10, and offset=10 answers ten different
// rows. offset=0 is page one, which is why page one is requested without the
// parameter at all.
type fynd struct{ *engine.Base }

const (
	// fyndURL is the search page; "base_url" in settings overrides the host.
	fyndURL = "https://fynd.bot/"
	// fyndPerPage is the number of hits one answer carries and the step between
	// the offsets.
	fyndPerPage = 10
	// fyndSnippetRunes is the display budget for a snippet, ellipsis included.
	fyndSnippetRunes = 300
)

func init() {
	engine.Register("fynd", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newFyndEngine(cfg), nil
	})
}

// newFyndEngine builds the engine with its default metadata. The test calls it
// directly so it asserts the same Info the registry serves.
func newFyndEngine(cfg config.EngineConfig) *fynd {
	return &fynd{Base: engine.NewBase(cfg, engine.Info{
		Name:       "fynd",
		Key:        "fynd",
		Shortcut:   "fynd",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

func (f *fynd) baseURL() string {
	return strings.TrimSuffix(f.Config().ExtraStr("base_url", fyndURL), "/")
}

func (f *fynd) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := f.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("search", q.Query)
	// The offset is zero based and counts hits, so it is left off page one.
	if page > 1 {
		args.Set("offset", strconv.Itoa((page-1)*fyndPerPage))
	}

	req := netx.NewRequest(http.MethodGet, f.baseURL()+"/?"+args.Encode())
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	return req, nil
}

func (f *fynd) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("fynd: parse error, empty document")
	}
	base := f.baseURL()
	out := &engine.Results{}

	for _, item := range engine.Find(doc, `//div[@class="result-item"]`) {
		link := engine.FindOne(item, `.//div[@class="title-line"]/a`)
		if link == nil {
			continue
		}
		href := engine.AbsURL(base, engine.Attr(link, "href"))
		title := engine.Text(link)
		if title == "" || !strings.HasPrefix(href, "http") {
			continue
		}

		out.Add(f.Info().Name, models.Result{
			URL:     href,
			Title:   title,
			Content: fyndClip(engine.FindText(item, `.//div[@class="description"]`), fyndSnippetRunes),
		})
	}

	return out, nil
}

// fyndClip trims a snippet to max runes, ellipsis included.
func fyndClip(s string, max int) string {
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
