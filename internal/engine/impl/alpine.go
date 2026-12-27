package impl

import (
	"context"
	"fmt"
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

// alpine searches the Alpine Linux package index, pkgs.alpinelinux.org, through
// its server rendered search table.
//
// The `name` filter is a SQL LIKE pattern, not a substring search: "yaml"
// answers exactly one package (the one named yaml) and "ya" answers none,
// while "*yaml*" answers 50 rows (verified 2026-12-27). The engine therefore
// wraps every word of the query in wildcards and joins the words with one:
// "json glib" becomes "*json*glib*", which is the site's own "contains json,
// then glib" semantics and answers json-glib, json-glib-dev and friends. A
// multi-word query whose words never appear in that order answers nothing —
// that is the filter, not a parser failure.
//
// One row is one package in one branch/repository/architecture, and the row
// already carries the absolute path of the package page:
//
//	<td class="package">
//	  <a aria-label="YAML 1.1 parser and emitter written in C"
//	     href="/package/edge/main/x86_64/yaml">yaml</a></td>
//	<td class="version"><strong …>0.2.7-r0</strong></td>
//	<td class="url"><a href="https://pyyaml.org/wiki/LibYAML">URL</a></td>
//	<td class="license">MIT</td>
//	<td class="branch">edge</td><td class="repo">main</td>
//	<td class="arch">x86_64</td><td class="maintainer">Natanael Copa</td>
//
// The page shows 50 rows and pages with ?page=N, which the engine passes
// through; the site's defaults (branch edge, architecture x86_64) are kept
// because they are what the search form preselects.
type alpine struct{ *engine.Base }

const (
	// alpineSearchURL is the package search page.
	alpineSearchURL = "https://pkgs.alpinelinux.org/packages"
	// alpineBase resolves the relative /package/… hrefs.
	alpineBase = "https://pkgs.alpinelinux.org"
	// alpineRowXPath selects result rows only: the page has one table, and its
	// first row is the header inside <thead>.
	alpineRowXPath = `//table[contains(concat(" ", normalize-space(@class), " "), " pure-table ")]//tbody/tr`
	// alpineMaxPage caps the fan-out; the site pages 50 rows at a time.
	alpineMaxPage = 5
	// alpineSnippetRunes is the display budget, ellipsis included.
	alpineSnippetRunes = 300
)

func init() {
	engine.Register("alpine", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newAlpineEngine(cfg), nil
	})
}

// newAlpineEngine builds the engine with its default metadata. The test calls it
// directly, so it asserts the same Info the registry serves.
func newAlpineEngine(cfg config.EngineConfig) *alpine {
	return &alpine{Base: engine.NewBase(cfg, engine.Info{
		Name:       "alpine",
		Key:        "alpine",
		Shortcut:   "alp",
		Categories: engine.JoinCategories("it", "repos"),
		Paging:     true,
		MaxPage:    alpineMaxPage,
		Weight:     1.0,
	})}
}

func (a *alpine) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := a.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("name", alpinePattern(q.Query))
	if page > 1 {
		args.Set("page", strconv.Itoa(page))
	}

	req := netx.NewRequest(http.MethodGet, alpineSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (a *alpine) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("alpine: parse error, empty document")
	}

	out := &engine.Results{}
	for _, row := range engine.Find(doc, alpineRowXPath) {
		link := engine.FindOne(row, `.//td[contains(concat(" ", normalize-space(@class), " "), " package ")]/a`)
		name := engine.Text(link)
		if name == "" {
			continue
		}
		href := engine.Attr(link, "href")
		page := engine.AbsURL(alpineBase, href)
		if !strings.HasPrefix(page, "http") {
			continue
		}

		res := models.Result{
			URL:      page,
			Title:    name,
			Content:  alpineClip(alpineContent(row, link), alpineSnippetRunes),
			Metadata: alpineMeta(row),
		}
		out.Add(a.Info().Name, res)
	}

	return out, nil
}

// alpinePattern turns a query into the LIKE pattern the site expects: every
// word wrapped in wildcards, the words joined by one wildcard. "json glib"
// becomes "*json*glib*"; a query that already contains wildcards is left alone.
func alpinePattern(query string) string {
	query = engine.CleanSpace(query)
	if query == "" {
		return ""
	}
	if strings.ContainsAny(query, "*%") {
		return query
	}
	words := strings.Fields(query)
	for i, word := range words {
		words[i] = "*" + word + "*"
	}
	// One wildcard between the words already closes the previous word and opens
	// the next, so the doubled edges are collapsed to keep the pattern readable.
	return strings.ReplaceAll(strings.Join(words, ""), "**", "*")
}

// alpineContent builds the snippet: the synopsis the row keeps in the link's
// aria-label, the version, the branch/repository/architecture the row belongs to
// and the license.
func alpineContent(row *html.Node, link *html.Node) string {
	parts := make([]string, 0, 4)
	if description := engine.CleanSpace(engine.Attr(link, "aria-label")); description != "" {
		parts = append(parts, description)
	}
	if version := engine.FindText(row, `.//td[contains(concat(" ", normalize-space(@class), " "), " version ")]`); version != "" {
		parts = append(parts, version)
	}
	if origin := alpineOrigin(row); origin != "" {
		parts = append(parts, origin)
	}
	if license := engine.FindText(row, `.//td[contains(concat(" ", normalize-space(@class), " "), " license ")]`); license != "" {
		parts = append(parts, license)
	}
	if maintainer := engine.FindText(row, `.//td[contains(concat(" ", normalize-space(@class), " "), " maintainer ")]`); maintainer != "" {
		parts = append(parts, "maintained by "+maintainer)
	}
	if len(parts) == 0 {
		return "Alpine package"
	}
	return strings.Join(parts, " · ")
}

// alpineOrigin renders the branch/repository/architecture triple, e.g.
// "edge/main/x86_64", which is what the package page path encodes.
func alpineOrigin(row *html.Node) string {
	branch := engine.FindText(row, `.//td[contains(concat(" ", normalize-space(@class), " "), " branch ")]`)
	repo := engine.FindText(row, `.//td[contains(concat(" ", normalize-space(@class), " "), " repo ")]`)
	arch := engine.FindText(row, `.//td[contains(concat(" ", normalize-space(@class), " "), " arch ")]`)
	parts := make([]string, 0, 3)
	for _, part := range []string{branch, repo, arch} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "/")
}

// alpineMeta keeps the fields the snippet cannot hold.
func alpineMeta(row *html.Node) map[string]string {
	meta := map[string]string{}
	if version := engine.FindText(row, `.//td[contains(concat(" ", normalize-space(@class), " "), " version ")]`); version != "" {
		meta["version"] = version
	}
	if branch := engine.FindText(row, `.//td[contains(concat(" ", normalize-space(@class), " "), " branch ")]`); branch != "" {
		meta["branch"] = branch
	}
	if repo := engine.FindText(row, `.//td[contains(concat(" ", normalize-space(@class), " "), " repo ")]`); repo != "" {
		meta["repository"] = repo
	}
	if arch := engine.FindText(row, `.//td[contains(concat(" ", normalize-space(@class), " "), " arch ")]`); arch != "" {
		meta["architecture"] = arch
	}
	if license := engine.FindText(row, `.//td[contains(concat(" ", normalize-space(@class), " "), " license ")]`); license != "" {
		meta["license"] = license
	}
	// The URL column is the upstream project, not a package page.
	if upstream := engine.FindAttr(row, `.//td[contains(concat(" ", normalize-space(@class), " "), " url ")]/a/@href`); strings.HasPrefix(upstream, "http") {
		meta["upstream"] = upstream
	}
	return meta
}

// alpineClip caps a snippet at max runes, ellipsis included.
func alpineClip(s string, max int) string {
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
