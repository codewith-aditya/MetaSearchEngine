package impl

import (
	"context"
	"encoding/json"
	"fmt"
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

// torrents_csv searches torrents-csv.com, a public catalogue of torrents that a
// distributed-hash-table crawler harvested and that keeps a plain JSON service
// in front of it.
//
// The service is one GET, /service/search?q=<term>&size=<n>, and answers
// immediately — no key, no cookie, no wall:
//
//	{"torrents":[{"infohash":"232cd6…","name":"Ubuntu Linux Bible","size_bytes":8554738,
//	  "created_unix":1784214068,"seeders":23,"leechers":0,"completed":100,"id":120305},
//	  …],"next":864356}
//
// The rows arrive sorted by seeders, which is the order a torrent list is read
// in, so the parser keeps the answer order. "next" is the cursor of the next
// window rather than a page number; the service ignores a page parameter (page=2
// answers the same rows), so the engine claims no paging instead of repeating
// page 1.
//
// The catalogue has no page of its own for a torrent, but the site renders one
// per id under /torrent/<id>, which is what the result links to.
//
// Verified live 2026-12-27 from this network: q=ubuntu&size=25 answers 25 rows
// (HTTP 200) and /torrent/120305 answers 200.
type torrentsCSV struct{ *engine.Base }

const (
	// torrentsCSVServiceURL is the JSON search endpoint.
	torrentsCSVServiceURL = "https://torrents-csv.com/service/search"
	// torrentsCSVBaseURL is the site the detail pages live on.
	torrentsCSVBaseURL = "https://torrents-csv.com"
	// torrentsCSVPerPage is the window size the engine asks for.
	torrentsCSVPerPage = 25
	// torrentsCSVSnippetRunes is the display budget, ellipsis included.
	torrentsCSVSnippetRunes = 300
)

func init() {
	engine.Register("torrents_csv", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newTorrentsCSVEngine(cfg), nil
	})
}

// newTorrentsCSVEngine builds the engine with its default metadata; the test
// asserts the same Info through the registry.
func newTorrentsCSVEngine(cfg config.EngineConfig) *torrentsCSV {
	return &torrentsCSV{Base: engine.NewBase(cfg, engine.Info{
		Name:       "torrents_csv",
		Key:        "torrents_csv",
		Shortcut:   "tcsv",
		Categories: engine.JoinCategories(models.CategoryFiles),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

// torrentsCSVAnswer is the envelope: the window of torrents plus the cursor of
// the following one, which is not read because the engine does not page.
type torrentsCSVAnswer struct {
	Torrents []torrentsCSVEntry `json:"torrents"`
	Next     int64              `json:"next"`
}

// torrentsCSVEntry is one torrent. The numbers are real JSON numbers, so they
// decode straight into ints.
type torrentsCSVEntry struct {
	InfoHash    string `json:"infohash"`
	Name        string `json:"name"`
	SizeBytes   int64  `json:"size_bytes"`
	CreatedUnix int64  `json:"created_unix"`
	Seeders     int    `json:"seeders"`
	Leechers    int    `json:"leechers"`
	Completed   int    `json:"completed"`
	ID          int64  `json:"id"`
}

func (t *torrentsCSV) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}
	// The service has no page parameter; a second page would repeat the first.
	if q.PageNo > 1 {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", text)
	args.Set("size", strconv.Itoa(torrentsCSVPerPage))

	req := netx.NewRequest(http.MethodGet, torrentsCSVServiceURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (t *torrentsCSV) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var payload torrentsCSVAnswer
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("torrents_csv: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, entry := range payload.Torrents {
		title := engine.CleanSpace(entry.Name)
		if title == "" || entry.ID <= 0 {
			continue
		}

		size := torrentsCSVHumanSize(entry.SizeBytes)
		res := models.Result{
			URL:   torrentsCSVBaseURL + "/torrent/" + strconv.FormatInt(entry.ID, 10),
			Title: title,
			Content: torrentsCSVClip(
				torrentsCSVTorrentLine(entry.Seeders, entry.Leechers, size, entry.Completed),
				torrentsCSVSnippetRunes,
			),
			Metadata: torrentsCSVMeta(entry, size),
		}
		if entry.CreatedUnix > 0 {
			date := time.Unix(entry.CreatedUnix, 0).UTC()
			res.PublishedDate = &date
		}
		out.Add(t.Info().Name, res)
	}

	return out, nil
}

// torrentsCSVHumanSize turns the byte count into a unit, in the same 1024 steps
// and with the same labels as the other torrent engines use.
func torrentsCSVHumanSize(n int64) string {
	if n <= 0 {
		return ""
	}
	units := []string{"B", "kB", "MB", "GB", "TB", "PB"}
	value := float64(n)
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return strconv.FormatInt(n, 10) + " B"
	}
	return strconv.FormatFloat(value, 'f', 1, 64) + " " + units[unit]
}

// torrentsCSVTorrentLine renders the swarm, the size and the completed
// downloads the catalogue reports.
func torrentsCSVTorrentLine(seeders, leechers int, size string, completed int) string {
	parts := []string{
		"S " + strconv.Itoa(seeders),
		"L " + strconv.Itoa(leechers),
	}
	if size != "" {
		parts = append(parts, size)
	}
	if completed > 0 {
		parts = append(parts, strconv.Itoa(completed)+" completed")
	}
	return strings.Join(parts, " · ")
}

// torrentsCSVMeta keeps the counters, the info hash and the magnet link built
// from it — the catalogue serves no magnet of its own.
func torrentsCSVMeta(entry torrentsCSVEntry, size string) map[string]string {
	meta := map[string]string{
		"seeders":  strconv.Itoa(entry.Seeders),
		"leechers": strconv.Itoa(entry.Leechers),
	}
	if size != "" {
		meta["size"] = size
	}
	if entry.Completed > 0 {
		meta["completed"] = strconv.Itoa(entry.Completed)
	}
	if hash := strings.TrimSpace(entry.InfoHash); hash != "" {
		meta["infohash"] = hash
		meta["magnet"] = "magnet:?xt=urn:btih:" + hash
	}
	return meta
}

// torrentsCSVClip caps a snippet at max runes, ellipsis included.
func torrentsCSVClip(s string, max int) string {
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
