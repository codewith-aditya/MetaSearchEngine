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

// archlinux searches the official Arch Linux repositories (core, extra,
// multilib) through the JSON endpoint behind archlinux.org/packages.
//
// This is not the AUR engine: archlinux.org indexes the binary packages the
// distribution ships, aur.archlinux.org indexes the user submitted build
// recipes. Both are in the repos category, they answer different questions and
// their result URLs live on different hosts.
//
// The answer is {"version":2,"limit":250,"valid":true,"results":[…]} with one
// object per package; there is no page parameter (a query returns up to the
// limit in one response), so the engine is single page and ranks the list
// itself: the package the user typed, then packages whose name carries the
// query, then the rest, each group by repository (core before extra before
// multilib) and name. That matters because the API answers in name order and
// matches a query against descriptions, provides and depends as well — "yaml"
// returns perl, which has nothing to do with YAML except an optional
// dependency, and should not lead the list.
//
// Verified live 2026-12-27: "yaml" → 50 packages, "json" → 147 packages, both
// HTTP 200 application/json, no key, no header required.
type archlinux struct{ *engine.Base }

const (
	// archlinuxSearchURL is the JSON search endpoint.
	archlinuxSearchURL = "https://archlinux.org/packages/search/json/"
	// archlinuxPackageURL renders a package page.
	archlinuxPackageURL = "https://archlinux.org/packages/"
	// archlinuxSnippetRunes is the display budget, ellipsis included.
	archlinuxSnippetRunes = 300
)

func init() {
	engine.Register("archlinux", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newArchLinuxEngine(cfg), nil
	})
}

// newArchLinuxEngine builds the engine with its default metadata. The test calls
// it directly, so it asserts the same Info the registry serves.
func newArchLinuxEngine(cfg config.EngineConfig) *archlinux {
	return &archlinux{Base: engine.NewBase(cfg, engine.Info{
		Name:       "archlinux",
		Key:        "archlinux",
		Shortcut:   "arch",
		Categories: engine.JoinCategories("it", "repos"),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

// archlinuxSearch is the envelope. limit/valid echo the request; only results
// carries information.
type archlinuxSearch struct {
	Version int       `json:"version"`
	Limit   int       `json:"limit"`
	Valid   bool      `json:"valid"`
	Results []archPkg `json:"results"`
}

// archPkg is one package. The API returns many more fields (depends,
// makedepends, provides, compressed size); only what the snippet shows is
// decoded.
type archPkg struct {
	Name        string   `json:"pkgname"`
	Base        string   `json:"pkgbase"`
	Repo        string   `json:"repo"`
	Arch        string   `json:"arch"`
	Version     string   `json:"pkgver"`
	Release     string   `json:"pkgrel"`
	Description string   `json:"pkgdesc"`
	URL         string   `json:"url"`
	LastUpdate  string   `json:"last_update"`
	FlagDate    string   `json:"flag_date"`
	Maintainers []string `json:"maintainers"`
	Licenses    []string `json:"licenses"`
}

func (a *archlinux) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// One response carries up to the API's limit: later pages are never asked for.
	if page := q.PageNo; page > 1 {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)

	req := netx.NewRequest(http.MethodGet, archlinuxSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (a *archlinux) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api archlinuxSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("archlinux: parse error: %w", err)
	}

	items := api.Results
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := archlinuxRank(items[i], q.Query), archlinuxRank(items[j], q.Query)
		if ri != rj {
			return ri < rj
		}
		if pi, pj := archlinuxRepoPriority(items[i].Repo), archlinuxRepoPriority(items[j].Repo); pi != pj {
			return pi < pj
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
			URL:           archlinuxPackageURL + url.PathEscape(item.Repo) + "/" + url.PathEscape(item.Arch) + "/" + url.PathEscape(name) + "/",
			Title:         name,
			Content:       archlinuxClip(archlinuxContent(item), archlinuxSnippetRunes),
			PublishedDate: archlinuxDate(item.LastUpdate),
			Metadata:      archlinuxMeta(item),
		}
		out.Add(a.Info().Name, res)
	}

	return out, nil
}

// archlinuxRank scores how well a package name matches the query: 0 for the
// name itself, 1 when the name carries the whole query, 2 when it carries one
// of its words, 3 for a match that only happened in a description or a
// dependency.
func archlinuxRank(item archPkg, query string) int {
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

// archlinuxRepoPriority orders the repositories: the ones every installation
// has, before the ones it does not.
func archlinuxRepoPriority(repo string) int {
	switch strings.ToLower(engine.CleanSpace(repo)) {
	case "core":
		return 0
	case "extra":
		return 1
	case "core-testing":
		return 2
	case "extra-testing":
		return 3
	case "multilib":
		return 4
	case "multilib-testing":
		return 5
	default:
		return 6
	}
}

// archlinuxContent builds the snippet: the synopsis, the version, where the
// package lives, who maintains it and its licence.
func archlinuxContent(item archPkg) string {
	parts := make([]string, 0, 5)
	if description := engine.CleanSpace(item.Description); description != "" {
		parts = append(parts, description)
	}
	if version := archlinuxVersion(item); version != "" {
		parts = append(parts, version)
	}
	if origin := archlinuxOrigin(item); origin != "" {
		parts = append(parts, origin)
	}
	if maintainers := engine.CleanSpace(strings.Join(item.Maintainers, ", ")); maintainers != "" {
		parts = append(parts, "maintained by "+maintainers)
	}
	if licenses := engine.CleanSpace(strings.Join(item.Licenses, ", ")); licenses != "" {
		parts = append(parts, licenses)
	}
	if len(parts) == 0 {
		return "Arch Linux package"
	}
	return strings.Join(parts, " · ")
}

// archlinuxVersion renders pkgver-pkgrel, the form pacman prints.
func archlinuxVersion(item archPkg) string {
	version := engine.CleanSpace(item.Version)
	release := engine.CleanSpace(item.Release)
	switch {
	case version == "":
		return ""
	case release == "":
		return version
	default:
		return version + "-" + release
	}
}

// archlinuxOrigin renders the repository and architecture the package page
// path encodes, e.g. "extra/x86_64".
func archlinuxOrigin(item archPkg) string {
	parts := make([]string, 0, 2)
	for _, part := range []string{item.Repo, item.Arch} {
		if part = engine.CleanSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "/")
}

// archlinuxMeta keeps the fields the snippet cannot hold.
func archlinuxMeta(item archPkg) map[string]string {
	meta := map[string]string{}
	if repo := engine.CleanSpace(item.Repo); repo != "" {
		meta["repository"] = repo
	}
	if arch := engine.CleanSpace(item.Arch); arch != "" {
		meta["architecture"] = arch
	}
	if version := archlinuxVersion(item); version != "" {
		meta["version"] = version
	}
	if len(item.Licenses) > 0 {
		meta["licenses"] = strings.Join(item.Licenses, ", ")
	}
	if base := engine.CleanSpace(item.Base); base != "" && base != item.Name {
		meta["package_base"] = base
	}
	if upstream := engine.CleanSpace(item.URL); strings.HasPrefix(upstream, "http") {
		meta["upstream"] = upstream
	}
	if engine.CleanSpace(item.FlagDate) != "" {
		meta["flagged_out_of_date"] = "true"
	}
	return meta
}

// archlinuxDate parses the API's timestamps ("2026-12-26T06:09:59.747Z"). The
// fractional seconds are why engine.ParseDate alone is not enough: its layouts
// stop at whole seconds.
func archlinuxDate(value string) *time.Time {
	value = engine.CleanSpace(value)
	if value == "" {
		return nil
	}
	if date := engine.ParseDate(value); date != nil {
		return date
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		utc := t.UTC()
		return &utc
	}
	return nil
}

// archlinuxClip caps a snippet at max runes, ellipsis included.
func archlinuxClip(s string, max int) string {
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
