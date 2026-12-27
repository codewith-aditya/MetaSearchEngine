package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// dryad searches Dryad, the curated repository for the data behind published
// papers. Every dataset has a DOI, an author list and a publication date, and it
// is associated with the article it supports — which is what makes it useful
// next to the publication indexes: the paper is in Crossref, the data under it
// is here.
//
// The API is a keyless GET: q is the query, per_page the window, page the page
// number. The answer is HAL-flavoured JSON: _embedded holds the datasets under
// the "stash:datasets" relation, total the match count.
//
// A dataset is addressed by its DOI: identifier reads "doi:10.5061/dryad...",
// which is resolved through doi.org. The abstract is HTML (<p> paragraphs, the
// occasional <b>), so the tags are flattened before the snippet is built.
type dryad struct{ *engine.Base }

const (
	// dryadSearchURL is the dataset search endpoint.
	dryadSearchURL = "https://datadryad.org/api/v2/search"
	// dryadPerPage is the page size. A record carries its whole abstract and its
	// author list with affiliations, so ten records are already ~100 kB.
	dryadPerPage = 10
	// dryadMaxPage caps paging.
	dryadMaxPage = 10
	// dryadSnippetChars is the display budget of the snippet, ellipsis included.
	dryadSnippetChars = 300
	// dryadAuthorLimit is how many authors the snippet names.
	dryadAuthorLimit = 3
	// dryadTimeout is this engine's own budget: the API answers in 4 s idle and
	// took 11 s for a query that matched a large corpus.
	dryadTimeout = 15 * time.Second
)

func init() {
	engine.Register("dryad", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &dryad{Base: engine.NewBase(cfg, engine.Info{
			Name:       "dryad",
			Key:        "dryad",
			Shortcut:   "dryad",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     true,
			MaxPage:    dryadMaxPage,
			Timeout:    dryadTimeout,
			Weight:     1.0,
		})}, nil
	})
}

// dryadAnswer is the HAL document: _embedded holds the result relation, total
// the number of matches.
type dryadAnswer struct {
	Total    int `json:"total"`
	Count    int `json:"count"`
	Embedded struct {
		Datasets []dryadDataset `json:"stash:datasets"`
	} `json:"_embedded"`
}

// dryadDataset is one dataset. The record also carries curation status, licence,
// storage size and download metrics; decoding what a result shows keeps the
// parser from breaking when one of those changes shape.
type dryadDataset struct {
	ID              int64         `json:"id"`
	Identifier      string        `json:"identifier"`
	Title           string        `json:"title"`
	Abstract        string        `json:"abstract"`
	Authors         []dryadAuthor `json:"authors"`
	PublicationDate string        `json:"publicationDate"`
}

type dryadAuthor struct {
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
}

func (d *dryad) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > d.Info().MaxPage {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", text)
	args.Set("per_page", strconv.Itoa(dryadPerPage))
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, dryadSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (d *dryad) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer dryadAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("dryad: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, dataset := range answer.Embedded.Datasets {
		title := engine.CleanSpace(dataset.Title)
		link := dryadURL(dataset)
		if title == "" || link == "" {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: dryadContent(dataset),
		}
		if published := engine.ParseDate(dataset.PublicationDate); published != nil {
			res.PublishedDate = published
		}
		if doi := dryadDOI(dataset); doi != "" {
			res.Metadata = map[string]string{"doi": doi}
		}
		out.Add(d.Info().Name, res)
	}

	return out, nil
}

// dryadDOI strips the "doi:" prefix the API puts in front of the identifier.
func dryadDOI(dataset dryadDataset) string {
	identifier := engine.CleanSpace(dataset.Identifier)
	return strings.TrimSpace(strings.TrimPrefix(identifier, "doi:"))
}

// dryadURL resolves the dataset through doi.org. The identifier is the only
// stable address a search hit carries — the numeric id is internal — so a record
// without one is dropped rather than pointed at a page that may not exist.
func dryadURL(dataset dryadDataset) string {
	doi := dryadDOI(dataset)
	if doi == "" {
		return ""
	}
	return "https://doi.org/" + doi
}

// dryadContent is the author list followed by the abstract, both flattened: the
// abstract arrives as HTML and the names as two fields.
func dryadContent(dataset dryadDataset) string {
	abstract := engine.CleanSpace(dryadStripTags(dataset.Abstract))
	authors := dryadAuthors(dataset.Authors)

	switch {
	case authors == "" && abstract == "":
		return ""
	case abstract == "":
		return dryadClip(authors, dryadSnippetChars)
	case authors == "":
		return dryadClip(abstract, dryadSnippetChars)
	}
	return dryadClip(authors+" — "+abstract, dryadSnippetChars)
}

// dryadAuthors renders the first few names of the author list.
func dryadAuthors(authors []dryadAuthor) string {
	names := make([]string, 0, len(authors))
	for _, author := range authors {
		name := engine.CleanSpace(strings.TrimSpace(author.FirstName + " " + author.LastName))
		if name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	if len(names) <= dryadAuthorLimit {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:dryadAuthorLimit], ", "), len(names)-dryadAuthorLimit)
}

// dryadStripTags removes the paragraph and emphasis markup of the abstract so
// the snippet shows text rather than tags.
func dryadStripTags(s string) string {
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

// dryadClip truncates on rune boundaries so multi-byte text is never split.
func dryadClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
