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

// seznam searches Seznam.cz, the Czech portal whose index is the only large
// alternative to Google in the Czech Republic. Its result page is server
// rendered, so no JavaScript is needed, but the wrapper class names are
// generated per build ("ya6623e19ce", "cfb4f6"), which makes them unusable as
// selectors. What is stable is the data attributes Seznam's own front end binds
// its click tracking to:
//
//	<div data-n-id="i19" data-e-b-n="…">            one result box
//	  <h3><a data-e-a="heading" href="https://target/">Title</a></h3>
//	  <div class="…"><a data-e-a="reference" href="https://target/">host/path</a></div>
//	  <div data-n-id="i20" data-e-b-n="…">            the snippet box: no <a> inside
//	    <div><div><span>Snippet</span></div></div>
//	  </div>
//	</div>
//
// so a hit is every a[@data-e-a="heading"], its box is the nearest
// ancestor::div[@data-n-id], and the snippet is the nested div[@data-n-id] that
// contains no anchor (the reference anchor next to it does).
//
// Measured with curl on 2026-12-27 against https://search.seznam.cz/?q=… :
//
//   - a Chrome user agent and "metasucherengine/0.1 (metasearch)" both answer 200 with
//     ~212 kB and 10 results — no bot wall, no challenge;
//   - "count" is the page size and "from" the offset: from=10 returns a
//     different ten hits, count=20 returns twenty;
//   - the organic hits are links to the target itself, there is no redirect
//     wrapper to unwrap.
type seznam struct{ *engine.Base }

const (
	// seznamURL is the search host; "base_url" in settings overrides it.
	seznamURL = "https://search.seznam.cz"
	// seznamPerPage is the page size asked for and the offset step.
	seznamPerPage = 10
)

func init() {
	engine.Register("seznam", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newSeznamEngine(cfg), nil
	})
}

// newSeznamEngine builds the engine with its default metadata. The test calls it
// directly so it asserts the same Info the registry serves.
func newSeznamEngine(cfg config.EngineConfig) *seznam {
	return &seznam{Base: engine.NewBase(cfg, engine.Info{
		Name:       "seznam",
		Key:        "seznam",
		Shortcut:   "szn",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

func (s *seznam) baseURL() string {
	return strings.TrimSuffix(s.Config().ExtraStr("base_url", seznamURL), "/")
}

// seznamAcceptLanguage prefers the query language and keeps Czech first
// otherwise, because the index answers in Czech when nothing else is asked for.
func seznamAcceptLanguage(language string) string {
	lang := strings.ToLower(strings.TrimSpace(language))
	if lang == "" || lang == "auto" || lang == "all" {
		return "cs,en;q=0.8"
	}
	if lang == "cs" {
		return "cs-CZ,cs;q=0.9,en;q=0.5"
	}
	return lang + ",en;q=0.8"
}

func (s *seznam) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := s.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("count", strconv.Itoa(seznamPerPage))
	if page > 1 {
		args.Set("from", strconv.Itoa((page-1)*seznamPerPage))
	}

	req := netx.NewRequest(http.MethodGet, s.baseURL()+"/?"+args.Encode())
	req.SetHeader("Accept-Language", seznamAcceptLanguage(q.Language))
	return req, nil
}

func (s *seznam) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("seznam: parse error, empty document")
	}
	base := s.baseURL()
	out := &engine.Results{}
	seen := make(map[string]bool)

	for _, link := range engine.Find(doc, `//a[@data-e-a="heading"]`) {
		href := engine.Attr(link, "href")
		title := engine.Text(link)
		if href == "" || title == "" {
			continue
		}
		href = engine.AbsURL(base, href)
		if !strings.HasPrefix(href, "http") {
			continue
		}
		// One page mixes organic hits with site links ("data-e-a=link") and
		// "more" boxes, so the first hit per target wins: a repeat would
		// otherwise take two positions in this engine's own ranking before the
		// merge sees it.
		if seen[href] {
			continue
		}
		seen[href] = true

		content := ""
		if box := engine.FindOne(link, `ancestor::div[@data-n-id][1]`); box != nil {
			content = engine.FindText(box, `.//div[@data-n-id][not(.//a)]`)
		}

		out.Add(s.Info().Name, models.Result{
			URL:     href,
			Title:   title,
			Content: content,
		})
	}

	return out, nil
}
