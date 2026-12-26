package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// hal searches HAL, the French national open archive: journal articles,
// preprints, theses, book chapters, reports and conference papers, nearly all of
// them with a full text. It is keyless and useful for material the anglophone
// indexes miss.
//
// The endpoint is a Solr search (wt=json) answering response.docs[]. Without the
// `fl` parameter HAL returns only docid, label_s and uri_s, where label_s is a
// full citation string rather than a title, so the engine names the fields it
// wants.
type hal struct{ *engine.Base }

const (
	// halSearchURL is the Solr search endpoint of the HAL API.
	halSearchURL = "https://api.archives-ouvertes.fr/search/"
	// halRows is the page size.
	halRows = 20
	// halFields is the field list: without it the answer carries citation
	// labels instead of titles and no abstract at all.
	halFields = "docid,title_s,abstract_s,authFullName_s,producedDate_s,producedDateY_i,doiId_s,journalTitle_s,uri_s,docType_s,language_s"
	// halMaxPage caps paging.
	halMaxPage = 10
	// halSnippet caps the abstract shown under the title.
	halSnippet = 300
	// halUserAgent names the client. HAL is a public research service and
	// answers a descriptive agent, which keeps the traffic accountable.
	halUserAgent = "metasucherengine/1.0 (metasearch)"
)

func init() {
	engine.Register("hal", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &hal{Base: engine.NewBase(cfg, engine.Info{
			Name:       "hal",
			Key:        "hal",
			Shortcut:   "hal",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     true,
			MaxPage:    halMaxPage,
			Weight:     1.0,
		})}, nil
	})
}

// halAnswer is the envelope: the hit count, the offset and the page of
// documents. The facet blocks Solr can return are not used.
type halAnswer struct {
	Response struct {
		NumFound int      `json:"numFound"`
		Start    int      `json:"start"`
		Docs     []halDoc `json:"docs"`
	} `json:"response"`
}

// halDoc is one Solr document. The multi-valued `_s` fields are arrays even when
// they hold a single value, while the identifier and date fields are normally
// scalars — halText accepts both shapes, because HAL merges records and then
// returns e.g. two uri_s values for one document.
type halDoc struct {
	// DocID identifies the record inside HAL; the result links to uri_s.
	DocID        string   `json:"docid"`
	Title        []string `json:"title_s"`
	Abstract     []string `json:"abstract_s"`
	Authors      []string `json:"authFullName_s"`
	Language     []string `json:"language_s"`
	URI          halText  `json:"uri_s"`
	DOI          halText  `json:"doiId_s"`
	Journal      halText  `json:"journalTitle_s"`
	DocType      halText  `json:"docType_s"`
	ProducedDate halText  `json:"producedDate_s"`
	ProducedYear int      `json:"producedDateY_i"`
}

// halText decodes a Solr field that is a plain string in most answers and an
// array when a merged record carries several values.
type halText string

func (t *halText) UnmarshalJSON(raw []byte) error {
	text := strings.TrimSpace(string(raw))
	switch {
	case text == "" || text == "null":
		*t = ""
	case text[0] == '[':
		var list []string
		if err := json.Unmarshal(raw, &list); err != nil {
			return err
		}
		*t = halText(engine.FirstNonEmpty(list...))
	default:
		var one string
		if err := json.Unmarshal(raw, &one); err != nil {
			return err
		}
		*t = halText(one)
	}
	return nil
}

// halDocTypes renders the Solr document type codes HAL publishes.
var halDocTypes = map[string]string{
	"ART":       "Journal article",
	"COMM":      "Conference paper",
	"POSTER":    "Poster",
	"COUV":      "Book chapter",
	"OUV":       "Book",
	"DOUV":      "Book",
	"THESE":     "Thesis",
	"MEM":       "Master's thesis",
	"HDR":       "Habilitation",
	"REPORT":    "Report",
	"ETAB":      "Study",
	"NOTICE":    "Notice",
	"PRESCONF":  "Keynote",
	"LECTURE":   "Lecture",
	"IMG":       "Image",
	"VIDEO":     "Video",
	"SON":       "Audio",
	"MAP":       "Map",
	"BLOG":      "Blog post",
	"OTHER":     "Document",
	"UNDEFINED": "Document",
}

func (h *hal) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > h.Info().MaxPage {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", text)
	args.Set("rows", strconv.Itoa(halRows))
	args.Set("start", strconv.Itoa((page-1)*halRows))
	args.Set("wt", "json")
	args.Set("fl", halFields)

	req := netx.NewRequest(http.MethodGet, halSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("User-Agent", halUserAgent)
	return req, nil
}

func (h *hal) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var payload halAnswer
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("hal: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, doc := range payload.Response.Docs {
		title := halPlain(halFirst(doc.Title))
		if title == "" {
			continue
		}
		link := halURL(doc)
		if link == "" {
			continue
		}

		content := halClip(halPlain(halFirst(doc.Abstract)), halSnippet)
		if content == "" {
			content = halCitation(doc)
		}

		res := models.Result{URL: link, Title: title, Content: content}
		if date := halDate(doc); date != nil {
			res.PublishedDate = date
		}
		res.Metadata = halMeta(doc)
		out.Add(h.Info().Name, res)
	}

	return out, nil
}

// halURL prefers the HAL landing page, which carries the deposited full text,
// and falls back to the DOI for records HAL hosts only as metadata.
func halURL(doc halDoc) string {
	if link := strings.TrimSpace(string(doc.URI)); strings.HasPrefix(link, "http") {
		return link
	}
	if doi := strings.TrimSpace(string(doc.DOI)); doi != "" {
		return "https://doi.org/" + doi
	}
	return ""
}

// halMarkupRE matches the markup HAL occasionally embeds in titles and
// abstracts.
var halMarkupRE = regexp.MustCompile(`<[^<>]*>`)

// halPlain turns a markup fragment into plain text.
func halPlain(s string) string {
	if s == "" {
		return ""
	}
	return engine.CleanSpace(engine.Unescape(halMarkupRE.ReplaceAllString(s, " ")))
}

// halCitation renders "Authors · Journal (type) · Year" for records without an
// abstract.
func halCitation(doc halDoc) string {
	parts := make([]string, 0, 3)
	if authors := halAuthorLine(doc); authors != "" {
		parts = append(parts, authors)
	}
	venue := halPlain(string(doc.Journal))
	if label := halDocType(doc); label != "" {
		if venue != "" {
			venue += " (" + label + ")"
		} else {
			venue = label
		}
	}
	if venue != "" {
		parts = append(parts, venue)
	}
	if date := halDate(doc); date != nil {
		parts = append(parts, strconv.Itoa(date.Year()))
	}
	return strings.Join(parts, " · ")
}

// halDocType renders the document type code, falling back to the raw code for
// codes this engine does not know.
func halDocType(doc halDoc) string {
	code := strings.TrimSpace(string(doc.DocType))
	if code == "" {
		return ""
	}
	if label, ok := halDocTypes[code]; ok {
		return label
	}
	return code
}

func halAuthorLine(doc halDoc) string {
	names := make([]string, 0, len(doc.Authors))
	for _, author := range doc.Authors {
		if name := halPlain(author); name != "" {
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

// halDate prefers the full deposit date ("2024-07-10") and falls back to the
// production year.
func halDate(doc halDoc) *time.Time {
	if date := engine.ParseDate(string(doc.ProducedDate)); date != nil {
		return date
	}
	if doc.ProducedYear > 0 {
		date := time.Date(doc.ProducedYear, time.January, 1, 0, 0, 0, 0, time.UTC)
		return &date
	}
	return nil
}

func halMeta(doc halDoc) map[string]string {
	meta := map[string]string{}
	if doi := engine.CleanSpace(string(doc.DOI)); doi != "" {
		meta["doi"] = doi
	}
	if journal := halPlain(string(doc.Journal)); journal != "" {
		meta["journal"] = journal
	}
	if typ := halDocType(doc); typ != "" {
		meta["type"] = typ
	}
	if language := engine.CleanSpace(halFirst(doc.Language)); language != "" {
		meta["language"] = language
	}
	if doc.ProducedYear > 0 {
		meta["year"] = strconv.Itoa(doc.ProducedYear)
	}
	if authors := halAuthorLine(doc); authors != "" {
		meta["author"] = authors
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// halFirst returns the first non-blank entry of a Solr list field.
func halFirst(values []string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// halClip truncates on rune boundaries so multi-byte text is never split.
func halClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
