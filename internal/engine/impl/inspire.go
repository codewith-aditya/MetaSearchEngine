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

// inspire searches INSPIRE-HEP, the literature database of high-energy physics:
// preprints, journal articles, theses, conference proceedings and reports, with
// the citation counts and the journal reference of each record. It is the
// physics counterpart of PubMed and keyless.
//
// The API is a GET on /api/literature: q is the query in INSPIRE's own search
// syntax, size the window, page the page number, and fields restricts the answer
// to the attributes a result shows. That last parameter matters: a full record
// carries authors with affiliations, references and fulltext links, and ten of
// them are two megabytes.
//
// A record is addressed by its DOI when it has one, otherwise by the arXiv
// identifier, and otherwise by its INSPIRE control number.
type inspire struct{ *engine.Base }

const (
	// inspireSearchURL is the literature search endpoint.
	inspireSearchURL = "https://inspirehep.net/api/literature"
	// inspireRecordURL builds the record page from the control number.
	inspireRecordURL = "https://inspirehep.net/literature/"
	// inspirePerPage is the page size.
	inspirePerPage = 10
	// inspireMaxPage caps paging.
	inspireMaxPage = 10
	// inspireFields trims the answer to what a result shows. Without it the API
	// returns full records with references and fulltext links.
	inspireFields = "titles,authors.full_name,abstracts,dois,earliest_date,publication_info,control_number,arxiv_eprints"
	// inspireSnippetChars is the display budget of the snippet, ellipsis
	// included.
	inspireSnippetChars = 300
	// inspireAuthorLimit is how many authors the snippet names.
	inspireAuthorLimit = 3
	// inspireTimeout is this engine's own budget: the API answers in 2 s idle
	// and took 7 s while a shard was rebuilding.
	inspireTimeout = 12 * time.Second
)

func init() {
	engine.Register("inspire", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &inspire{Base: engine.NewBase(cfg, engine.Info{
			Name:       "inspire",
			Key:        "inspire",
			Shortcut:   "inspire",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     true,
			MaxPage:    inspireMaxPage,
			Timeout:    inspireTimeout,
			Weight:     1.0,
		})}, nil
	})
}

// inspireAnswer is the envelope: hits.hits holds the records, hits.total the
// match count.
type inspireAnswer struct {
	Hits struct {
		Total int          `json:"total"`
		Hits  []inspireHit `json:"hits"`
	} `json:"hits"`
}

type inspireHit struct {
	Metadata inspireMetadata `json:"metadata"`
}

// inspireMetadata is the subset of a record the engine reads. Titles, abstracts,
// DOIs and publication info are arrays because a record can carry one per
// language or per source.
type inspireMetadata struct {
	ControlNumber int                 `json:"control_number"`
	Titles        []inspireTitle      `json:"titles"`
	Abstracts     []inspireAbstract   `json:"abstracts"`
	Authors       []inspireAuthor     `json:"authors"`
	DOIs          []inspireDOI        `json:"dois"`
	ArxivEprints  []inspireArxiv      `json:"arxiv_eprints"`
	Publication   []inspireJournalRef `json:"publication_info"`
	EarliestDate  string              `json:"earliest_date"`
}

type inspireTitle struct {
	Title string `json:"title"`
}

type inspireAbstract struct {
	Value string `json:"value"`
}

type inspireAuthor struct {
	FullName string `json:"full_name"`
}

type inspireDOI struct {
	Value string `json:"value"`
}

type inspireArxiv struct {
	Value string `json:"value"`
}

type inspireJournalRef struct {
	JournalTitle  string `json:"journal_title"`
	JournalVolume string `json:"journal_volume"`
	Artid         string `json:"artid"`
	Year          int    `json:"year"`
}

func (i *inspire) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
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

	args := url.Values{}
	args.Set("q", text)
	args.Set("size", strconv.Itoa(inspirePerPage))
	args.Set("page", strconv.Itoa(page))
	args.Set("fields", inspireFields)

	req := netx.NewRequest(http.MethodGet, inspireSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (i *inspire) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer inspireAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("inspire: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, hit := range answer.Hits.Hits {
		meta := hit.Metadata
		title := engine.CleanSpace(inspireTitleOf(meta))
		link := inspireURL(meta)
		if title == "" || link == "" {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: inspireContent(meta),
		}
		if published := engine.ParseDate(meta.EarliestDate); published != nil {
			res.PublishedDate = published
		}
		if doi := inspireDOIOf(meta); doi != "" {
			res.Metadata = map[string]string{"doi": doi}
		}
		out.Add(i.Info().Name, res)
	}

	return out, nil
}

// inspireTitleOf returns the first title of the record.
func inspireTitleOf(meta inspireMetadata) string {
	for _, title := range meta.Titles {
		if title.Title != "" {
			return title.Title
		}
	}
	return ""
}

// inspireDOIOf returns the first DOI of the record.
func inspireDOIOf(meta inspireMetadata) string {
	for _, doi := range meta.DOIs {
		if value := engine.CleanSpace(doi.Value); value != "" {
			return value
		}
	}
	return ""
}

// inspireURL prefers the DOI resolver, then the arXiv abstract page, and falls
// back to the INSPIRE record, which every record has.
func inspireURL(meta inspireMetadata) string {
	if doi := inspireDOIOf(meta); doi != "" {
		return "https://doi.org/" + doi
	}
	for _, eprint := range meta.ArxivEprints {
		if value := engine.CleanSpace(eprint.Value); value != "" {
			return "https://arxiv.org/abs/" + value
		}
	}
	if meta.ControlNumber > 0 {
		return inspireRecordURL + strconv.Itoa(meta.ControlNumber)
	}
	return ""
}

// inspireContent is the author list and the journal reference followed by the
// abstract.
func inspireContent(meta inspireMetadata) string {
	parts := make([]string, 0, 3)
	if authors := inspireAuthors(meta.Authors); authors != "" {
		parts = append(parts, authors)
	}
	if reference := inspireReference(meta.Publication); reference != "" {
		parts = append(parts, reference)
	}

	abstract := ""
	if len(meta.Abstracts) > 0 {
		abstract = engine.CleanSpace(meta.Abstracts[0].Value)
	}

	switch {
	case len(parts) == 0:
		return inspireClip(abstract, inspireSnippetChars)
	case abstract == "":
		return inspireClip(strings.Join(parts, " · "), inspireSnippetChars)
	}
	return inspireClip(strings.Join(parts, " · ")+" — "+abstract, inspireSnippetChars)
}

// inspireAuthors renders the first few names of the author list.
func inspireAuthors(authors []inspireAuthor) string {
	names := make([]string, 0, len(authors))
	for _, author := range authors {
		if name := engine.CleanSpace(author.FullName); name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	if len(names) <= inspireAuthorLimit {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:inspireAuthorLimit], ", "), len(names)-inspireAuthorLimit)
}

// inspireReference renders the journal reference of the first publication info
// entry: "Eur.Phys.J.C 86 (2026) 457". A preprint without one shows nothing.
func inspireReference(refs []inspireJournalRef) string {
	for _, ref := range refs {
		journal := engine.CleanSpace(ref.JournalTitle)
		if journal == "" {
			continue
		}
		parts := []string{journal}
		if volume := engine.CleanSpace(ref.JournalVolume); volume != "" {
			parts[0] = journal + " " + volume
		}
		if ref.Year > 0 {
			parts = append(parts, fmt.Sprintf("(%d)", ref.Year))
		}
		if artid := engine.CleanSpace(ref.Artid); artid != "" {
			parts = append(parts, artid)
		}
		return strings.Join(parts, " ")
	}
	return ""
}

// inspireClip truncates on rune boundaries so multi-byte text is never split.
func inspireClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
