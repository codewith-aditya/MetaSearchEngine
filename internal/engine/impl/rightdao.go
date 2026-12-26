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

// rightdao is the Right Dao WEB engine, an independent index that serves plain
// server rendered HTML — no JSON, no captcha, no JavaScript needed:
//
//	<div class="results">
//	  <div class="item">
//	    <div class="title"><a href="https://target/"><div class="ellipsis-lg">Title<s></s></div></a></div>
//	    <div class="description"><span class="date"></span>Snippet</div>
//	    <div class="info"><span class="url">target.host/path</span></div>
//	  </div>
//	</div>
//
// The class names are the ones in the live stylesheet and are not obfuscated:
// ".results", ".item", ".item .title", ".item .description", ".item .info
// .url", ".item .date", ".pager" all appear verbatim in the <style> block of
// the same page, so the selectors below are checked against the site's own CSS
// as well as against the saved capture.
//
// Measured with curl on 2026-12-27 (both a Chrome user agent and
// "metasucherengine/0.1 (metasearch)" answered identically, status 200, ~21 kB, 12 hits):
//
//   - the query parameter is "q"; /search?query=... answers 200 with the
//     search box and zero results, so a wrong parameter fails silently and the
//     engine cannot rely on netx to notice;
//   - paging is "start", and the page's own pager links are start=13, 25, 37,
//     49, 61 for pages 2..6, i.e. 12 hits per page and start=(page-1)*12+1.
//     start=10 is also accepted by the backend and returns 11 hits, so the
//     formula is taken from the pager rather than from the observed count.
type rightdao struct{ *engine.Base }

const (
	// rightdaoURL is the site root; "base_url" in settings overrides it.
	rightdaoURL = "https://rightdao.com"
	// rightdaoPerPage is the number of hits one answer carries (12 on every
	// page measured) and the step between the pager links.
	rightdaoPerPage = 12
)

func init() {
	engine.Register("rightdao", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newRightdaoEngine(cfg), nil
	})
}

// newRightdaoEngine builds the engine with its default metadata. The test calls
// it directly so it asserts the same Info the registry serves.
func newRightdaoEngine(cfg config.EngineConfig) *rightdao {
	return &rightdao{Base: engine.NewBase(cfg, engine.Info{
		Name:       "rightdao",
		Key:        "rightdao",
		Shortcut:   "rd",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

func (r *rightdao) baseURL() string {
	return strings.TrimSuffix(r.Config().ExtraStr("base_url", rightdaoURL), "/")
}

func (r *rightdao) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := r.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	if page > 1 {
		args.Set("start", strconv.Itoa((page-1)*rightdaoPerPage+1))
	}

	req := netx.NewRequest(http.MethodGet, r.baseURL()+"/search?"+args.Encode())
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	return req, nil
}

func (r *rightdao) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("rightdao: parse error, empty document")
	}
	base := r.baseURL()
	out := &engine.Results{}

	for _, item := range engine.Find(doc, `//div[@class="item"]`) {
		link := engine.FindOne(item, `.//div[@class="title"]/a`)
		if link == nil {
			continue
		}
		href := engine.Attr(link, "href")
		title := engine.Text(link)
		if href == "" || title == "" {
			continue
		}
		href = engine.AbsURL(base, href)
		if !strings.HasPrefix(href, "http") {
			continue
		}

		// The description carries the publication date as a leading span that
		// is empty on most hits; when it is present it would otherwise be
		// glued to the front of the snippet.
		content := engine.FindText(item, `.//div[@class="description"]`)
		date := engine.FindText(item, `.//div[@class="description"]/span[@class="date"]`)

		res := models.Result{URL: href, Title: title}
		if date != "" {
			content = strings.TrimSpace(strings.TrimPrefix(content, date))
			res.PublishedDate = engine.ParseDate(date)
		}
		// Hits without prose (video and image boxes) still show the target as
		// breadcrumb text in .info; using it keeps the row readable instead of
		// leaving the snippet blank.
		if content == "" {
			content = engine.FindText(item, `.//div[@class="info"]/span[@class="url"]`)
		}
		res.Content = content

		out.Add(r.Info().Name, res)
	}

	return out, nil
}
