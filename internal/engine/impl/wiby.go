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

// wiby is the Wiby WEB engine. Wiby indexes the small, hand-curated web —
// personal homepages, text files, gopher proxies — and answers with plain
// server rendered HTML: no JavaScript, no cookie, no captcha:
//
//	<blockquote>
//	  <a class="tlink" href="http://gopher.quux.org:70/">Gopher</a><br>
//	  <p class="url">http://gopher.quux.org:70/</p>
//	  <p> Welcome to Gopherspace! … </p>
//	</blockquote>
//
// so a hit is one blockquote that carries a.tlink, p.url repeats the target
// under the title, and the snippet is the <p> without a class. The form and
// the "Find more…" pager live outside those blockquotes, which is what makes
// //blockquote[a[@class="tlink"]] a complete row selector.
//
// Measured with curl on 2026-12-27 against https://wiby.me/?q=gopher, once
// with a Chrome user agent and once with "metasucherengine/1.0 (metasearch)":
// status 200, 6020 bytes, 12 hits, byte identical for both agents, so the
// engine needs neither impersonation nor a fixed user agent.
//
//   - the query parameter is "q" on the site root (/?q=…), not on /search;
//   - paging is "p" in pages, not an offset: the page's own "Find more…" link
//     points at /?q=gopher&p=2, and p=2 … p=30 keep answering ~12 hits each;
//   - the zero state is "That's everything I could find." inside a blockquote
//     without a.tlink, so a query without hits parses to zero results instead
//     of being mistaken for a broken engine.
//
// The corpus is tiny and deliberately so: "gopher" finds twelve on-topic
// pages, while a general query such as "mechanical keyboards" answers a dozen
// indie homepages of which roughly half are about keyboards. That is the index,
// not the parser, and it is why the engine stays at the default weight instead
// of being treated as a primary general source.
type wiby struct{ *engine.Base }

const (
	// wibyURL is the site root; "base_url" in settings overrides it.
	wibyURL = "https://wiby.me"
	// wibySnippetRunes is the display budget for a snippet, ellipsis included.
	wibySnippetRunes = 300
)

func init() {
	engine.Register("wiby", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newWibyEngine(cfg), nil
	})
}

// newWibyEngine builds the engine with its default metadata. The test calls it
// directly so it asserts the same Info the registry serves.
func newWibyEngine(cfg config.EngineConfig) *wiby {
	return &wiby{Base: engine.NewBase(cfg, engine.Info{
		Name:       "wiby",
		Key:        "wiby",
		Shortcut:   "wy",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

func (w *wiby) baseURL() string {
	return strings.TrimSuffix(w.Config().ExtraStr("base_url", wibyURL), "/")
}

func (w *wiby) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := w.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	// Page one is the bare site root; the pager only adds p= when there is a
	// next page, so p= is sent from page two on to keep the URL identical to
	// the one wiby itself links to.
	if page > 1 {
		args.Set("p", strconv.Itoa(page))
	}

	req := netx.NewRequest(http.MethodGet, w.baseURL()+"/?"+args.Encode())
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	return req, nil
}

func (w *wiby) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("wiby: parse error, empty document")
	}
	base := w.baseURL()
	out := &engine.Results{}

	for _, item := range engine.Find(doc, `//blockquote[a[@class="tlink"]]`) {
		link := engine.FindOne(item, `./a[@class="tlink"]`)
		title := engine.Text(link)
		href := strings.TrimSpace(engine.Attr(link, "href"))
		// The row repeats the target in p.url. The anchor is normally absolute
		// already; p.url is the fallback for a relative one, and the only
		// source of the address when the anchor carries no href at all.
		if !strings.HasPrefix(href, "http") {
			href = engine.FindText(item, `./p[@class="url"]`)
		}
		href = engine.AbsURL(base, href)
		if title == "" || !strings.HasPrefix(href, "http") {
			continue
		}

		out.Add(w.Info().Name, models.Result{
			URL:   href,
			Title: title,
			// p.url is the address line and p.pin is the pager; the snippet is
			// the only paragraph without a class.
			Content: wibyClip(wibyText(engine.FindOne(item, `./p[not(@class)]`)), wibySnippetRunes),
		})
	}

	return out, nil
}

// wibyText is the text of a node with <br> read as a word break. Wiby separates
// the matched excerpt from the page description with a break and no space, so
// engine.Text would glue the two words into one ("(Extender" + "An extremely
// comprehensive…" reads as "(ExtenderAn …").
func wibyText(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		switch node.Type {
		case html.TextNode:
			b.WriteString(node.Data)
			return
		case html.CommentNode:
			return
		case html.ElementNode:
			if node.Data == "br" {
				b.WriteByte(' ')
				return
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return engine.CleanSpace(b.String())
}

// wibyClip cuts a snippet to the display budget on a rune boundary. The
// ellipsis is part of the budget, so the result never exceeds max runes and
// multi-byte text is never split.
func wibyClip(s string, max int) string {
	s = strings.TrimSpace(s)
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
