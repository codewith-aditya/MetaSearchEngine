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

// plos searches the PLOS journal collection — PLOS ONE, Biology, Medicine,
// Genetics, Computational Biology, Pathogens, Neglected Tropical Diseases,
// Global Public Health and Water — through the public Solr API behind
// journals.plos.org. It is keyless and returns full metadata, so a hit arrives
// with its journal, its author list, its DOI and its abstract.
//
// The endpoint is Solr's /search handler: q is the query, rows the window, start
// the offset, fl the field list and wt=json the format. The query is escaped for
// Solr syntax before it is sent — an unescaped ":" or "(" is a syntax error
// there, not a term — which is why the escape helper exists.
//
// A document names its article by DOI under id; doi.org is the resolver, and it
// is what keeps the URL correct for journals like PLOS Water that have their own
// page layout.
type plos struct{ *engine.Base }

const (
	// plosSearchURL is the Solr search handler of the PLOS API.
	plosSearchURL = "https://api.plos.org/search"
	// plosPerPage is the page size: ten hits is what the API serves quickly and
	// what the other science engines show.
	plosPerPage = 10
	// plosMaxPage caps paging (start=90 on the last page).
	plosMaxPage = 10
	// plosSnippetChars is the display budget of the snippet, ellipsis included.
	plosSnippetChars = 300
	// plosFields trims the answer to the fields a result shows. The default
	// response is the whole Solr document — reference lists included, which are
	// megabytes per query.
	plosFields = "id,title,journal,publication_date,author_display,abstract"
	// plosAuthorLimit is how many authors the snippet names.
	plosAuthorLimit = 3
	// plosTimeout is this engine's own budget: the Solr cluster answers in 2 s
	// idle and takes longer while it warms a shard.
	plosTimeout = 10 * time.Second
)

func init() {
	engine.Register("plos", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &plos{Base: engine.NewBase(cfg, engine.Info{
			Name:       "plos",
			Key:        "plos",
			Shortcut:   "plos",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     true,
			MaxPage:    plosMaxPage,
			Timeout:    plosTimeout,
			Weight:     1.0,
		})}, nil
	})
}

// plosAnswer is the Solr envelope. responseHeader is not decoded; response holds
// the hits and the relevance total.
type plosAnswer struct {
	Response struct {
		NumFound int       `json:"numFound"`
		Start    int       `json:"start"`
		Docs     []plosDoc `json:"docs"`
	} `json:"response"`
	Error *struct {
		Msg  string `json:"msg"`
		Code int    `json:"code"`
	} `json:"error"`
}

// plosDoc is one article. abstract is a list because Solr indexes the field as
// multi-valued; every article carries exactly one entry.
type plosDoc struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Journal         string   `json:"journal"`
	PublicationDate string   `json:"publication_date"`
	AuthorDisplay   []string `json:"author_display"`
	Abstract        []string `json:"abstract"`
}

func (p *plos) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > p.Info().MaxPage {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", plosQuery(text))
	args.Set("fl", plosFields)
	args.Set("rows", strconv.Itoa(plosPerPage))
	args.Set("start", strconv.Itoa((page-1)*plosPerPage))
	args.Set("wt", "json")

	req := netx.NewRequest(http.MethodGet, plosSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (p *plos) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer plosAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("plos: parse error: %w", err)
	}
	// A malformed query comes back as a 200 with an error document.
	if answer.Error != nil && answer.Error.Msg != "" {
		return nil, fmt.Errorf("plos: search error: %s", answer.Error.Msg)
	}

	out := &engine.Results{}
	for _, doc := range answer.Response.Docs {
		title := engine.CleanSpace(doc.Title)
		link := plosURL(doc)
		if title == "" || link == "" {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: plosContent(doc),
		}
		if published := engine.ParseDate(doc.PublicationDate); published != nil {
			res.PublishedDate = published
		}
		out.Add(p.Info().Name, res)
	}

	return out, nil
}

// plosURL resolves the article through its DOI, which id holds. The journal
// landing page would need the journal slug per article; the resolver does not.
func plosURL(doc plosDoc) string {
	doi := engine.CleanSpace(doc.ID)
	if doi == "" {
		return ""
	}
	if strings.HasPrefix(doi, "http") {
		return doi
	}
	return "https://doi.org/" + doi
}

// plosContent is the citation line — journal, first authors — followed by the
// abstract.
func plosContent(doc plosDoc) string {
	parts := make([]string, 0, 2)
	if journal := engine.CleanSpace(doc.Journal); journal != "" {
		parts = append(parts, journal)
	}
	if authors := plosAuthors(doc.AuthorDisplay); authors != "" {
		parts = append(parts, authors)
	}

	abstract := ""
	if len(doc.Abstract) > 0 {
		abstract = engine.CleanSpace(plosStripTags(doc.Abstract[0]))
	}

	switch {
	case len(parts) == 0:
		return plosClip(abstract, plosSnippetChars)
	case abstract == "":
		return plosClip(strings.Join(parts, " · "), plosSnippetChars)
	}
	return plosClip(strings.Join(parts, " · ")+" — "+abstract, plosSnippetChars)
}

// plosAuthors renders the first few names of the author list.
func plosAuthors(names []string) string {
	clean := make([]string, 0, len(names))
	for _, name := range names {
		if name = engine.CleanSpace(name); name != "" {
			clean = append(clean, name)
		}
	}
	if len(clean) == 0 {
		return ""
	}
	if len(clean) <= plosAuthorLimit {
		return strings.Join(clean, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(clean[:plosAuthorLimit], ", "), len(clean)-plosAuthorLimit)
}

// plosQuery escapes the characters Solr reads as syntax. Without it a query like
// "covid-19: a review" is parsed as a field query and fails.
func plosQuery(text string) string {
	const specials = `+-&|!(){}[]^"~*?:\/`
	var b strings.Builder
	b.Grow(len(text) + 8)
	for _, r := range text {
		if strings.ContainsRune(specials, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// plosStripTags removes the inline markup some abstracts carry (<i>, <sub>, <br
// />) so that the snippet shows text rather than tags.
func plosStripTags(s string) string {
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

// plosClip truncates on rune boundaries so multi-byte text is never split.
func plosClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
