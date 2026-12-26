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

// doaj searches the Directory of Open Access Journals, an index of peer reviewed
// open access journals and the articles inside them. The public API answers
// JSON: results[] carries the article under bibjson (title, abstract, authors,
// journal, year/month, the fulltext link) and an id that addresses the record on
// doaj.org. No key is needed and nothing is scraped.
//
// The query travels as a path segment, not as a parameter, which is why the
// engine escapes it itself instead of handing it to url.Values.
type doaj struct{ *engine.Base }

const (
	// doajSearchURL is the article search endpoint; the query is appended as a
	// path segment.
	doajSearchURL = "https://doaj.org/api/search/articles/"
	// doajArticleURL builds the doaj.org record page from a hit id.
	doajArticleURL = "https://doaj.org/article/"
	// doajDOIPrefix builds a resolver link when a hit carries a DOI but no
	// fulltext link.
	doajDOIPrefix = "https://doi.org/"
	// doajPerPage is the page size the API serves; 20 is its default maximum for
	// this route.
	doajPerPage = 20
	// doajMaxPage caps paging: every further page costs a full 70 KB answer, and
	// page ten already sits far below anything a reader clicks.
	doajMaxPage = 10
	// doajSnippet caps the abstract shown under the title.
	doajSnippet = 300
)

func init() {
	engine.Register("doaj", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &doaj{Base: engine.NewBase(cfg, engine.Info{
			Name:       "doaj",
			Key:        "doaj",
			Shortcut:   "doaj",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     true,
			MaxPage:    doajMaxPage,
			Weight:     1.0,
		})}, nil
	})
}

// doajAnswer is the envelope of a search. total is informational only: paging is
// driven by the page number, nothing is counted. The other keys (next, last,
// timestamp, page, pageSize) only repeat what was asked for.
type doajAnswer struct {
	Total   int       `json:"total"`
	Results []doajHit `json:"results"`
}

// doajHit is one article: the record id (used for the doaj.org page) and its
// metadata block.
type doajHit struct {
	ID      string  `json:"id"`
	Bibjson doajBib `json:"bibjson"`
}

// doajBib is the metadata block the result shows. DOAJ returns more (subject
// codes, page ranges, ISSNs, publisher countries); decoding only what is
// displayed keeps the parser readable when the schema grows.
type doajBib struct {
	Title    string       `json:"title"`
	Abstract string       `json:"abstract"`
	Year     doajNumber   `json:"year"`
	Month    doajNumber   `json:"month"`
	Author   []doajAuthor `json:"author"`
	Journal  struct {
		Title     string `json:"title"`
		Volume    string `json:"volume"`
		Number    string `json:"number"`
		Publisher string `json:"publisher"`
	} `json:"journal"`
	Identifier []struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	} `json:"identifier"`
	Link []struct {
		URL  string `json:"url"`
		Type string `json:"type"`
	} `json:"link"`
}

// doajAuthor is one author name. Affiliations are published too and are not
// shown.
type doajAuthor struct {
	Name string `json:"name"`
}

// doajNumber decodes the year and month fields. DOAJ sends them as strings
// ("2026"), but the schema types them as numbers as well, and a type mismatch
// would fail the parse of the whole page instead of one field.
type doajNumber string

func (n *doajNumber) UnmarshalJSON(raw []byte) error {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		*n = ""
		return nil
	}
	*n = doajNumber(strings.Trim(text, `"`))
	return nil
}

func (d *doaj) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := d.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("page", strconv.Itoa(page))
	args.Set("pageSize", strconv.Itoa(doajPerPage))

	req := netx.NewRequest(http.MethodGet, doajSearchURL+doajEscape(text)+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (d *doaj) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var payload doajAnswer
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("doaj: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, hit := range payload.Results {
		title := engine.CleanSpace(engine.Unescape(hit.Bibjson.Title))
		if title == "" {
			continue
		}
		link := doajLink(hit)
		if link == "" {
			continue
		}

		content := doajClip(doajAbstract(hit.Bibjson.Abstract), doajSnippet)
		if content == "" {
			content = doajCitation(hit.Bibjson)
		}

		res := models.Result{URL: link, Title: title, Content: content}
		if date := doajDate(hit.Bibjson); date != nil {
			res.PublishedDate = date
		}
		res.Metadata = doajMeta(hit.Bibjson)
		out.Add(d.Info().Name, res)
	}

	return out, nil
}

// doajEscape percent-encodes the query for the path segment the API takes,
// escaping everything outside the RFC 3986 unreserved set. net/url deliberately
// leaves "+", "&" and "=" alone in a path, and DOAJ would read "C++" or "R&D" as
// syntax instead of text (verified against the live endpoint).
func doajEscape(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			c == '-' || c == '.' || c == '_' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&0x0f])
	}
	return b.String()
}

// doajLink prefers the fulltext link the publisher deposited, then the DOI
// resolver, then the doaj.org record page, which every hit has.
func doajLink(hit doajHit) string {
	for _, link := range hit.Bibjson.Link {
		if link.Type != "" && link.Type != "fulltext" {
			continue
		}
		if target := strings.TrimSpace(link.URL); strings.HasPrefix(target, "http") {
			return target
		}
	}
	if doi := doajDOI(hit.Bibjson); doi != "" {
		return doajDOIPrefix + doi
	}
	if id := engine.CleanSpace(hit.ID); id != "" {
		return doajArticleURL + id
	}
	return ""
}

// doajDOI returns the DOI of the article, if one was deposited.
func doajDOI(bib doajBib) string {
	for _, identifier := range bib.Identifier {
		if !strings.EqualFold(identifier.Type, "doi") {
			continue
		}
		doi := strings.TrimSpace(identifier.ID)
		doi = strings.TrimPrefix(doi, "https://doi.org/")
		doi = strings.TrimPrefix(doi, "http://dx.doi.org/")
		if doi != "" {
			return doi
		}
	}
	return ""
}

// doajAbstract flattens the abstract and drops the "Abstract" heading most
// publishers put in front of it.
func doajAbstract(raw string) string {
	text := engine.CleanSpace(engine.Unescape(raw))
	if len(text) >= len("abstract") && strings.EqualFold(text[:len("abstract")], "abstract") {
		text = strings.TrimLeft(text[len("abstract"):], " :.-—")
	}
	return text
}

// doajCitation renders "Authors · Journal · Year" for articles whose abstract
// is missing.
func doajCitation(bib doajBib) string {
	parts := make([]string, 0, 3)
	if authors := doajAuthorLine(bib); authors != "" {
		parts = append(parts, authors)
	}
	if journal := engine.CleanSpace(bib.Journal.Title); journal != "" {
		parts = append(parts, journal)
	}
	if date := doajDate(bib); date != nil {
		parts = append(parts, strconv.Itoa(date.Year()))
	}
	return strings.Join(parts, " · ")
}

func doajAuthorLine(bib doajBib) string {
	names := make([]string, 0, len(bib.Author))
	for _, author := range bib.Author {
		if name := engine.CleanSpace(author.Name); name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	if len(names) > 3 {
		return strings.Join(names[:3], ", ") + " et al."
	}
	return strings.Join(names, ", ")
}

// doajDate builds the publication date from the year and the optional month.
func doajDate(bib doajBib) *time.Time {
	year, err := strconv.Atoi(strings.TrimSpace(string(bib.Year)))
	if err != nil || year < 1000 || year > 2999 {
		return nil
	}
	month := time.January
	if parsed, err := strconv.Atoi(strings.TrimSpace(string(bib.Month))); err == nil && parsed >= 1 && parsed <= 12 {
		month = time.Month(parsed)
	}
	date := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	return &date
}

func doajMeta(bib doajBib) map[string]string {
	meta := map[string]string{}
	if doi := doajDOI(bib); doi != "" {
		meta["doi"] = doi
	}
	if journal := engine.CleanSpace(bib.Journal.Title); journal != "" {
		meta["journal"] = journal
	}
	if year := engine.CleanSpace(string(bib.Year)); year != "" {
		meta["year"] = year
	}
	if authors := doajAuthorLine(bib); authors != "" {
		meta["author"] = authors
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// doajClip truncates on rune boundaries so multi-byte text is never split.
func doajClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
