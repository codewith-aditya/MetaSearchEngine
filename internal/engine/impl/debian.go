package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// debian searches the Debian package index, packages.debian.org, through its
// server rendered search page. One hit is one package block:
//
//	<h3>Package json-glib-tools</h3>
//	<ul>
//	  <li class="trixie"><a class="resultlink" href="/trixie/json-glib-tools">
//	    trixie (stable)</a> (devel):
//	    GLib JSON manipulation library (tools)
//	    <br>1.10.6+ds-2: amd64 arm64 armel i386 ppc64el riscv64 s390x
//	  </li>
//	  … one <li> per suite that carries the package …
//	</ul>
//
// The page lists one block per package and one <li> per suite inside it. The
// engine emits one result per package, linking the suite the page itself marks
// as "(stable)" and falling back to the newest suite listed, because five rows
// for the same package in five suites would be five copies of one answer.
//
// The search needs an honest User-Agent. With a Mozilla identity the site
// answers 302 to /.internal/challenge.html ("One moment, please" — a script
// challenge) while the identifying UA gets the plain page: "metasucherengine/1.0
// (metasearch)" answered 200 with 11 packages for keywords=json, the same query
// with a Chrome UA answered 302 to the challenge (verified 2026-12-27). The
// settings entry may override the string with a `user_agent` extra.
//
// Debian suppresses results for keywords it considers too generic ("yaml"
// answers 1 package plus a note), which is the site's own policy: the engine
// reports what it is given and never pads the list.
type debian struct{ *engine.Base }

const (
	// debianSearchURL is the package search page.
	debianSearchURL = "https://packages.debian.org/search"
	// debianBase resolves the relative /<suite>/<package> hrefs.
	debianBase = "https://packages.debian.org"
	// debianDefaultUserAgent identifies this client. A Mozilla identity is
	// answered with the bot challenge instead of results.
	debianDefaultUserAgent = "metasucherengine/1.0 (metasearch)"
	// debianResultXPath selects the package blocks inside the result area;
	// the trailing header and footer headings are outside #psearchres.
	debianResultXPath = `//div[@id="psearchres"]/h3`
	// debianSnippetRunes is the display budget, ellipsis included.
	debianSnippetRunes = 300
)

func init() {
	engine.Register("debian", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newDebianEngine(cfg), nil
	})
}

// newDebianEngine builds the engine with its default metadata. The test calls it
// directly, so it asserts the same Info the registry serves.
func newDebianEngine(cfg config.EngineConfig) *debian {
	return &debian{Base: engine.NewBase(cfg, engine.Info{
		Name:       "debian",
		Key:        "debian",
		Shortcut:   "deb",
		Categories: engine.JoinCategories("it", "repos"),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

// debianUserAgent returns the identifying User-Agent the search page needs. The
// settings entry may override it with a `user_agent` extra.
func debianUserAgent(cfg config.EngineConfig) string {
	if ua := strings.TrimSpace(cfg.ExtraStr("user_agent", "")); ua != "" {
		return ua
	}
	return debianDefaultUserAgent
}

// debianSuite is one <li> of a package block: the same package in one suite.
type debianSuite struct {
	// label is the link text, e.g. "trixie (stable)".
	label string
	// href is the relative package page, e.g. "/trixie/json-glib-tools".
	href string
	// section is the archive section, e.g. "devel".
	section string
	// description is the synopsis the row prints.
	description string
	// version is the version the row prints before the architecture list.
	version string
	// arches is the architecture list after the version.
	arches string
}

func (d *debian) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// The page has no page parameter: it answers every matching package at once.
	if page := q.PageNo; page > 1 {
		return nil, nil
	}

	args := url.Values{}
	args.Set("keywords", q.Query)
	// searchon=names matches package names; the descriptions search is a
	// different index and answers a different page layout.
	args.Set("searchon", "names")
	// Without suite/section the page defaults to one suite only.
	args.Set("suite", "all")
	args.Set("section", "all")

	req := netx.NewRequest(http.MethodGet, debianSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	req.SetHeader("User-Agent", debianUserAgent(d.Config()))
	return req, nil
}

func (d *debian) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("debian: parse error, empty document")
	}

	out := &engine.Results{}
	for _, heading := range engine.Find(doc, debianResultXPath) {
		name := strings.TrimSpace(strings.TrimPrefix(engine.Text(heading), "Package "))
		if name == "" {
			continue
		}

		suites := debianSuites(heading)
		if len(suites) == 0 {
			continue
		}
		// One result per package: the stable suite when the page names one,
		// otherwise the newest suite listed (the page lists oldest first).
		chosen := debianPreferred(suites)

		link := engine.AbsURL(debianBase, chosen.href)
		if !strings.HasPrefix(link, "http") {
			// Without a usable href the package page is still derivable.
			link = debianBase + "/" + url.PathEscape(name)
		}

		res := models.Result{
			URL:      link,
			Title:    name,
			Content:  debianClip(debianContent(chosen, len(suites)), debianSnippetRunes),
			Metadata: debianMeta(chosen, suites),
		}
		out.Add(d.Info().Name, res)
	}

	return out, nil
}

// debianSuites reads the <li> rows one package block lists.
func debianSuites(heading *html.Node) []debianSuite {
	list := engine.FindOne(heading, `following-sibling::ul[1]`)
	if list == nil {
		return nil
	}
	out := make([]debianSuite, 0, 5)
	for _, item := range engine.Find(list, `./li`) {
		suite := debianSuiteFrom(item)
		if suite.label == "" || suite.href == "" {
			// One <li> in the sid rows is a ports note without a link, not a
			// suite: it carries no page to link to.
			continue
		}
		out = append(out, suite)
	}
	return out
}

// debianSuiteFrom reads one row: the suite link, the section and the synopsis
// with the version and architecture list behind it.
func debianSuiteFrom(item *html.Node) debianSuite {
	link := engine.FindOne(item, `./a[@class="resultlink"]`)
	if link == nil {
		link = engine.FindOne(item, `./a`)
	}
	if link == nil {
		return debianSuite{}
	}
	suite := debianSuite{
		label: engine.Text(link),
		href:  engine.Attr(link, "href"),
	}
	// The row text is "<label> (section): <synopsis> <version>: <archs>".
	rest := strings.TrimSpace(strings.TrimPrefix(engine.Text(item), suite.label))
	if strings.HasPrefix(rest, "(") {
		if idx := strings.Index(rest, "):"); idx > 0 {
			suite.section = strings.TrimSpace(rest[1:idx])
			rest = strings.TrimSpace(rest[idx+2:])
		}
	}
	suite.description, suite.version, suite.arches = debianSplit(rest)
	return suite
}

// debianSplit separates "synopsis 1.2.3-1: amd64 arm64" into its three parts.
// The architecture list is the tail after the last ": "; the version is the
// last word of what is left, when it looks like a version.
func debianSplit(detail string) (description, version, arches string) {
	detail = engine.CleanSpace(detail)
	if idx := strings.LastIndex(detail, ": "); idx > 0 {
		detail, arches = detail[:idx], engine.CleanSpace(detail[idx+2:])
	}
	// A row may carry a bracketed note after the version ("[ debports ]",
	// "[ contrib ]"); it belongs in the snippet, not in the version.
	note := ""
	if strings.HasSuffix(detail, "]") {
		if idx := strings.LastIndex(detail, "["); idx > 0 {
			note = engine.CleanSpace(detail[idx:])
			detail = strings.TrimSpace(detail[:idx])
		}
	}
	fields := strings.Fields(detail)
	if n := len(fields); n > 0 && debianVersionLike(fields[n-1]) {
		version = fields[n-1]
		description = strings.TrimSpace(strings.TrimSuffix(detail, fields[n-1]))
	} else {
		description = detail
	}
	if note != "" {
		description = strings.TrimSpace(description + " " + note)
	}
	return description, version, arches
}

// debianPreferred picks the row a result should link to.
func debianPreferred(suites []debianSuite) debianSuite {
	for _, suite := range suites {
		if strings.Contains(suite.label, "(stable)") {
			return suite
		}
	}
	return suites[len(suites)-1]
}

// debianContent builds the snippet: the suite the link points at, the section,
// the synopsis and the version, plus how many suites carry the package.
func debianContent(suite debianSuite, total int) string {
	parts := make([]string, 0, 5)
	if suite.label != "" {
		parts = append(parts, suite.label)
	}
	if suite.section != "" {
		parts = append(parts, suite.section)
	}
	if suite.description != "" {
		parts = append(parts, suite.description)
	}
	if suite.version != "" {
		parts = append(parts, suite.version)
	}
	if total > 1 {
		parts = append(parts, strconv.Itoa(total)+" suites")
	}
	if len(parts) == 0 {
		return "Debian package"
	}
	return strings.Join(parts, " · ")
}

// debianMeta keeps the numbers the snippet cannot hold.
func debianMeta(suite debianSuite, suites []debianSuite) map[string]string {
	meta := map[string]string{}
	if suite.label != "" {
		meta["suite"] = suite.label
	}
	if suite.section != "" {
		meta["section"] = suite.section
	}
	if suite.version != "" {
		meta["version"] = suite.version
	}
	if suite.arches != "" {
		meta["architectures"] = suite.arches
	}
	if len(suites) > 1 {
		labels := make([]string, 0, len(suites))
		for _, s := range suites {
			if s.label != "" {
				labels = append(labels, s.label)
			}
		}
		meta["suites"] = strings.Join(labels, ", ")
	}
	return meta
}

// debianClip caps a snippet at max runes, ellipsis included.
func debianClip(s string, max int) string {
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

// debianVersionLike reports whether a token looks like a Debian version
// ("1.10.6+ds-2", "0.2.7-r0", "4.2.1-1~bpo12+1"). It keeps the version split
// from turning a synopsis that happens to end in a number into a version.
func debianVersionLike(token string) bool {
	if token == "" {
		return false
	}
	digit := false
	for _, r := range token {
		switch {
		case r >= '0' && r <= '9':
			digit = true
		case unicode.IsLetter(r), r == '.', r == '-', r == '+', r == '~', r == ':':
		default:
			return false
		}
	}
	return digit
}
