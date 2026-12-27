package impl

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// dmhy searches 動漫花園 (share.dmhy.org), an anime and manga torrent tracker
// with a server rendered list page, so one request answers the whole page.
//
// The search is /topics/list?keyword=<term>; page N is the same query under
// /topics/list/page/<N> (verified 2026-12-27: page 2 shares no row with page 1).
//
// One hit is one row of the topic table:
//
//	<tr>
//	  <td>2026/02/06 12:41<span style="display: none;">2026/02/06 12:41</span></td>
//	  <td><a class="sort-1" href="/topics/list/sort_id/1"><font>動畫</font></a></td>
//	  <td class="title"><a href="/topics/view/712743_…​.html">VCB-Studio […</a>…</td>
//	  <td><a class="download-arrow arrow-magnet" href="magnet:?xt=urn:btih:…">…</a>…</td>
//	  <td>13.1GB</td>
//	  <td><span class="btl_1">0</span></td>
//	  <td><span class="bts_1">0</span></td>
//	  <td>6</td>
//	  <td><a href="/topics/list/user_id/…">uploader</a></td>
//	</tr>
//
// The table has one column per number — size, then the two swarm columns the
// headers call 種子 (seeds) and 下載 (downloads), then 完成 (completed) — and the
// parser reads them by column, because that is what the page shows. The span
// classes on the two swarm cells are named the other way round (btl in the seed
// column), so the class names are the unreliable signal here, not the columns.
// A cell holding "-" means the tracker did not answer and stays empty.
//
// The date cell repeats its own text in a hidden span for the client side
// sorter, so only the first two fields are read.
//
// Verified live 2026-12-27 from this network: keyword=mononoke answers 27 rows
// with HTTP 200, keyword=1080 answers 80 rows, and page 2 of it starts at a
// different topic.
type dmhy struct{ *engine.Base }

const (
	// dmhyBaseURL is the site relative result links are resolved against.
	dmhyBaseURL = "https://share.dmhy.org"
	// dmhySearchURL is the list page; the keyword is a query parameter.
	dmhySearchURL = dmhyBaseURL + "/topics/list"
	// dmhyRowXPath selects body rows: the header cells hold <span class="title">,
	// the topic cells carry the class on the <td> itself.
	dmhyRowXPath = `//tbody/tr[td[@class="title"]]`
	// dmhyMaxPage caps the fan-out; the site pages 80 rows at a time.
	dmhyMaxPage = 5
	// dmhySnippetRunes is the display budget, ellipsis included.
	dmhySnippetRunes = 300
	// dmhyDateLayout is the timestamp format of the list: "2026/02/06 12:41".
	dmhyDateLayout = "2006/01/02 15:04"
)

func init() {
	engine.Register("dmhy", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newDmhyEngine(cfg), nil
	})
}

// newDmhyEngine builds the engine with its default metadata; the test asserts
// the same Info through the registry.
func newDmhyEngine(cfg config.EngineConfig) *dmhy {
	return &dmhy{Base: engine.NewBase(cfg, engine.Info{
		Name:       "dmhy",
		Key:        "dmhy",
		Shortcut:   "dmhy",
		Categories: engine.JoinCategories(models.CategoryFiles),
		Paging:     true,
		MaxPage:    dmhyMaxPage,
		Weight:     1.0,
	})}
}

func (d *dmhy) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := d.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	// Page 1 lives at /topics/list, page N under /topics/list/page/N.
	target := dmhySearchURL
	if page > 1 {
		target += "/page/" + strconv.Itoa(page)
	}
	args := url.Values{}
	args.Set("keyword", text)

	req := netx.NewRequest(http.MethodGet, target+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (d *dmhy) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	out := &engine.Results{}
	if doc == nil {
		return out, nil
	}

	for _, row := range engine.Find(doc, dmhyRowXPath) {
		anchor := engine.FindOne(row, `./td[@class="title"]/a[1]`)
		title := engine.Text(anchor)
		if title == "" {
			continue
		}
		page := engine.AbsURL(dmhyBaseURL, engine.Attr(anchor, "href"))
		if !strings.HasPrefix(page, "http") {
			continue
		}

		seeders := dmhyAmount(engine.FindText(row, "./td[6]"))
		leechers := dmhyAmount(engine.FindText(row, "./td[7]"))
		completed := dmhyAmount(engine.FindText(row, "./td[8]"))
		size := dmhyAmount(engine.FindText(row, "./td[5]"))
		category := engine.FindText(row, "./td[2]")
		magnet := engine.FindAttr(row, `.//a[contains(@class, "arrow-magnet")]/@href`)

		res := models.Result{
			URL:      page,
			Title:    title,
			Content:  dmhyClip(dmhyTorrentLine(seeders, leechers, size, category), dmhySnippetRunes),
			Metadata: dmhyMeta(seeders, leechers, size, completed, category, magnet),
		}
		if date := dmhyDate(engine.FindText(row, "./td[1]")); date != nil {
			res.PublishedDate = date
		}
		out.Add(d.Info().Name, res)
	}

	return out, nil
}

// dmhyAmount normalises a numeric cell: the tracker prints "-" when it has no
// value, which is not a zero and must not be shown as one.
func dmhyAmount(raw string) string {
	value := engine.CleanSpace(raw)
	if value == "" || value == "-" {
		return ""
	}
	return value
}

// dmhyTorrentLine renders the swarm, the size and the index category.
func dmhyTorrentLine(seeders, leechers, size, category string) string {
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
	if category != "" {
		parts = append(parts, category)
	}
	if len(parts) == 0 {
		return "dmhy torrent"
	}
	return strings.Join(parts, " · ")
}

// dmhyMeta keeps the numbers and the magnet link the row carries.
func dmhyMeta(seeders, leechers, size, completed, category, magnet string) map[string]string {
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
	if completed != "" {
		meta["completed"] = completed
	}
	if category != "" {
		meta["category"] = category
	}
	if strings.HasPrefix(magnet, "magnet:") {
		meta["magnet"] = magnet
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// dmhyDate reads the list timestamp. The cell repeats itself in a hidden span
// for the client side sorter, so only the first two fields are parsed.
func dmhyDate(raw string) *time.Time {
	fields := strings.Fields(engine.CleanSpace(raw))
	if len(fields) < 2 {
		return nil
	}
	date, err := time.Parse(dmhyDateLayout, fields[0]+" "+fields[1])
	if err != nil {
		return nil
	}
	utc := date.UTC()
	return &utc
}

// dmhyClip caps a snippet at max runes, ellipsis included.
func dmhyClip(s string, max int) string {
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
