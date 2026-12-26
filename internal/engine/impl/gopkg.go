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

// gopkg searches pkg.go.dev, the Go package index, through the server rendered
// search page. One hit is a div.SearchSnippet:
//
//	<div class="SearchSnippet">
//	  <h2><a href="/github.com/json-iterator/go" data-test-id="snippet-title">
//	    jsoniter
//	    <span class="SearchSnippet-header-path">(github.com/json-iterator/go)</span>
//	  </a></h2>
//	  <p class="SearchSnippet-synopsis">Package jsoniter implements ...</p>
//	  <div class="SearchSnippet-infoLabel">
//	    <a ...>Imported by <strong>18,454</strong></a>
//	    <span ...><strong>v1.1.12</strong> published on
//	      <span data-test-id="snippet-published"><strong>Sep 11, 2021</strong></span></span>
//	    <span data-test-id="snippet-license"><a ...>MIT</a></span>
//	  </div>
//	</div>
//
// The visible title is the package's own name ("jsoniter"); the import path is
// in span.SearchSnippet-header-path and is what the result URL is built from,
// so subpackages of one module stay distinct.
//
// Paging stays off. The page has no page parameter: ?page=2 answers 200 with
// the page 1 hits in the same order (verified 2026-12-27) and the only "more
// results" link just raises ?limit=25 to ?limit=100, which is a bigger first
// page rather than a second one. Rows without a synopsis (5 of the 25 in the
// fixture) still have a version, a license and an import count, so the snippet
// is built from those instead of being left empty. The "Other packages in
// module ..." chips are not decoded: they are navigation, not results.
type gopkg struct{ *engine.Base }

const (
	// gopkgBase resolves the relative package hrefs.
	gopkgBase = "https://pkg.go.dev"
	// gopkgSearchURL is the HTML package search page.
	gopkgSearchURL = gopkgBase + "/search"
	// gopkgPerPage asks for the page size the site uses by default; limit=100
	// is the only other value it accepts.
	gopkgPerPage = 25
	// gopkgSnippetXPath selects result rows only. The class is matched on word
	// boundaries so SearchSnippet-headerContainer/-synopsis/-infoLabel (same
	// prefix, different element) cannot leak in.
	gopkgSnippetXPath = `//div[contains(concat(" ", normalize-space(@class), " "), " SearchSnippet ")]`
	// gopkgInfoXPath selects the label row that carries the numbers.
	gopkgInfoXPath = `.//div[contains(concat(" ", normalize-space(@class), " "), " SearchSnippet-infoLabel ")]`
)

func init() {
	engine.Register("gopkg", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &gopkg{Base: engine.NewBase(cfg, engine.Info{
			Name:       "gopkg",
			Key:        "gopkg",
			Shortcut:   "gopkg",
			Categories: engine.JoinCategories("it", "repos"),
			Paging:     false,
			MaxPage:    1,
			Weight:     1.0,
		})}, nil
	})
}

func (g *gopkg) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// Single page: page 2..N is never asked for, the engine reports no hits.
	if page := q.PageNo; page > 1 {
		return nil, nil
	}

	// m=package pins the Packages tab; without it the same parameter set can
	// land on the Symbols tab, where the markup is different.
	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("m", "package")
	args.Set("limit", strconv.Itoa(gopkgPerPage))

	req := netx.NewRequest(http.MethodGet, gopkgSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (g *gopkg) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("gopkg: parse error, empty document")
	}

	out := &engine.Results{}
	for _, snippet := range engine.Find(doc, gopkgSnippetXPath) {
		// The header anchor carries the name, the import path and the href.
		anchor := engine.FindOne(snippet, `.//h2/a`)
		importPath := gopkgImportPath(snippet, anchor)
		if importPath == "" {
			continue
		}

		title := gopkgTitle(snippet, anchor, importPath)
		if title == "" {
			title = importPath
		}

		link := engine.AbsURL(gopkgBase, engine.Attr(anchor, "href"))
		if !strings.HasPrefix(link, "http") {
			link = gopkgBase + "/" + importPath
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: gopkgContent(snippet),
		}
		if published := engine.FindText(snippet, gopkgInfoXPath+`//span[@data-test-id = "snippet-published"]/strong`); published != "" {
			res.PublishedDate = engine.ParseDate(published)
		}
		if meta := gopkgMeta(snippet, importPath); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(g.Info().Name, res)
	}

	return out, nil
}

// gopkgImportPath returns the import path from span.SearchSnippet-header-path
// ("(github.com/json-iterator/go)") or, when that span is gone, from the href.
func gopkgImportPath(snippet, anchor *html.Node) string {
	path := engine.FindText(snippet, `.//span[contains(@class, "SearchSnippet-header-path")]`)
	path = strings.TrimSuffix(strings.TrimPrefix(path, "("), ")")
	if path = strings.Trim(strings.TrimSpace(path), "/"); path != "" {
		return path
	}
	href := strings.TrimSpace(engine.Attr(anchor, "href"))
	href = strings.TrimSuffix(href, "/")
	if idx := strings.Index(href, "/"); idx >= 0 && !strings.HasPrefix(href, "http") {
		href = href[idx+1:]
	}
	return href
}

// gopkgTitle strips the import path the header anchor repeats after the name,
// so "json <path>(encoding/json)</path>" becomes "json".
func gopkgTitle(snippet, anchor *html.Node, importPath string) string {
	pathText := engine.FindText(snippet, `.//span[contains(@class, "SearchSnippet-header-path")]`)
	full := engine.Text(anchor)
	title := strings.Replace(full, pathText, "", 1)
	if title = strings.TrimSpace(strings.TrimSuffix(title, importPath)); title != "" {
		return title
	}
	if title = strings.TrimSpace(strings.TrimSuffix(full, "("+importPath+")")); title != "" {
		return title
	}
	return ""
}

// gopkgContent builds the snippet: the package synopsis, the import count, the
// version and the license, in that order, skipping whatever the row lacks.
func gopkgContent(snippet *html.Node) string {
	parts := make([]string, 0, 4)
	if synopsis := engine.FindText(snippet, `.//p[contains(@class, "SearchSnippet-synopsis")]`); synopsis != "" {
		parts = append(parts, synopsis)
	}
	if imported := engine.FindText(snippet, gopkgInfoXPath+`/a/strong`); imported != "" {
		parts = append(parts, "imported by "+imported+" packages")
	}
	if version := gopkgVersion(snippet); version != "" {
		parts = append(parts, version)
	}
	if license := engine.FindText(snippet, gopkgInfoXPath+`/span[@data-test-id = "snippet-license"]`); license != "" {
		parts = append(parts, license)
	}
	if len(parts) == 0 {
		// Nothing but the title: name the ecosystem instead of emitting a hit
		// with no snippet at all.
		return "Go package"
	}
	return strings.Join(parts, " · ")
}

// gopkgVersion reads the version the label row prints before "published on".
// The published date is the only strong inside a span that carries a
// data-test-id, so excluding that span leaves the version.
func gopkgVersion(snippet *html.Node) string {
	return engine.FindText(snippet, gopkgInfoXPath+`/span[not(@data-test-id)]/strong`)
}

// gopkgMeta keeps the import path and the numbers the snippet spells out.
func gopkgMeta(snippet *html.Node, importPath string) map[string]string {
	meta := map[string]string{"path": importPath}
	if version := gopkgVersion(snippet); version != "" {
		meta["version"] = version
	}
	if imported := strings.ReplaceAll(engine.FindText(snippet, gopkgInfoXPath+`/a/strong`), ",", ""); imported != "" {
		meta["imported_by"] = imported
	}
	if license := engine.FindText(snippet, gopkgInfoXPath+`/span[@data-test-id = "snippet-license"]`); license != "" {
		meta["license"] = license
	}
	return meta
}
