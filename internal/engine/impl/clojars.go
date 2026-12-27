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

// clojars searches Clojars, the Clojure community artifact repository, through
// its server rendered search page. One hit is one li.search-results:
//
//	<li class="search-results …"><div class="result">
//	  <div><div><a href="/clj-commons/clj-yaml">clj-commons/clj-yaml</a> 1.0.30</div></div>
//	  <br><span class="desc">YAML encoding and decoding for Clojure using SnakeYAML<br></span>
//	  <span class="details"></span>
//	</div></li>
//
// The coordinate is the result title and the version is the text node that
// follows the anchor inside the same div, so the version is read by removing the
// anchor text from its parent. The href is the artifact page, already relative
// to the host.
//
// Clojars serves Maven-format artifacts, but it is not the same index as Maven
// Central (which the maven engine covers): a Clojure library published here is
// often on Clojars only, which is why the two engines are separate.
//
// Verified live 2026-12-27: q=yaml → "Total results: 67, showing 1 - 24" (HTTP
// 200, no key), q=json → 11897 bytes of results, and ?page=2 answers the next
// 24 rows ("showing 25 - 48"), so paging is passed through.
type clojars struct{ *engine.Base }

const (
	// clojarsSearchURL is the search page.
	clojarsSearchURL = "https://clojars.org/search"
	// clojarsBase resolves the relative /<group>/<artifact> hrefs.
	clojarsBase = "https://clojars.org"
	// clojarsRowXPath selects result rows only; the class is matched on word
	// boundaries so "search-query-syntax" and the other prefixed classes stay
	// out.
	clojarsRowXPath = `//li[contains(concat(" ", normalize-space(@class), " "), " search-results ")]`
	// clojarsMaxPage caps the fan-out; the site pages 24 rows at a time.
	clojarsMaxPage = 5
	// clojarsSnippetRunes is the display budget, ellipsis included.
	clojarsSnippetRunes = 300
)

func init() {
	engine.Register("clojars", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newClojarsEngine(cfg), nil
	})
}

// newClojarsEngine builds the engine with its default metadata. The test calls
// it directly, so it asserts the same Info the registry serves.
func newClojarsEngine(cfg config.EngineConfig) *clojars {
	return &clojars{Base: engine.NewBase(cfg, engine.Info{
		Name:       "clojars",
		Key:        "clojars",
		Shortcut:   "clj",
		Categories: engine.JoinCategories("it", "repos"),
		Paging:     true,
		MaxPage:    clojarsMaxPage,
		Weight:     1.0,
	})}
}

func (c *clojars) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := c.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	if page > 1 {
		args.Set("page", strconv.Itoa(page))
	}

	req := netx.NewRequest(http.MethodGet, clojarsSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (c *clojars) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("clojars: parse error, empty document")
	}

	out := &engine.Results{}
	for _, row := range engine.Find(doc, clojarsRowXPath) {
		link := engine.FindOne(row, `.//a[1]`)
		coordinate := engine.Text(link)
		if coordinate == "" {
			continue
		}
		page := engine.AbsURL(clojarsBase, engine.Attr(link, "href"))
		if !strings.HasPrefix(page, "http") {
			continue
		}

		version := clojarsVersion(row, link, coordinate)
		res := models.Result{
			URL:      page,
			Title:    coordinate,
			Content:  clojarsClip(clojarsContent(row, version), clojarsSnippetRunes),
			Metadata: clojarsMeta(version),
		}
		out.Add(c.Info().Name, res)
	}

	return out, nil
}

// clojarsVersion reads the version that follows the anchor inside the same div:
// the div reads "<coordinate> <version>", so removing the coordinate leaves it.
func clojarsVersion(row, link *html.Node, coordinate string) string {
	parent := engine.FindOne(row, `.//a[1]/..`)
	if parent == nil {
		parent = link
	}
	rest := engine.Text(parent)
	if anchor := engine.Text(link); anchor != "" {
		rest = strings.TrimPrefix(rest, anchor)
	}
	return engine.CleanSpace(rest)
}

// clojarsContent builds the snippet: the artifact description and the version
// the search row prints next to the coordinate.
func clojarsContent(row *html.Node, version string) string {
	parts := make([]string, 0, 2)
	if description := engine.FindText(row, `.//span[@class="desc"]`); description != "" {
		parts = append(parts, description)
	}
	if version != "" {
		parts = append(parts, version)
	}
	if len(parts) == 0 {
		return "Clojars artifact"
	}
	return strings.Join(parts, " · ")
}

// clojarsMeta keeps the version, which the snippet also shows but the UI may
// want without parsing the snippet back.
func clojarsMeta(version string) map[string]string {
	meta := map[string]string{}
	if version != "" {
		meta["version"] = version
	}
	return meta
}

// clojarsClip caps a snippet at max runes, ellipsis included.
func clojarsClip(s string, max int) string {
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
