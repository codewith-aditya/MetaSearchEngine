package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// ideas searches IDEAS/RePEc, the bibliographic index of economics: working
// papers, journal articles, books, chapters and software components, with the
// citation counts of the RePEc network. It is the one economics source a
// general metasearch engine cannot derive from Crossref or OpenAlex, and it is
// keyless.
//
// The search form posts to /cgi-bin/htsearch2. The GET endpoint named htsearch
// answers with the page chrome only — no result list — so the request has to be
// a form post, the same way the site's own search box submits it. `np` is the
// zero-based page index of the ten-hit result list, which the site paginates
// itself.
//
// The result markup is one ordered list: <ol class="list-group"> holding
// <li class="list-group-item"> per hit. Each item is a citation line (publisher,
// year), the title as a link to the abstract page, and the abstract after an
// <hr>. The site bolds every matched term, so the title and the abstract carry
// <b> elements that have to be read as text, not as markup.
type ideas struct{ *engine.Base }

const (
	// ideasSearchURL is the form target of the site's own search box.
	ideasSearchURL = "https://ideas.repec.org/cgi-bin/htsearch2"
	// ideasSiteURL resolves the relative result links.
	ideasSiteURL = "https://ideas.repec.org"
	// ideasMaxPage caps paging: the backend walks its index one page at a time,
	// so deep pages cost the site real work.
	ideasMaxPage = 10
	// ideasSnippetChars is the display budget for the abstract, ellipsis
	// included.
	ideasSnippetChars = 300
	// ideasTimeout is this engine's own budget. The search backend answers in
	// 2 s when idle and in 18 s under load, so the shared 4 s default would
	// report the engine unresponsive on a busy day.
	ideasTimeout = 12 * time.Second
)

func init() {
	engine.Register("ideas", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &ideas{Base: engine.NewBase(cfg, engine.Info{
			Name:       "ideas",
			Key:        "ideas",
			Shortcut:   "ideas",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     true,
			MaxPage:    ideasMaxPage,
			Timeout:    ideasTimeout,
			Weight:     1.0,
		})}, nil
	})
}

func (i *ideas) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > i.Info().MaxPage {
		return nil, nil
	}

	form := url.Values{}
	form.Set("q", text)
	form.Set("cmd", "Search")
	// np is zero-based: page 1 posts np=0.
	form.Set("np", strconv.Itoa(page-1))

	req := netx.NewRequest(http.MethodPost, ideasSearchURL)
	req.Form = form
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	req.SetHeader("Referer", ideasSiteURL+"/search.html")
	return req, nil
}

func (i *ideas) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("ideas: parse error, empty document")
	}

	out := &engine.Results{}
	for _, item := range engine.Find(doc, `//ol[contains(@class, "list-group")]/li[contains(@class, "list-group-item")]`) {
		link := engine.FindOne(item, `./a[@target="_blank"]`)
		if link == nil {
			link = engine.FindOne(item, "./a[1]")
		}
		if link == nil {
			continue
		}
		title := engine.Text(link)
		href := engine.AbsURL(ideasSiteURL, engine.Attr(link, "href"))
		if title == "" || !strings.HasPrefix(href, "http") {
			continue
		}

		citation := ideasCitation(item)
		res := models.Result{
			URL:     href,
			Title:   title,
			Content: ideasContent(citation, ideasAbstract(item)),
		}
		if date := ideasDate(citation); date != nil {
			res.PublishedDate = date
		}
		out.Add(i.Info().Name, res)
	}

	return out, nil
}

// ideasCitation returns the text in front of the title link — the publisher or
// author list and the year, "International monetary Fund (2003):". The site
// bolds matched terms inside it, so elements are read as text.
func ideasCitation(item *html.Node) string {
	var b strings.Builder
	for node := item.FirstChild; node != nil; node = node.NextSibling {
		switch node.Type {
		case html.TextNode:
			b.WriteString(node.Data)
		case html.ElementNode:
			if node.Data == "a" {
				return engine.CleanSpace(b.String())
			}
			b.WriteString(engine.Text(node))
		}
	}
	return engine.CleanSpace(b.String())
}

// ideasAbstract returns the text the <hr> separator introduces. Inline emphasis
// belongs to the abstract; the first block-level element after it — the <font>
// of the citation counter, the <br> before the RePEc handle, the "Save to
// MyIDEAS" <span> — ends it.
func ideasAbstract(item *html.Node) string {
	hr := engine.FindOne(item, "./hr")
	if hr == nil {
		return ""
	}

	var b strings.Builder
	for node := hr.NextSibling; node != nil; node = node.NextSibling {
		switch node.Type {
		case html.TextNode:
			b.WriteString(node.Data)
		case html.ElementNode:
			switch node.Data {
			case "b", "i", "em", "strong":
				b.WriteString(engine.Text(node))
			default:
				return engine.CleanSpace(b.String())
			}
		}
	}
	return engine.CleanSpace(b.String())
}

// ideasContent joins the citation line and the abstract. The citation keeps its
// publisher and year, which is the part of a RePEc record the title alone does
// not show.
func ideasContent(citation, abstract string) string {
	switch {
	case citation == "" && abstract == "":
		return ""
	case abstract == "":
		return ideasClip(citation, ideasSnippetChars)
	case citation == "":
		return ideasClip(abstract, ideasSnippetChars)
	}
	return ideasClip(strings.TrimSuffix(citation, ":")+" — "+abstract, ideasSnippetChars)
}

// ideasDate reads the publication year out of the citation line, which is the
// only date the result list carries ("... (2003):"). The record itself is
// dated to the first of that year, the convention DataCite and OpenAlex hits
// use here as well.
func ideasDate(citation string) *time.Time {
	open := strings.LastIndex(citation, "(")
	if open < 0 {
		return nil
	}
	offset := strings.Index(citation[open:], ")")
	if offset < 0 {
		return nil
	}
	year, err := strconv.Atoi(strings.TrimSpace(citation[open+1 : open+offset]))
	if err != nil || year < 1500 || year > 2200 {
		return nil
	}
	date := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	return &date
}

// ideasClip truncates on rune boundaries so multi-byte text is never split.
func ideasClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
