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

// luarocks searches the LuaRocks rock server through the server rendered search
// page a browser gets. There is no search API, but one request returns every
// hit and no key is needed. A hit is one li.module_row:
//
//	<li class="module_row">
//	  <div class="main">
//	    <a href="/modules/luarocks/json4lua" class="title">JSON4Lua</a>
//	    <span class="author"> by <a href="/modules/luarocks">luarocks</a></span>
//	    <span class="downloads">... downloads:
//	      <span title="254,479" class="value">254k</span></span>
//	    <div class="module_manifests"><a class="manifest_tag">root</a></div>
//	    <span class="dates">
//	      <span title="2014-03-02T03:03:36Z" class="created">created 12y ago</span>
//	    </span>
//	  </div>
//	  <div class="summary">JSON4Lua and JSONRPC4Lua implement ...</div>
//	</li>
//
// The download counter is abbreviated in the text ("254k") and exact in the
// title attribute ("254,479"); the timestamp lives in the title attribute of
// span.created/span.updated, so the dates are read from there rather than from
// the relative "created 12y ago" label.
//
// The page also lists matching *authors* (li.user_row) in a side panel; those
// are not packages and are left out. Paging stays off: /search?page=2 answers
// 200 with the page 1 hits in the same order (verified 2026-12-27), so page 2
// is never requested.
type luarocks struct{ *engine.Base }

const (
	// luarocksBase resolves the relative module hrefs.
	luarocksBase = "https://luarocks.org"
	// luarocksSearchURL is the HTML search page.
	luarocksSearchURL = luarocksBase + "/search"
	// luarocksModulesXPath selects module cards only. The class is matched on
	// word boundaries so module_manifests/module_list_widget cannot leak in.
	luarocksModulesXPath = `//li[contains(concat(" ", normalize-space(@class), " "), " module_row ")]`
	// luarocksTitleXPath selects the rock name and its link.
	luarocksTitleXPath = `.//a[contains(concat(" ", normalize-space(@class), " "), " title ")]`
)

func init() {
	engine.Register("luarocks", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &luarocks{Base: engine.NewBase(cfg, engine.Info{
			Name:       "luarocks",
			Key:        "luarocks",
			Shortcut:   "lrc",
			Categories: engine.JoinCategories("it", "repos"),
			Paging:     false,
			MaxPage:    1,
			Weight:     1.0,
		})}, nil
	})
}

func (l *luarocks) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// Single page: page 2..N is never asked for, the engine reports no hits.
	if page := q.PageNo; page > 1 {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)

	req := netx.NewRequest(http.MethodGet, luarocksSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (l *luarocks) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("luarocks: parse error, empty document")
	}

	out := &engine.Results{}
	for _, row := range engine.Find(doc, luarocksModulesXPath) {
		name := engine.FindText(row, luarocksTitleXPath)
		if name == "" {
			continue
		}

		// href is "/modules/<author>/<rock>"; a hit without one is dropped,
		// because the rock page cannot be derived from the name alone.
		link := engine.AbsURL(luarocksBase, engine.FindAttr(row, luarocksTitleXPath+"/@href"))
		if !strings.HasPrefix(link, "http") {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   name,
			Content: luarocksContent(row),
		}
		if stamp := luarocksStamp(row); stamp != "" {
			res.PublishedDate = engine.ParseDate(stamp)
		}
		if meta := luarocksMeta(row); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(l.Info().Name, res)
	}

	return out, nil
}

// luarocksContent builds the snippet: the summary followed by the rock's author
// and the download count.
func luarocksContent(row *html.Node) string {
	parts := make([]string, 0, 3)
	if summary := engine.FindText(row, `.//div[contains(concat(" ", normalize-space(@class), " "), " summary ")]`); summary != "" {
		parts = append(parts, summary)
	}
	if author := engine.FindText(row, `.//span[contains(@class, "author")]/a`); author != "" {
		parts = append(parts, "by "+author)
	}
	if downloads := luarocksDownloads(row); downloads != "" {
		parts = append(parts, downloads)
	}
	return strings.Join(parts, " · ")
}

// luarocksDownloads reads the exact counter from the title attribute and falls
// back to the abbreviated text ("254k") when the attribute is missing.
func luarocksDownloads(row *html.Node) string {
	count := engine.FindAttr(row, `.//span[contains(@class, "downloads")]//span[contains(@class, "value")]/@title`)
	if count == "" {
		count = engine.FindText(row, `.//span[contains(@class, "downloads")]//span[contains(@class, "value")]`)
	}
	count = engine.CleanSpace(count)
	if count == "" {
		return ""
	}
	return count + " downloads"
}

// luarocksStamp returns the newest timestamp the card carries: span.updated
// when the rock was ever updated, span.created otherwise.
func luarocksStamp(row *html.Node) string {
	for _, class := range []string{"updated", "created"} {
		stamp := engine.CleanSpace(engine.FindAttr(row, `.//span[contains(@class, "dates")]//span[contains(@class, "`+class+`")]/@title`))
		if stamp != "" {
			return stamp
		}
	}
	return ""
}

// luarocksMeta keeps the author and the machine readable counter the snippet
// spells out in human form.
func luarocksMeta(row *html.Node) map[string]string {
	meta := map[string]string{}
	if author := engine.FindText(row, `.//span[contains(@class, "author")]/a`); author != "" {
		meta["author"] = author
	}
	count := strings.ReplaceAll(engine.CleanSpace(engine.FindAttr(row, `.//span[contains(@class, "downloads")]//span[contains(@class, "value")]/@title`)), ",", "")
	if count != "" {
		if _, err := strconv.ParseInt(count, 10, 64); err == nil {
			meta["downloads"] = count
		}
	}
	return meta
}
