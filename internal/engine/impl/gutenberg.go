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

// gutenberg searches Project Gutenberg's catalogue, the oldest and largest
// collection of free ebooks: one hit per ebook, each with its author, its cover
// and its download count.
//
// It reads the site's own search page, which is server rendered and has been
// stable for years:
//
//	<li class="booklink">
//	  <a class="link" href="/ebooks/11">
//	    <span class="cell leftcell with-cover">
//	      <img class="cover-thumb" src="/cache/epub/11/pg11.cover.small.jpg">
//	    </span>
//	    <span class="cell content">
//	      <span class="title">Alice's Adventures in Wonderland</span>
//	      <span class="subtitle">Lewis Carroll</span>
//	      <span class="extra">127616 downloads</span>
//	    </span>
//	  </a>
//	</li>
//
// The engine was written against gutendex.com, the JSON front end for the same
// catalogue, but that host accepts the TLS handshake and then sends no HTTP
// response at all (curl 28, 0 bytes, twice, two user agents), so the HTML the
// site serves itself is used instead. Paging is an item index, not a page
// number: ?start_index=26 is the second page of twenty-five.
type gutenberg struct{ *engine.Base }

const (
	// gutenbergBaseURL is the catalogue; a `base_url` setting overrides it.
	gutenbergBaseURL = "https://www.gutenberg.org"
	// gutenbergSearchPath is the server rendered search page.
	gutenbergSearchPath = "/ebooks/search/"
	// gutenbergPageSize is the number of hits per page the site renders.
	gutenbergPageSize = 25
	// gutenbergDefaultMaxPage caps the item index the engine will ask for.
	gutenbergDefaultMaxPage = 5
	// gutenbergSnippetChars is the display budget, ellipsis included.
	gutenbergSnippetChars = 300
	// gutenbergUA identifies the client; the site serves plain GETs without
	// cookies, but it does log unknown agents, so the engine says who it is.
	gutenbergUA = "metasucherengine/0.1 (metasearch)"
)

func init() {
	engine.Register("gutenberg", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newGutenbergEngine(cfg), nil
	})
}

// newGutenbergEngine builds the engine with its default metadata. The test
// calls it directly so it asserts the same Info the registry serves.
func newGutenbergEngine(cfg config.EngineConfig) *gutenberg {
	return &gutenberg{Base: engine.NewBase(cfg, engine.Info{
		Name:       "gutenberg",
		Key:        "gutenberg",
		Shortcut:   "pg",
		Categories: engine.JoinCategories(models.CategoryFiles, models.CategoryGeneral),
		Paging:     true,
		MaxPage:    gutenbergDefaultMaxPage,
		Weight:     1.0,
	})}
}

// baseURL is the catalogue root, honouring a `base_url` setting so a mirror
// can be used.
func (g *gutenberg) baseURL() string {
	return strings.TrimSuffix(strings.TrimSpace(g.Config().ExtraStr("base_url", gutenbergBaseURL)), "/")
}

func (g *gutenberg) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := g.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("query", q.Query)
	// The catalogue pages with an item index, not with a page number; page 1
	// is the site's default and needs no parameter.
	if page > 1 {
		args.Set("start_index", strconv.Itoa((page-1)*gutenbergPageSize+1))
	}

	req := netx.NewRequest(http.MethodGet, g.baseURL()+gutenbergSearchPath+"?"+args.Encode())
	req.SetHeader("User-Agent", gutenbergUA)
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (g *gutenberg) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("gutenberg: parse error, empty document")
	}
	base := g.baseURL()
	out := &engine.Results{}

	// The class is matched by token, so an added modifier class does not drop
	// every hit.
	for _, item := range engine.Find(doc, `//li[contains(concat(" ", normalize-space(@class), " "), " booklink ")]`) {
		anchor := engine.FindOne(item, `.//a[@class="link"]`)
		if anchor == nil {
			anchor = engine.FindOne(item, `.//a[@href]`)
		}
		href := engine.AbsURL(base, engine.Attr(anchor, "href"))
		if !strings.HasPrefix(href, "http") {
			continue
		}

		title := engine.CleanSpace(engine.Text(engine.FindOne(item, `.//span[@class="title"]`)))
		if title == "" {
			title = engine.CleanSpace(engine.Attr(anchor, "title"))
		}
		if title == "" {
			continue
		}

		author := engine.CleanSpace(engine.Text(engine.FindOne(item, `.//span[@class="subtitle"]`)))
		extra := engine.CleanSpace(engine.Text(engine.FindOne(item, `.//span[@class="extra"]`)))

		res := models.Result{
			URL:     href,
			Title:   title,
			Content: gutenbergSnippet(author, extra),
		}
		if cover := engine.AbsURL(base, engine.Attr(engine.FindOne(item, `.//img[@class="cover-thumb"]`), "src")); cover != "" {
			res.ThumbnailSrc = cover
			res.ImgSrc = cover
		}
		out.Add(g.Info().Name, res)
	}

	return out, nil
}

// gutenbergSnippet builds the line under a hit from the author and the download
// count the catalogue prints next to it. Both come from the page; when neither
// is present the label keeps the contract's "snippet is never empty".
func gutenbergSnippet(author, extra string) string {
	switch {
	case author != "" && extra != "":
		return gutenbergClip(author+" · "+extra, gutenbergSnippetChars)
	case author != "":
		return gutenbergClip(author, gutenbergSnippetChars)
	case extra != "":
		return gutenbergClip(extra, gutenbergSnippetChars)
	default:
		return "Project Gutenberg ebook"
	}
}

// gutenbergClip trims s to at most max runes, marking the cut with an ellipsis.
// The ellipsis is counted, so the result never exceeds max.
func gutenbergClip(s string, max int) string {
	s = strings.TrimSpace(s)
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
