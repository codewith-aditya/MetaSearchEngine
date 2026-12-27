package impl

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// torrent1337x searches 1337x, a public BitTorrent index, through its server
// rendered result table (port of SearXNG's 1337x module).
//
// The search term is a path segment — /search/<term>/<page>/ — so it is path
// escaped rather than form encoded, and the page number is the third segment
// starting at 1, which is why paging needs no extra parameter.
//
// One hit is one row of the result table:
//
//	<tr>
//	  <td class="coll-1 name"><a class="icon" …></a><a href="/torrent/2099267/…">Ubuntu MATE …</a></td>
//	  <td class="coll-2 seeds">260</td>
//	  <td class="coll-3 leeches">2</td>
//	  <td class="coll-date">Mar. 7th '17</td>
//	  <td class="coll-4 size mob-user">1.1 GB<span class="seeds">260</span></td>
//	  <td class="coll-5 user"><a …>Uzerus</a></td>
//	</tr>
//
// The name cell holds two anchors — a category icon first, the title second — so
// the title is taken from the second anchor by position, exactly as the site
// renders it; a row whose icon is missing falls back to its only anchor. The
// size cell repeats the seeder count inside <span class="seeds">, so only the
// cell's own text nodes make up the size.
//
// Live status 2026-12-27: 1337x.to does not answer from this network (the TCP
// connect times out over https and http alike), so this parser was written
// against a real page captured by the Wayback Machine,
// web.archive.org/web/20241224024639/https://1337x.to/search/ubuntu/1/. The
// fixture is that capture with the Wayback href rewriting undone and nothing
// else changed; the engine needs no change once the host is reachable again.
type torrent1337x struct{ *engine.Base }

const (
	// x1337BaseURL is the site the parsed hrefs are relative to.
	x1337BaseURL = "https://1337x.to"
	// x1337SearchURL is the search path; term and page number are appended as
	// path segments.
	x1337SearchURL = x1337BaseURL + "/search/"
	// x1337RowXPath selects the body rows of the result table. "table-list" is
	// matched as a whole class token because the page also uses the wrapper
	// class "table-list-wrap".
	x1337RowXPath = `//table[contains(concat(" ", normalize-space(@class), " "), " table-list ")]/tbody/tr`
	// x1337MaxPage caps the fan-out; the site pages 20 rows at a time.
	x1337MaxPage = 10
	// x1337SnippetRunes is the display budget, ellipsis included.
	x1337SnippetRunes = 300
)

func init() {
	engine.Register("1337x", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newX1337Engine(cfg), nil
	})
}

// newX1337Engine builds the engine with its default metadata. The test calls it
// through the registry, so the Info asserted there is the Info served.
func newX1337Engine(cfg config.EngineConfig) *torrent1337x {
	return &torrent1337x{Base: engine.NewBase(cfg, engine.Info{
		Name:       "1337x",
		Key:        "1337x",
		Shortcut:   "1337x",
		Categories: engine.JoinCategories(models.CategoryFiles),
		Paging:     true,
		MaxPage:    x1337MaxPage,
		Weight:     1.0,
	})}
}

func (x *torrent1337x) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := x.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	// PathEscape turns "ubuntu 22.04" into "ubuntu%2022.04" and keeps a slash in
	// the query from splitting the path.
	target := x1337SearchURL + url.PathEscape(text) + "/" + strconv.Itoa(page) + "/"
	req := netx.NewRequest(http.MethodGet, target)
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (x *torrent1337x) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	out := &engine.Results{}
	if doc == nil {
		return out, nil
	}

	for _, row := range engine.Find(doc, x1337RowXPath) {
		anchor := engine.FindOne(row, x1337NameXPath+"/a[2]")
		if anchor == nil {
			// A row without the category icon carries the title in the first
			// anchor; an icon-only anchor has no text and is dropped below.
			anchor = engine.FindOne(row, x1337NameXPath+"/a[1]")
		}
		title := engine.Text(anchor)
		if title == "" {
			continue
		}
		page := engine.AbsURL(x1337BaseURL, engine.Attr(anchor, "href"))
		if !strings.HasPrefix(page, "http") {
			continue
		}

		seeders := engine.FindText(row, x1337SeedsXPath)
		leechers := engine.FindText(row, x1337LeechesXPath)
		size := x1337OwnText(engine.FindOne(row, x1337SizeXPath))
		date := engine.FindText(row, x1337DateXPath)

		out.Add(x.Info().Name, models.Result{
			URL:      page,
			Title:    title,
			Content:  x1337Clip(x1337TorrentLine(seeders, leechers, size, date), x1337SnippetRunes),
			Metadata: x1337Meta(seeders, leechers, size, date),
		})
	}

	return out, nil
}

// The cell selectors are shared between the response loop and the tests. The
// class tests use whole tokens so "leeches" does not also match "seeds".
const (
	x1337NameXPath    = `./td[contains(concat(" ", normalize-space(@class), " "), " name ")]`
	x1337SeedsXPath   = `./td[contains(concat(" ", normalize-space(@class), " "), " seeds ")]`
	x1337LeechesXPath = `./td[contains(concat(" ", normalize-space(@class), " "), " leeches ")]`
	x1337SizeXPath    = `./td[contains(concat(" ", normalize-space(@class), " "), " size ")]`
	x1337DateXPath    = `./td[contains(concat(" ", normalize-space(@class), " "), " coll-date ")]`
)

// x1337OwnText is the text a cell holds directly. The size cell repeats the
// seeder count inside a child span, and that number is not part of the size.
func x1337OwnText(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.TextNode {
			b.WriteString(child.Data)
		}
	}
	return engine.CleanSpace(b.String())
}

// x1337TorrentLine renders the numbers the row shows, in the order a torrent
// listing is read: seeders, leechers, size, upload date.
func x1337TorrentLine(seeders, leechers, size, date string) string {
	parts := make([]string, 0, 4)
	if seeders != "" {
		parts = append(parts, "S "+seeders)
	}
	if leechers != "" {
		parts = append(parts, "L "+leechers)
	}
	if size != "" {
		parts = append(parts, size)
	}
	if date != "" {
		parts = append(parts, date)
	}
	if len(parts) == 0 {
		return "1337x torrent"
	}
	return strings.Join(parts, " · ")
}

// x1337Meta keeps the numbers the UI may want without parsing the snippet back.
func x1337Meta(seeders, leechers, size, date string) map[string]string {
	meta := map[string]string{}
	if seeders != "" {
		meta["seeders"] = seeders
	}
	if leechers != "" {
		meta["leechers"] = leechers
	}
	if size != "" {
		meta["size"] = size
	}
	if date != "" {
		meta["date"] = date
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// x1337Clip caps a snippet at max runes, ellipsis included.
func x1337Clip(s string, max int) string {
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
