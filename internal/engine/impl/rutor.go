package impl

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// rutor searches rutor.info, a public BitTorrent tracker whose index is server
// rendered, so one request answers the whole page.
//
// The search path is positional: /search/<page>/0/000/0/<term>. The first
// segment is zero based, so page 1 is /search/0/0/000/0/<term>; the segments
// after it are the site's own filters (section, category range, sorter) and the
// all-zero form is what its search form submits.
//
// One hit is one row, and consecutive rows alternate between the classed styles
// "tum" and "gai":
//
//	<tr class="tum">
//	  <td>23 Июл 26</td>
//	  <td colspan="2"><a class="downgif" href="//d.rutor.info/download/1099896">…</a>
//	    <a href="magnet:?xt=urn:btih:…">…</a>
//	    <a href="/torrent/1099896/ubuntu*pack-…">Ubuntu*Pack 24.04.1 …</a></td>
//	  <td align="right">4.39 GB</td>
//	  <td align="center"><span class="green">…1</span> … <span class="red">…0</span></td>
//	</tr>
//
// The title anchor is the only one pointing at /torrent/, which is what the
// parser follows; seeders and leechers are the green and red spans of the peer
// cell, so the numbers stay right even though the surrounding labels are in
// Russian.
//
// Verified live 2026-12-27 from this network: q=ubuntu answers 100 rows with
// HTTP 200, and the pager links to /search/1/… and /search/2/…, so paging is
// passed through.
type rutor struct{ *engine.Base }

const (
	// rutorBaseURL is the site relative result links are resolved against.
	rutorBaseURL = "https://rutor.info"
	// rutorSearchURL is the search path; page and term are appended as segments.
	rutorSearchURL = rutorBaseURL + "/search/"
	// rutorRowXPath selects result rows. The two classes are the zebra stripes
	// of the result table; header and advertisement rows have their own classes.
	rutorRowXPath = `//tr[contains(concat(" ", normalize-space(@class), " "), " tum ") or contains(concat(" ", normalize-space(@class), " "), " gai ")]`
	// rutorMaxPage caps the fan-out; the site pages 100 rows at a time.
	rutorMaxPage = 5
	// rutorSnippetRunes is the display budget, ellipsis included.
	rutorSnippetRunes = 300
)

func init() {
	engine.Register("rutor", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newRutorEngine(cfg), nil
	})
}

// newRutorEngine builds the engine with its default metadata; the test asserts
// the same Info through the registry.
func newRutorEngine(cfg config.EngineConfig) *rutor {
	return &rutor{Base: engine.NewBase(cfg, engine.Info{
		Name:       "rutor",
		Key:        "rutor",
		Shortcut:   "rut",
		Categories: engine.JoinCategories(models.CategoryFiles),
		Paging:     true,
		MaxPage:    rutorMaxPage,
		Weight:     1.0,
	})}
}

func (r *rutor) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := r.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	target := rutorSearchURL + strconv.Itoa(page-1) + "/0/000/0/" + url.PathEscape(text)
	req := netx.NewRequest(http.MethodGet, target)
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (r *rutor) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	out := &engine.Results{}
	if doc == nil {
		return out, nil
	}

	for _, row := range engine.Find(doc, rutorRowXPath) {
		anchor := engine.FindOne(row, `.//a[starts-with(@href, "/torrent/")]`)
		title := engine.Text(anchor)
		if title == "" {
			continue
		}
		page := engine.AbsURL(rutorBaseURL, engine.Attr(anchor, "href"))
		if !strings.HasPrefix(page, "http") {
			continue
		}

		seeders := engine.FindText(row, `.//span[@class="green"]`)
		leechers := engine.FindText(row, `.//span[@class="red"]`)
		size := engine.FindText(row, "./td[3]")
		date := engine.FindText(row, "./td[1]")
		magnet := engine.FindAttr(row, `.//a[starts-with(@href, "magnet:")]/@href`)

		out.Add(r.Info().Name, models.Result{
			URL:      page,
			Title:    title,
			Content:  rutorClip(rutorTorrentLine(seeders, leechers, size, date), rutorSnippetRunes),
			Metadata: rutorMeta(seeders, leechers, size, date, magnet),
		})
	}

	return out, nil
}

// rutorTorrentLine renders the swarm, the size and the upload date the row
// shows, in the order a torrent list is read.
func rutorTorrentLine(seeders, leechers, size, date string) string {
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
		return "rutor torrent"
	}
	return strings.Join(parts, " · ")
}

// rutorMeta keeps the numbers and the magnet link.
func rutorMeta(seeders, leechers, size, date, magnet string) map[string]string {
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
	if strings.HasPrefix(magnet, "magnet:") {
		meta["magnet"] = magnet
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// rutorClip caps a snippet at max runes, ellipsis included.
func rutorClip(s string, max int) string {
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
