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

// btdigg searches BTDigg (btdig.com), a distributed-hash-table index: it lists
// torrents it discovered on the BitTorrent network itself, so a release shows up
// without anyone uploading it to a tracker site (port of SearXNG's btdigg
// module).
//
// The search lives at /search and takes the term as q. The page parameter is
// zero based — page 1 is p=0 — and order=0 is the ordering the site's own form
// submits, which keeps the engine on the same result order as the browser.
//
// One hit is one div.one_result:
//
//	<div class="one_result">
//	  <div class="torrent_name"><a href="/f4f4b25…/ubuntu">Ubuntu MATE ISO Archive</a></div>
//	  <span class="torrent_files">396</span> … <span class="torrent_size">181.26 GB</span>
//	  <span class="torrent_age">7개월 전 발견</span>
//	  <div class="torrent_excerpt" dir="ltr">ubuntu-mate-…/…</div>
//	  <div class="torrent_magnet"><a href="magnet:?xt=urn:btih:…">magnet:?…</a></div>
//	</div>
//
// The page is localised by region — the Korean and Russian labels on this
// network are the site's own — so the parser reads only the classed spans: the
// file count and the size are numbers with a unit, and the human readable age
// label ("found 7 months ago") stays out of the result instead of leaking a
// half translated sentence into every hit.
//
// Verified live 2026-12-27 from this network: q=ubuntu answers 10 hits with
// HTTP 200, and p=1 answers the next ten, so paging is passed through.
type btdigg struct{ *engine.Base }

const (
	// btdiggBaseURL is the site the relative result links are resolved against.
	btdiggBaseURL = "https://btdig.com"
	// btdiggSearchURL is the search endpoint; q, p and order are query
	// parameters.
	btdiggSearchURL = btdiggBaseURL + "/search"
	// btdiggRowXPath selects the hits; each one is a table-row-shaped div.
	btdiggRowXPath = `//div[@class="one_result"]`
	// btdiggMaxPage caps the fan-out; the site pages 10 rows at a time.
	btdiggMaxPage = 10
	// btdiggSnippetRunes is the display budget, ellipsis included.
	btdiggSnippetRunes = 300
)

func init() {
	engine.Register("btdigg", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newBtdiggEngine(cfg), nil
	})
}

// newBtdiggEngine builds the engine with its default metadata; the test asserts
// the same Info through the registry.
func newBtdiggEngine(cfg config.EngineConfig) *btdigg {
	return &btdigg{Base: engine.NewBase(cfg, engine.Info{
		Name:       "btdigg",
		Key:        "btdigg",
		Shortcut:   "bt",
		Categories: engine.JoinCategories(models.CategoryFiles),
		Paging:     true,
		MaxPage:    btdiggMaxPage,
		Weight:     1.0,
	})}
}

func (b *btdigg) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := b.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", text)
	// The site counts pages from zero: p=0 is page 1.
	args.Set("p", strconv.Itoa(page-1))
	args.Set("order", "0")

	req := netx.NewRequest(http.MethodGet, btdiggSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (b *btdigg) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	out := &engine.Results{}
	if doc == nil {
		return out, nil
	}

	for _, row := range engine.Find(doc, btdiggRowXPath) {
		link := engine.FindOne(row, `.//div[@class="torrent_name"]//a`)
		title := engine.Text(link)
		if title == "" {
			continue
		}
		page := engine.AbsURL(btdiggBaseURL, engine.Attr(link, "href"))
		if !strings.HasPrefix(page, "http") {
			continue
		}

		files := engine.FindText(row, `.//span[@class="torrent_files"]`)
		size := engine.FindText(row, `.//span[@class="torrent_size"]`)
		magnet := engine.FindAttr(row, `.//div[@class="torrent_magnet"]//a/@href`)
		excerpt := engine.FindText(row, `.//div[@class="torrent_excerpt"]`)

		out.Add(b.Info().Name, models.Result{
			URL:      page,
			Title:    title,
			Content:  btdiggClip(btdiggTorrentLine(files, size, excerpt), btdiggSnippetRunes),
			Metadata: btdiggMeta(files, size, magnet),
		})
	}

	return out, nil
}

// btdiggTorrentLine renders what the row shows — the file count, the size and
// the file list the excerpt carries — as one line.
func btdiggTorrentLine(files, size, excerpt string) string {
	parts := make([]string, 0, 3)
	if files != "" {
		label := "files"
		if files == "1" {
			label = "file"
		}
		parts = append(parts, files+" "+label)
	}
	if size != "" {
		parts = append(parts, size)
	}
	if excerpt != "" {
		parts = append(parts, excerpt)
	}
	if len(parts) == 0 {
		return "BTDigg torrent"
	}
	return strings.Join(parts, " · ")
}

// btdiggMeta keeps the numbers and the magnet link, which the detail page would
// cost a second request for.
func btdiggMeta(files, size, magnet string) map[string]string {
	meta := map[string]string{}
	if files != "" {
		meta["files"] = files
	}
	if size != "" {
		meta["size"] = size
	}
	if strings.HasPrefix(magnet, "magnet:") {
		meta["magnet"] = magnet
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// btdiggClip caps a snippet at max runes, ellipsis included.
func btdiggClip(s string, max int) string {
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
