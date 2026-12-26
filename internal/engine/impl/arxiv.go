package impl

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// arxiv searches arXiv through its Atom API. One request answers with ten
// entries carrying title, abstract, authors and the abs/pdf links, so nothing
// is scraped from HTML.
//
// arXiv parses "all:a b" as "all:a OR all:b" (the feed title echoes the parsed
// query), which is the API's own query language; the text is passed through
// unchanged so that phrase quotes and field prefixes keep working.
//
// The API lives on export.arxiv.org, which answers plain http with a 301 to
// https; the https host is used directly to save the round trip.
type arxiv struct{ *engine.Base }

const (
	arxivEndpoint = "https://export.arxiv.org/api/query"
	arxivPerPage  = 10
	// arxivSnippet caps the abstract shown under the title.
	arxivSnippet = 400
)

func init() {
	engine.Register("arxiv", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &arxiv{Base: engine.NewBase(cfg, engine.Info{
			Name:       "arxiv",
			Key:        "arxiv",
			Shortcut:   "arx",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// arxivFeed is the subset of the Atom document the engine reads. encoding/xml
// matches on the local name, so the Atom namespace needs no prefix here.
type arxivFeed struct {
	Entries []arxivEntry `xml:"entry"`
}

type arxivEntry struct {
	ID        string        `xml:"id"`
	Title     string        `xml:"title"`
	Summary   string        `xml:"summary"`
	Published string        `xml:"published"`
	Links     []arxivLink   `xml:"link"`
	Authors   []arxivAuthor `xml:"author"`
}

type arxivLink struct {
	Href  string `xml:"href,attr"`
	Rel   string `xml:"rel,attr"`
	Type  string `xml:"type,attr"`
	Title string `xml:"title,attr"`
}

type arxivAuthor struct {
	Name string `xml:"name"`
}

func (a *arxiv) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > a.Info().MaxPage {
		return nil, nil
	}

	args := url.Values{}
	args.Set("search_query", "all:"+text)
	args.Set("start", strconv.Itoa((page-1)*arxivPerPage))
	args.Set("max_results", strconv.Itoa(arxivPerPage))
	args.Set("sortBy", "relevance")

	req := netx.NewRequest(http.MethodGet, arxivEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/atom+xml")
	return req, nil
}

func (a *arxiv) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var feed arxivFeed
	if err := xml.Unmarshal(resp.Body, &feed); err != nil {
		return nil, fmt.Errorf("arxiv: parse error: %w", err)
	}

	// A query arXiv cannot parse comes back as a feed holding one "errors"
	// entry instead of hits; the API answers 400 for it, but a cached or
	// proxied response may still be a 200, so the entry is filtered out here.
	out := &engine.Results{}
	for _, entry := range feed.Entries {
		if strings.Contains(entry.ID, "/api/errors") {
			continue
		}
		title := engine.CleanSpace(entry.Title)
		link := arxivURL(entry)
		if title == "" || link == "" {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: arxivClip(engine.CleanSpace(entry.Summary), arxivSnippet),
		}
		if names := arxivAuthors(entry); names != "" {
			res.Metadata = map[string]string{"author": names}
		}
		if published := engine.ParseDate(entry.Published); published != nil {
			res.PublishedDate = published
		}
		out.Add(a.Info().Name, res)
	}

	return out, nil
}

// arxivURL prefers the rel="alternate" link, which is the abstract page; the
// entry id points at the same page over plain http. Both are upgraded to
// https because arXiv redirects http there anyway.
func arxivURL(entry arxivEntry) string {
	for _, link := range entry.Links {
		if link.Rel == "alternate" && strings.HasPrefix(link.Href, "http") {
			return arxivHTTPS(link.Href)
		}
	}
	for _, link := range entry.Links {
		if link.Type == "text/html" && strings.HasPrefix(link.Href, "http") {
			return arxivHTTPS(link.Href)
		}
	}
	return arxivHTTPS(entry.ID)
}

func arxivHTTPS(raw string) string {
	raw = strings.TrimSpace(raw)
	if rest, ok := strings.CutPrefix(raw, "http://"); ok {
		return "https://" + rest
	}
	return raw
}

// arxivAuthors renders the author list as "First Last, First Last".
func arxivAuthors(entry arxivEntry) string {
	names := make([]string, 0, len(entry.Authors))
	for _, author := range entry.Authors {
		if name := engine.CleanSpace(author.Name); name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

// arxivClip truncates on rune boundaries so multi-byte text is never split.
func arxivClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
