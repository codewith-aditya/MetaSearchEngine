package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// piratebay searches The Pirate Bay through apibay.org, the JSON endpoint the
// site's own front end uses, so nothing is scraped (port of SearXNG's
// piratebay module).
//
// The request is one GET: q carries the term and cat=0 selects the whole "all"
// category tree, which is what the module's search_types maps the files category
// to. The answer is a JSON array of torrents — or, when nothing matches, an
// array with the single sentinel entry "No results returned", which is a
// successful answer and not a hit.
//
// The endpoint carries no magnet link, only the info hash; the magnet is built
// from it, so a client can start the download without the detail page. The
// detail page is built from the row id.
//
// The API answers at most 100 rows and has no page parameter, so the engine
// claims no paging: asking for page 2 would repeat page 1.
//
// Verified live 2026-12-27 from this network: q=ubuntu answers 100 torrents
// (HTTP 200, no key) with seeders, leechers, size and the added timestamp.
type piratebay struct{ *engine.Base }

const (
	// piratebayAPIURL is the JSON search endpoint.
	piratebayAPIURL = "https://apibay.org/q.php"
	// piratebaySiteURL is the site the detail pages live on.
	piratebaySiteURL = "https://thepiratebay.org"
	// piratebayCategoryFiles is the cat value for the "all" tree. The API's
	// per-type codes (100 music, 200 video) are narrower than the files
	// category this engine serves.
	piratebayCategoryFiles = "0"
	// piratebayNoResults is the sentinel name the API answers when nothing
	// matched; returning it as a hit would put a fake torrent in the list.
	piratebayNoResults = "No results returned"
	// piratebaySnippetRunes is the display budget, ellipsis included.
	piratebaySnippetRunes = 300
)

func init() {
	engine.Register("piratebay", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newPiratebayEngine(cfg), nil
	})
}

// newPiratebayEngine builds the engine with its default metadata; the test
// asserts the same Info through the registry.
func newPiratebayEngine(cfg config.EngineConfig) *piratebay {
	return &piratebay{Base: engine.NewBase(cfg, engine.Info{
		Name:       "piratebay",
		Key:        "piratebay",
		Shortcut:   "tpb",
		Categories: engine.JoinCategories(models.CategoryFiles),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

// piratebayEntry is one torrent of the answer. The API sends every field as a
// string, including the numbers, which is why the counters are parsed rather
// than decoded into ints.
type piratebayEntry struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	InfoHash string `json:"info_hash"`
	Seeders  string `json:"seeders"`
	Leechers string `json:"leechers"`
	NumFiles string `json:"num_files"`
	Size     string `json:"size"`
	Added    string `json:"added"`
	Category string `json:"category"`
	Username string `json:"username"`
}

func (p *piratebay) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}
	// The endpoint has no page parameter: one request is the whole search.
	if q.PageNo > 1 {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", text)
	args.Set("cat", piratebayCategoryFiles)

	req := netx.NewRequest(http.MethodGet, piratebayAPIURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (p *piratebay) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var payload []piratebayEntry
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("piratebay: parse error: %w", err)
	}

	out := &engine.Results{}
	// A single sentinel row means "nothing matched", which is an empty result
	// list, not an error.
	if len(payload) == 1 && strings.EqualFold(engine.CleanSpace(payload[0].Name), piratebayNoResults) {
		return out, nil
	}

	// The API answers in its own order; a torrent list is read by how alive the
	// swarm is, which is the order SearXNG sorts the same rows into.
	sort.SliceStable(payload, func(i, j int) bool {
		return piratebayCount(payload[i].Seeders) > piratebayCount(payload[j].Seeders)
	})

	for _, entry := range payload {
		title := engine.CleanSpace(entry.Name)
		id := engine.CleanSpace(entry.ID)
		if title == "" || id == "" || id == "0" {
			continue
		}

		seeders := piratebayCount(entry.Seeders)
		leechers := piratebayCount(entry.Leechers)
		files := piratebayCount(entry.NumFiles)
		size := piratebayHumanSize(entry.Size)

		res := models.Result{
			URL:      piratebaySiteURL + "/description.php?id=" + url.QueryEscape(id),
			Title:    title,
			Content:  piratebayClip(piratebayTorrentLine(seeders, leechers, size, files), piratebaySnippetRunes),
			Metadata: piratebayMeta(seeders, leechers, size, files, entry.InfoHash),
		}
		if date := piratebayDate(entry.Added); date != nil {
			res.PublishedDate = date
		}
		out.Add(p.Info().Name, res)
	}

	return out, nil
}

// piratebayCount reads one of the API's numeric strings: an unparsable value
// counts as zero rather than rejecting the whole answer.
func piratebayCount(raw string) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// piratebayHumanSize turns the byte count into the unit a torrent list shows,
// using the same 1024 steps and the same labels as SearXNG's humanize_bytes.
func piratebayHumanSize(raw string) string {
	n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || n <= 0 {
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

// piratebayTorrentLine renders the swarm and the size as one line.
func piratebayTorrentLine(seeders, leechers int, size string, files int) string {
	parts := []string{
		"S " + strconv.Itoa(seeders),
		"L " + strconv.Itoa(leechers),
	}
	if size != "" {
		parts = append(parts, size)
	}
	if files > 0 {
		label := "files"
		if files == 1 {
			label = "file"
		}
		parts = append(parts, strconv.Itoa(files)+" "+label)
	}
	return strings.Join(parts, " · ")
}

// piratebayMeta keeps the swarm numbers and the magnet link. The endpoint
// carries no magnet, so it is built from the info hash; a magnet without a
// tracker still resolves over DHT, which is how the swarm is found anyway.
func piratebayMeta(seeders, leechers int, size string, files int, infoHash string) map[string]string {
	meta := map[string]string{
		"seeders":  strconv.Itoa(seeders),
		"leechers": strconv.Itoa(leechers),
	}
	if size != "" {
		meta["size"] = size
	}
	if files > 0 {
		meta["files"] = strconv.Itoa(files)
	}
	if hash := strings.TrimSpace(infoHash); hash != "" && hash != strings.Repeat("0", len(hash)) {
		meta["magnet"] = "magnet:?xt=urn:btih:" + hash
	}
	return meta
}

// piratebayDate reads the added timestamp, which the API sends as unix seconds
// in a string. A zero means "unknown" and stays nil.
func piratebayDate(raw string) *time.Time {
	secs, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || secs <= 0 {
		return nil
	}
	date := time.Unix(secs, 0).UTC()
	return &date
}

// piratebayClip caps a snippet at max runes, ellipsis included.
func piratebayClip(s string, max int) string {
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
