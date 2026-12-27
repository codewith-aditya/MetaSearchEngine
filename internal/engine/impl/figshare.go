package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// figshare searches figshare, the research-output repository where papers,
// preprints, datasets, figures and code are published side by side under a DOI.
// It complements Zenodo and OSF in the science category and is keyless.
//
// The API endpoint is a POST with a JSON body: search_for carries the query,
// page_size and page the window. The answer is a bare JSON array of records —
// no envelope, no total count — so paging stops when a page comes back short.
//
// The ranking is the repository's own and is recency weighted: the API rejects
// an explicit relevance order, so a page mixes on-topic deposits with recent
// ones whose full text merely mentions the terms. That is a property of the
// index, not something the engine can sort away.
//
// Every record is a deposit, and both the title and the type name come straight
// from the uploader: titles carry the line breaks of the form field and, on some
// deposits, literal <b>/<i> markup that has to be flattened before the result is
// shown. The page URL is url_public_html; a deposit without one still resolves
// through its DOI.
type figshare struct{ *engine.Base }

const (
	// figshareSearchURL is the article search endpoint of the figshare API.
	figshareSearchURL = "https://api.figshare.com/v2/articles/search"
	// figshareSiteURL is the public site, used to derive a page for a deposit
	// that carries neither a page URL nor a DOI.
	figshareSiteURL = "https://figshare.com"
	// figsharePerPage is the page size. Search hits are one record each, but a
	// page of them is still a sizeable download because every record carries the
	// whole metadata block of its timeline and thumbnails.
	figsharePerPage = 10
	// figshareMaxPage caps paging.
	figshareMaxPage = 10
	// figshareSnippetChars is the display budget of the snippet, ellipsis
	// included.
	figshareSnippetChars = 300
	// figshareTimeout is this engine's own budget: the search index answers in
	// 2 s idle and in 10 s under load.
	figshareTimeout = 10 * time.Second
)

func init() {
	engine.Register("figshare", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &figshare{Base: engine.NewBase(cfg, engine.Info{
			Name:       "figshare",
			Key:        "figshare",
			Shortcut:   "fig",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     true,
			MaxPage:    figshareMaxPage,
			Timeout:    figshareTimeout,
			Weight:     1.0,
		})}, nil
	})
}

// figshareQuery is the request body. The endpoint ignores unknown fields and
// defaults the window, so naming search_for alone would already work; sending
// the window explicitly is what makes paging predictable.
type figshareQuery struct {
	SearchFor string `json:"search_for"`
	PageSize  int    `json:"page_size"`
	Page      int    `json:"page"`
}

// figshareRecord is one search hit. The API returns far more (thumbnails,
// timeline, private URLs); decoding what a result shows keeps the parser from
// breaking when a field is added.
type figshareRecord struct {
	ID            int64  `json:"id"`
	Title         string `json:"title"`
	DOI           string `json:"doi"`
	PublishedDate string `json:"published_date"`
	DefinedType   string `json:"defined_type_name"`
	URLPublicHTML string `json:"url_public_html"`
}

func (f *figshare) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > f.Info().MaxPage {
		return nil, nil
	}

	body, err := json.Marshal(figshareQuery{
		SearchFor: text,
		PageSize:  figsharePerPage,
		Page:      page,
	})
	if err != nil {
		return nil, fmt.Errorf("figshare: encode request: %w", err)
	}

	req := netx.NewRequest(http.MethodPost, figshareSearchURL)
	req.Body = body
	// netx only fills Content-Type for form posts, and the API rejects a JSON
	// body without it.
	req.SetHeader("Content-Type", "application/json")
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (f *figshare) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var records []figshareRecord
	if err := json.Unmarshal(resp.Body, &records); err != nil {
		return nil, fmt.Errorf("figshare: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, record := range records {
		title := figsharePlain(record.Title)
		link := figshareURL(record)
		if title == "" || link == "" {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: figshareContent(record),
		}
		if published := engine.ParseDate(record.PublishedDate); published != nil {
			res.PublishedDate = published
		}
		out.Add(f.Info().Name, res)
	}

	return out, nil
}

// figshareURL prefers the deposit page on figshare.com. A record without one
// resolves through its registered DOI, and the last resort is the article path
// the site uses for anonymous deposits.
func figshareURL(record figshareRecord) string {
	if link := engine.CleanSpace(record.URLPublicHTML); strings.HasPrefix(link, "http") {
		return link
	}
	if doi := engine.CleanSpace(record.DOI); doi != "" {
		return "https://doi.org/" + doi
	}
	if record.ID > 0 {
		return fmt.Sprintf("%s/articles/%d", figshareSiteURL, record.ID)
	}
	return ""
}

// figshareContent names the deposit type and its DOI: the search endpoint
// returns no description, and the type is what tells a dataset from a preprint
// in the result list.
func figshareContent(record figshareRecord) string {
	parts := make([]string, 0, 2)
	if kind := figsharePlain(record.DefinedType); kind != "" {
		parts = append(parts, figshareUpperFirst(kind))
	}
	if doi := engine.CleanSpace(record.DOI); doi != "" {
		parts = append(parts, "DOI "+doi)
	}
	return figshareClip(strings.Join(parts, " · "), figshareSnippetChars)
}

// figsharePlain flattens an uploader supplied string: the markup is dropped
// first (a literal "&lt;b&gt;" the author typed stays text), then the entities
// are decoded and the whitespace — including the line breaks of the deposit
// form — is collapsed.
func figsharePlain(raw string) string {
	return engine.CleanSpace(engine.Unescape(figshareStripTags(raw)))
}

// figshareStripTags removes well-formed angle-bracket markup from a string.
// Titles are short and the tags are simple (<b>, <i>, <br>), so a depth counter
// beats pulling the HTML parser in for one line of text.
func figshareStripTags(s string) string {
	if !strings.ContainsAny(s, "<>") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	depth := 0
	for _, r := range s {
		switch {
		case r == '<':
			depth++
		case r == '>':
			if depth > 0 {
				depth--
			}
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// figshareUpperFirst capitalises the leading rune of a type name ("preprint" →
// "Preprint") without touching the rest.
func figshareUpperFirst(s string) string {
	runes := []rune(s)
	if len(runes) == 0 {
		return s
	}
	if first := runes[0]; first >= 'a' && first <= 'z' {
		runes[0] = first - ('a' - 'A')
	}
	return string(runes)
}

// figshareClip truncates on rune boundaries so multi-byte text is never split.
func figshareClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
