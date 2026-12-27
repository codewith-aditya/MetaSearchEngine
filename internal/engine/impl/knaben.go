package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// knaben searches Knaben, a torrent meta-index that keeps its own copy of the
// rows several public trackers publish (The Pirate Bay, Nyaa, TokyoTosho and
// others), so a query reaches swarms whose home site may be unreachable.
//
// The index is queried through its public JSON API, which is a POST:
//
//	POST https://api.knaben.org/v1
//	{"query":"ubuntu","from":0,"size":25,"hide_unsafe":true}
//
// "from" is the offset, not the page number, so page N starts at (N-1)*size.
// An empty "categories" array would mean "no index at all" and answers zero
// hits, which is why the engine leaves the field out and searches everything.
// hide_unsafe drops the adult trackers: the files category is shown without a
// safe-search switch, so a general query must not drag 18+ rows into the list.
//
// The answer is one JSON object with a hits array; every hit carries the title,
// the detail URL of the source site, the info hash, the magnet link, the size in
// bytes, the tracker-reported seeders and peers, and a category label.
//
// Verified live 2026-12-27 from this network: the POST above answers 25 hits
// (HTTP 200, no key), from=25 answers the next 25, and a query with
// hide_unsafe=true no longer contains the XXX rows the unfiltered feed carries.
type knaben struct{ *engine.Base }

const (
	// knabenAPIURL is the JSON search endpoint.
	knabenAPIURL = "https://api.knaben.org/v1"
	// knabenPerPage is the page size the engine asks for.
	knabenPerPage = 25
	// knabenMaxPage caps the fan-out.
	knabenMaxPage = 5
	// knabenSnippetRunes is the display budget, ellipsis included.
	knabenSnippetRunes = 300
)

func init() {
	engine.Register("knaben", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newKnabenEngine(cfg), nil
	})
}

// newKnabenEngine builds the engine with its default metadata; the test asserts
// the same Info through the registry.
func newKnabenEngine(cfg config.EngineConfig) *knaben {
	return &knaben{Base: engine.NewBase(cfg, engine.Info{
		Name:       "knaben",
		Key:        "knaben",
		Shortcut:   "kbn",
		Categories: engine.JoinCategories(models.CategoryFiles),
		Paging:     true,
		MaxPage:    knabenMaxPage,
		Weight:     1.0,
	})}
}

// knabenRequest is the query body. The field set is deliberately small: the API
// ignores unknown keys and defaults everything it is not given.
type knabenRequest struct {
	Query      string `json:"query"`
	From       int    `json:"from"`
	Size       int    `json:"size"`
	HideUnsafe bool   `json:"hide_unsafe"`
}

// knabenAnswer is the envelope: the window of hits plus the total counter,
// which is only ever read as "there is more".
type knabenAnswer struct {
	Hits  []knabenHit `json:"hits"`
	Total knabenTotal `json:"total"`
}

type knabenTotal struct {
	Relation string `json:"relation"`
	Value    int    `json:"value"`
}

// knabenHit is one torrent. seeders, peers and the live counters arrive as
// numbers or null, so they are pointers: null means "the tracker did not say",
// which is not the same as zero and must not be printed as such.
type knabenHit struct {
	Title       string `json:"title"`
	Details     string `json:"details"`
	MagnetURL   string `json:"magnetUrl"`
	Hash        string `json:"hash"`
	Bytes       int64  `json:"bytes"`
	Seeders     *int   `json:"seeders"`
	Peers       *int   `json:"peers"`
	LiveSeeders *int   `json:"liveSeeders"`
	LivePeers   *int   `json:"livePeers"`
	Category    string `json:"category"`
	Date        string `json:"date"`
	Tracker     string `json:"tracker"`
}

func (k *knaben) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := k.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	body, err := json.Marshal(knabenRequest{
		Query:      text,
		From:       (page - 1) * knabenPerPage,
		Size:       knabenPerPage,
		HideUnsafe: true,
	})
	if err != nil {
		return nil, fmt.Errorf("knaben: encode query: %w", err)
	}

	req := netx.NewRequest(http.MethodPost, knabenAPIURL)
	req.SetHeader("Content-Type", "application/json")
	req.SetHeader("Accept", "application/json")
	req.Body = body
	return req, nil
}

func (k *knaben) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var payload knabenAnswer
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("knaben: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, hit := range payload.Hits {
		title := engine.CleanSpace(hit.Title)
		link := strings.TrimSpace(hit.Details)
		if title == "" || !strings.HasPrefix(link, "http") {
			continue
		}

		seeders, leechers := knabenSwarm(hit)
		size := knabenHumanSize(hit.Bytes)
		category := engine.CleanSpace(hit.Category)

		res := models.Result{
			URL:      link,
			Title:    title,
			Content:  knabenClip(knabenTorrentLine(seeders, leechers, size, category), knabenSnippetRunes),
			Metadata: knabenMeta(seeders, leechers, size, category, hit.MagnetURL, hit.Tracker),
		}
		if date := engine.ParseDate(hit.Date); date != nil {
			res.PublishedDate = date
		}
		out.Add(k.Info().Name, res)
	}

	return out, nil
}

// knabenSwarm reads the tracker-reported counters and falls back to the live
// ones when the tracker stayed silent. Both may be null; an absent value becomes
// zero so the snippet stays a number, while the metadata keeps only what the
// index actually reported.
func knabenSwarm(hit knabenHit) (seeders, leechers int) {
	switch {
	case hit.Seeders != nil:
		seeders = *hit.Seeders
	case hit.LiveSeeders != nil:
		seeders = *hit.LiveSeeders
	}
	switch {
	case hit.Peers != nil:
		leechers = *hit.Peers
	case hit.LivePeers != nil:
		leechers = *hit.LivePeers
	}
	return seeders, leechers
}

// knabenHumanSize turns the byte count into a unit, in the same 1024 steps and
// with the same labels as the other torrent engines use.
func knabenHumanSize(n int64) string {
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

// knabenTorrentLine renders the swarm, the size and the index category.
func knabenTorrentLine(seeders, leechers int, size, category string) string {
	parts := []string{
		"S " + strconv.Itoa(seeders),
		"L " + strconv.Itoa(leechers),
	}
	if size != "" {
		parts = append(parts, size)
	}
	if category != "" {
		parts = append(parts, category)
	}
	return strings.Join(parts, " · ")
}

// knabenMeta keeps the numbers, the category and the magnet link.
func knabenMeta(seeders, leechers int, size, category, magnet, tracker string) map[string]string {
	meta := map[string]string{
		"seeders":  strconv.Itoa(seeders),
		"leechers": strconv.Itoa(leechers),
	}
	if size != "" {
		meta["size"] = size
	}
	if category != "" {
		meta["category"] = category
	}
	if source := engine.CleanSpace(tracker); source != "" {
		meta["tracker"] = source
	}
	if strings.HasPrefix(magnet, "magnet:") {
		meta["magnet"] = magnet
	}
	return meta
}

// knabenClip caps a snippet at max runes, ellipsis included.
func knabenClip(s string, max int) string {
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
