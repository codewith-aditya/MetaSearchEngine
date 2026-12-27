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

// authentic searches Authentic Search ("the web index"), a hand curated index of
// about 120 000 English pages with a deliberately plain, server rendered result
// page — one ordered list, one li per hit:
//
//	<ol class="res" start="1">
//	  <li><a class="t" href="https://target/">Title</a>
//	      <div class="s">… snippet with <b>query</b> …</div>
//	      <div class="u">github.com/target <span>-</span> 40 KB <span>-</span> 22 Jun 24</div></li>
//	</ol>
//
// a.t is the row's only link and carries both the target and the title; the
// class="s" div is the snippet, and the class="u" div holds the display URL, size,
// date and language, which the parser leaves out of the snippet.
//
// Measured with curl on 2026-12-27 (Chrome user agent, status 200, 18531 bytes,
// 10 rows of 295 matches):
//
//   - the query parameter is "q" on the site root;
//   - paging is "p" and it is zero based: no p answers "Documents 1–10",
//     p=1 answers 11–20 and p=2 answers 21–30, so page one is requested with
//     the parameter left off rather than with p=0 (both are accepted, but only
//     the bare form matches what the site's own pager links to);
//   - "t" (time range) and "lang" also exist on the form; neither is wired up
//     here, since Info reports no time range and no language support for this
//     engine.
type authentic struct{ *engine.Base }

const (
	// authenticURL is the search page; "base_url" in settings overrides the
	// host.
	authenticURL = "https://authentic.inbeta.cc/"
	// authenticSnippetRunes is the display budget for a snippet, ellipsis
	// included.
	authenticSnippetRunes = 300
)

func init() {
	engine.Register("authentic", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newAuthenticEngine(cfg), nil
	})
}

// newAuthenticEngine builds the engine with its default metadata. The test calls
// it directly so it asserts the same Info the registry serves.
func newAuthenticEngine(cfg config.EngineConfig) *authentic {
	return &authentic{Base: engine.NewBase(cfg, engine.Info{
		Name:       "authentic",
		Key:        "authentic",
		Shortcut:   "aut",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

func (a *authentic) baseURL() string {
	return strings.TrimSuffix(a.Config().ExtraStr("base_url", authenticURL), "/")
}

func (a *authentic) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := a.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	// p counts batches from zero, so page two is p=1.
	if page > 1 {
		args.Set("p", strconv.Itoa(page-1))
	}

	req := netx.NewRequest(http.MethodGet, a.baseURL()+"/?"+args.Encode())
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	return req, nil
}

func (a *authentic) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("authentic: parse error, empty document")
	}
	base := a.baseURL()
	out := &engine.Results{}

	for _, item := range engine.Find(doc, `//ol[@class="res"]/li`) {
		link := engine.FindOne(item, `.//a[@class="t"]`)
		if link == nil {
			continue
		}
		href := engine.AbsURL(base, engine.Attr(link, "href"))
		title := engine.Text(link)
		if title == "" || !strings.HasPrefix(href, "http") {
			continue
		}

		out.Add(a.Info().Name, models.Result{
			URL:     href,
			Title:   title,
			Content: authenticClip(engine.FindText(item, `.//div[@class="s"]`), authenticSnippetRunes),
		})
	}

	return out, nil
}

// authenticClip trims a snippet to max runes, ellipsis included.
func authenticClip(s string, max int) string {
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
