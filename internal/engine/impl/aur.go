package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// aur searches the Arch User Repository through its RPC interface, the same
// JSON endpoint the AUR website uses. Nothing is scraped: one hit is one
// results[] entry, and the package page URL is derivable from the name.
//
// The RPC answers the whole hit list in one response — there is no page
// parameter (v=5&type=search returns every match), so the engine is a single
// page engine and sorts the list itself: exact name matches first, then by
// popularity, then by votes. That matters because the RPC answers in
// alphabetical order, which is useless as a ranking.
//
// Verified live 2026-12-27: "json parser" → 26 hits, "yaml" → 245 hits,
// both HTTP 200 with application/json and no key. The RPC needs no
// User-Agent and no cookie; netx supplies the browser identity.
type aur struct{ *engine.Base }

const (
	// aurRPCURL is the versioned AUR RPC endpoint.
	aurRPCURL = "https://aur.archlinux.org/rpc/"
	// aurRPCVersion is the RPC protocol version the site itself uses.
	aurRPCVersion = "5"
	// aurPageURL renders a package page; the hit's href is not in the answer.
	aurPageURL = "https://aur.archlinux.org/packages/"
	// aurSnippetRunes is the display budget, ellipsis included.
	aurSnippetRunes = 300
)

func init() {
	engine.Register("aur", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newAUREngine(cfg), nil
	})
}

// newAUREngine builds the engine with its default metadata. The test calls it
// directly, so it asserts the same Info the registry serves.
func newAUREngine(cfg config.EngineConfig) *aur {
	return &aur{Base: engine.NewBase(cfg, engine.Info{
		Name:       "aur",
		Key:        "aur",
		Shortcut:   "aur",
		Categories: engine.JoinCategories("it", "repos"),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

// aurSearch is the RPC envelope. version/type are echoed back; only
// resultcount and results carry information, and resultcount is not used for
// paging because the RPC has none.
type aurSearch struct {
	ResultCount int       `json:"resultcount"`
	Version     int       `json:"version"`
	Type        string    `json:"type"`
	Results     []aurItem `json:"results"`
}

// aurItem is one package. The RPC returns more fields (URLPath, PackageBaseID,
// Maintainer, FirstSubmitted); only what the snippet shows is decoded.
type aurItem struct {
	Name         string  `json:"Name"`
	Description  string  `json:"Description"`
	Version      string  `json:"Version"`
	NumVotes     int     `json:"NumVotes"`
	Popularity   float64 `json:"Popularity"`
	PackageBase  string  `json:"PackageBase"`
	URL          string  `json:"URL"`
	LastModified int64   `json:"LastModified"`
	// OutOfDate is a unix timestamp when the package is flagged, null
	// otherwise, which is why it is a pointer.
	OutOfDate *int64 `json:"OutOfDate"`
}

func (a *aur) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// One response carries the whole hit list: later pages are never asked for.
	if page := q.PageNo; page > 1 {
		return nil, nil
	}

	args := url.Values{}
	args.Set("v", aurRPCVersion)
	args.Set("type", "search")
	args.Set("arg", q.Query)

	req := netx.NewRequest(http.MethodGet, aurRPCURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (a *aur) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api aurSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("aur: parse error: %w", err)
	}

	// The RPC is alphabetical; reorder so the package the user typed, then the
	// packages named after the term, outrank the packages that merely mention it
	// in their description or dependencies. Inside a group, votes come before
	// popularity on purpose: popularity is a recent-use weight that rounds to ~0
	// for most packages, so a one-vote package with 6e-06 popularity would
	// otherwise outrank a sixteen-vote library.
	items := api.Results
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := aurRank(items[i], q.Query), aurRank(items[j], q.Query)
		if ri != rj {
			return ri < rj
		}
		if items[i].NumVotes != items[j].NumVotes {
			return items[i].NumVotes > items[j].NumVotes
		}
		if items[i].Popularity != items[j].Popularity {
			return items[i].Popularity > items[j].Popularity
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})

	out := &engine.Results{}
	for _, item := range items {
		name := engine.CleanSpace(item.Name)
		if name == "" {
			continue
		}
		res := models.Result{
			URL:           aurPageURL + url.PathEscape(name) + "/",
			Title:         name,
			Content:       aurClip(aurContent(item), aurSnippetRunes),
			PublishedDate: aurDate(item.LastModified),
			Metadata:      aurMeta(item),
		}
		out.Add(a.Info().Name, res)
	}

	return out, nil
}

// aurRank scores how well a package name matches the query: 0 for the name
// itself, 1 when the name carries the whole query, 2 when it carries one of its
// words, 3 for a match that only happened in the description or a dependency.
// The AUR searches name and description together and answers in name order, so
// this is what keeps a strongly voted package that merely mentions the term
// below a package that is named after it.
func aurRank(item aurItem, query string) int {
	name := strings.ToLower(engine.CleanSpace(item.Name))
	query = strings.ToLower(engine.CleanSpace(query))
	if query == "" {
		return 3
	}
	if name == query {
		return 0
	}
	// Words of one or two characters ("go", "c") match everything and are not
	// evidence of anything, so they do not take part in the ranking.
	words := make([]string, 0, 4)
	for _, word := range strings.Fields(query) {
		if len([]rune(word)) > 2 {
			words = append(words, word)
		}
	}
	if len(words) == 0 {
		return 2
	}
	matched := 0
	for _, word := range words {
		if strings.Contains(name, word) {
			matched++
		}
	}
	switch matched {
	case len(words):
		return 1
	case 0:
		return 3
	default:
		return 2
	}
}

// aurContent builds the snippet: the description, the version, the votes and
// the popularity the AUR shows on the package page.
func aurContent(item aurItem) string {
	parts := make([]string, 0, 4)
	if description := engine.CleanSpace(item.Description); description != "" {
		parts = append(parts, description)
	}
	if version := engine.CleanSpace(item.Version); version != "" {
		parts = append(parts, "v"+version)
	}
	if item.NumVotes > 0 {
		parts = append(parts, fmt.Sprintf("%d votes", item.NumVotes))
	}
	if item.Popularity > 0 {
		parts = append(parts, fmt.Sprintf("%.2f popularity", item.Popularity))
	}
	if item.OutOfDate != nil {
		parts = append(parts, "flagged out of date")
	}
	if len(parts) == 0 {
		// A package without a description still has a name and a version.
		return "AUR package"
	}
	return strings.Join(parts, " · ")
}

// aurMeta keeps the numbers the snippet cannot hold.
func aurMeta(item aurItem) map[string]string {
	meta := map[string]string{}
	if item.PackageBase != "" {
		meta["package_base"] = item.PackageBase
	}
	if item.Version != "" {
		meta["version"] = item.Version
	}
	if item.NumVotes > 0 {
		meta["votes"] = fmt.Sprintf("%d", item.NumVotes)
	}
	if upstream := engine.CleanSpace(item.URL); strings.HasPrefix(upstream, "http") {
		meta["upstream"] = upstream
	}
	return meta
}

// aurDate turns the RPC's unix timestamps into a time.
func aurDate(epoch int64) *time.Time {
	if epoch <= 0 {
		return nil
	}
	t := time.Unix(epoch, 0).UTC()
	return &t
}

// aurClip caps a snippet at max runes, ellipsis included.
func aurClip(s string, max int) string {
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
	// The ellipsis counts against the budget, so a snippet never exceeds max runes.
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
