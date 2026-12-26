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

// openlibrary searches Open Library, the Internet Archive's catalogue of every
// book it can identify: works, editions and authors, plus which of them can be
// read for free. The search endpoint is JSON, needs no key and answers the same
// documents its own search page renders.
//
// One hit is a documents[] entry:
//
//	{"key": "/works/OL66554W", "title": "Pride and Prejudice",
//	 "author_name": ["Jane Austen"], "first_publish_year": 1813,
//	 "edition_count": 4051, "cover_i": 14348537,
//	 "ebook_access": "public", "has_fulltext": true}
//
// `key` is the canonical work path, so the result link is openlibrary.org plus
// that path; `cover_i` addresses the cover by id and covers.openlibrary.org
// answers it at every size (S/M/L). Paging is a document offset, expressed here
// as page=N of limit=20.
type openlibrary struct{ *engine.Base }

const (
	// openlibraryEndpoint is the JSON search API.
	openlibraryEndpoint = "https://openlibrary.org/search.json"
	// openlibraryBaseURL is the site root the work paths hang off.
	openlibraryBaseURL = "https://openlibrary.org"
	// openlibraryCoverURL is the cover service; the size suffix (-S/-M/-L) and
	// the ".jpg" are appended to the cover id.
	openlibraryCoverURL = "https://covers.openlibrary.org/b/id/"
	// openlibraryPerPage is the number of documents requested per page.
	openlibraryPerPage = 20
	// openlibraryDefaultMaxPage caps the page number: with 20 hits a page the
	// first ten pages are the only ones a human reads.
	openlibraryDefaultMaxPage = 10
	// openlibrarySnippetChars is the display budget, ellipsis included.
	openlibrarySnippetChars = 300
)

func init() {
	engine.Register("openlibrary", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newOpenLibraryEngine(cfg), nil
	})
}

// newOpenLibraryEngine builds the engine with its default metadata; the test
// calls it directly so it asserts the same Info the registry serves.
func newOpenLibraryEngine(cfg config.EngineConfig) *openlibrary {
	return &openlibrary{Base: engine.NewBase(cfg, engine.Info{
		Name:       "open library",
		Key:        "openlibrary",
		Shortcut:   "ol",
		Categories: engine.JoinCategories(models.CategoryFiles, models.CategoryGeneral),
		Paging:     true,
		MaxPage:    openlibraryDefaultMaxPage,
		Weight:     1.0,
	})}
}

// openlibraryAnswer is the envelope of a search answer. numFound is
// informational: paging is driven by the page number, not by counting hits.
type openlibraryAnswer struct {
	NumFound int              `json:"numFound"`
	Start    int              `json:"start"`
	Docs     []openlibraryDoc `json:"docs"`
}

// openlibraryDoc is one hit. The API returns far more (isbn, ia, subject,
// lending_*, id_project_gutenberg, ...); decoding only what the result shows
// keeps the parser readable when new fields appear.
type openlibraryDoc struct {
	Key              string   `json:"key"`
	Title            string   `json:"title"`
	Name             string   `json:"name"`
	Author           []string `json:"author_name"`
	FirstPublishYear int      `json:"first_publish_year"`
	EditionCount     int      `json:"edition_count"`
	CoverID          int      `json:"cover_i"`
	EbookAccess      string   `json:"ebook_access"`
	HasFulltext      bool     `json:"has_fulltext"`
}

func (o *openlibrary) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := o.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("limit", strconv.Itoa(openlibraryPerPage))
	if page > 1 {
		args.Set("page", strconv.Itoa(page))
	}

	req := netx.NewRequest(http.MethodGet, openlibraryEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (o *openlibrary) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api openlibraryAnswer
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("openlibrary: parse error: %w", err)
	}
	out := &engine.Results{}

	for _, doc := range api.Docs {
		// `key` is what makes the link canonical; a doc without one cannot be
		// addressed.
		href := engine.AbsURL(openlibraryBaseURL, engine.CleanSpace(doc.Key))
		if !strings.HasPrefix(href, "http") {
			continue
		}
		title := engine.CleanSpace(engine.FirstNonEmpty(doc.Title, doc.Name))
		if title == "" {
			continue
		}

		res := models.Result{
			URL:           href,
			Title:         title,
			Content:       openlibraryContent(doc),
			PublishedDate: openlibraryDate(doc.FirstPublishYear),
			Metadata:      openlibraryMetadata(doc),
		}
		if doc.CoverID > 0 {
			res.ThumbnailSrc = openlibraryCoverURL + strconv.Itoa(doc.CoverID) + "-M.jpg"
			res.ImgSrc = openlibraryCoverURL + strconv.Itoa(doc.CoverID) + "-L.jpg"
		}
		out.Add(o.Info().Name, res)
	}

	return out, nil
}

// openlibraryContent renders "Jane Austen · first published 1813 · 4051
// editions · free to read". Only the parts the document actually carries are
// printed, and the label falls back to a constant so a snippet is never empty.
func openlibraryContent(doc openlibraryDoc) string {
	parts := make([]string, 0, 4)
	if authors := openlibraryAuthors(doc.Author); authors != "" {
		parts = append(parts, authors)
	}
	if doc.FirstPublishYear > 0 {
		parts = append(parts, fmt.Sprintf("first published %d", doc.FirstPublishYear))
	}
	if doc.EditionCount > 0 {
		parts = append(parts, fmt.Sprintf("%d editions", doc.EditionCount))
	}
	if openlibraryReadable(doc) {
		parts = append(parts, "free to read")
	}
	if len(parts) == 0 {
		return "Open Library work"
	}
	return openlibraryClip(strings.Join(parts, " · "), openlibrarySnippetChars)
}

// openlibraryAuthors joins the first few author names; a work with thirty
// credited authors would otherwise fill the whole snippet.
func openlibraryAuthors(names []string) string {
	out := make([]string, 0, len(names))
	for _, name := range names {
		if clean := engine.CleanSpace(name); clean != "" {
			out = append(out, clean)
		}
		if len(out) == 3 {
			break
		}
	}
	if len(out) == 0 {
		return ""
	}
	if len(names) > len(out) {
		return strings.Join(out, ", ") + " et al."
	}
	return strings.Join(out, ", ")
}

// openlibraryReadable reports whether the full text is readable without a
// library card. "public" is the API's word for a public scan; borrowed scans
// say "borrowable" and are not free to read in place.
func openlibraryReadable(doc openlibraryDoc) bool {
	return doc.EbookAccess == "public" || doc.HasFulltext && doc.EbookAccess == ""
}

// openlibraryMetadata keeps the structured fields the UI can show later.
func openlibraryMetadata(doc openlibraryDoc) map[string]string {
	meta := map[string]string{}
	if authors := openlibraryAuthors(doc.Author); authors != "" {
		meta["author"] = authors
	}
	if doc.FirstPublishYear > 0 {
		meta["first_publish_year"] = strconv.Itoa(doc.FirstPublishYear)
	}
	if doc.EditionCount > 0 {
		meta["editions"] = strconv.Itoa(doc.EditionCount)
	}
	if doc.EbookAccess != "" {
		meta["ebook_access"] = doc.EbookAccess
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// openlibraryDate turns the publication year into a date. The API gives a year
// only, so January 1st stands in for "sometime that year".
func openlibraryDate(year int) *time.Time {
	if year <= 0 || year > 3000 {
		return nil
	}
	date := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	return &date
}

// openlibraryClip trims s to at most max runes, marking the cut with an
// ellipsis. The ellipsis is counted, so the result never exceeds max.
func openlibraryClip(s string, max int) string {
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
