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

// core searches CORE, the aggregator of open access repositories: it holds
// full texts harvested from a few thousand institutional and subject archives,
// which is why it finds material the DOI registries only see as metadata.
//
// The v3 API answers JSON: results[] carries title, abstract, authors, DOI,
// publisher, document type and the links CORE minted (the public work page, the
// PDF, thumbnails). Keys are optional for a small anonymous quota — measured at
// ten requests, then HTTP 429 — and a configured api_key is sent as a bearer
// token, which lifts that quota.
//
// The trailing slash in the path is deliberate: without it the service answers a
// 301 to the slashed path, and the redirect counts against the same quota.
type coreEngine struct{ *engine.Base }

const (
	// coreSearchURL is the work search endpoint.
	coreSearchURL = "https://api.core.ac.uk/v3/search/works/"
	// coreWorkURL builds the public page of a work from its id, used when the
	// answer carries no display link.
	coreWorkURL = "https://core.ac.uk/works/"
	// corePerPage is the page size. The anonymous quota is per request, not per
	// record, so a page of 10 keeps the whole search inside it.
	corePerPage = 10
	// coreMaxPage caps paging.
	coreMaxPage = 10
	// coreSnippet caps the abstract shown under the title.
	coreSnippet = 300
	// coreUserAgent names the client. CORE meters anonymous traffic by address
	// and agent, so a stable descriptive identity is better than a rotating
	// browser one.
	coreUserAgent = "metasucherengine/1.0 (metasearch)"
)

func init() {
	engine.Register("core", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &coreEngine{Base: engine.NewBase(cfg, engine.Info{
			Name:       "core",
			Key:        "core",
			Shortcut:   "core",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     true,
			MaxPage:    coreMaxPage,
			Weight:     1.0,
		})}, nil
	})
}

// coreAnswer is the envelope: the total hit count plus the requested window.
type coreAnswer struct {
	TotalHits int         `json:"totalHits"`
	Limit     int         `json:"limit"`
	Offset    int         `json:"offset"`
	Results   []coreEntry `json:"results"`
}

// coreEntry is one work. CORE returns a much larger record (full text,
// references, data providers, OAI ids); only the fields the result shows are
// decoded.
type coreEntry struct {
	ID            int64        `json:"id"`
	Title         string       `json:"title"`
	Abstract      string       `json:"abstract"`
	DOI           string       `json:"doi"`
	Publisher     string       `json:"publisher"`
	DocumentType  string       `json:"documentType"`
	YearPublished int          `json:"yearPublished"`
	PublishedDate string       `json:"publishedDate"`
	DownloadURL   string       `json:"downloadUrl"`
	FieldOfStudy  string       `json:"fieldOfStudy"`
	Authors       []coreName   `json:"authors"`
	Journals      []coreName   `json:"journals"`
	Links         []coreLink   `json:"links"`
	Language      coreLanguage `json:"language"`
}

// coreName is a name/title pair: both authors[] and journals[] use it.
type coreName struct {
	Name  string `json:"name"`
	Title string `json:"title"`
}

// coreLink is one address CORE minted for the work: "display" is the public
// work page, "download" the PDF, the rest are thumbnails and a reader view.
type coreLink struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

// coreLanguage classifies the language with a code and a label.
type coreLanguage struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

func (c *coreEngine) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > c.Info().MaxPage {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", text)
	args.Set("limit", strconv.Itoa(corePerPage))
	args.Set("offset", strconv.Itoa((page-1)*corePerPage))

	req := netx.NewRequest(http.MethodGet, coreSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("User-Agent", coreUserAgent)
	// A key is optional: without one the service serves a small anonymous quota
	// and then answers 429, which the search layer reports as an error.
	if key := strings.TrimSpace(c.Config().ExtraStr("api_key", "")); key != "" {
		req.SetHeader("Authorization", "Bearer "+key)
	}
	return req, nil
}

func (c *coreEngine) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var payload coreAnswer
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("core: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, entry := range payload.Results {
		title := engine.CleanSpace(entry.Title)
		if title == "" {
			continue
		}
		link := coreURL(entry)
		if link == "" {
			continue
		}

		content := coreClip(engine.CleanSpace(entry.Abstract), coreSnippet)
		if content == "" {
			content = coreCitation(entry)
		}

		res := models.Result{URL: link, Title: title, Content: content}
		if date := coreDate(entry); date != nil {
			res.PublishedDate = date
		}
		res.Metadata = coreMeta(entry)
		out.Add(c.Info().Name, res)
	}

	return out, nil
}

// coreURL prefers the public work page, builds one from the id when the answer
// carries no display link, and falls back to the deposited PDF.
func coreURL(entry coreEntry) string {
	for _, link := range entry.Links {
		if !strings.EqualFold(strings.TrimSpace(link.Type), "display") {
			continue
		}
		if target := strings.TrimSpace(link.URL); strings.HasPrefix(target, "http") {
			return target
		}
	}
	if entry.ID > 0 {
		return coreWorkURL + strconv.FormatInt(entry.ID, 10)
	}
	if target := strings.TrimSpace(entry.DownloadURL); strings.HasPrefix(target, "http") {
		return target
	}
	return ""
}

// coreCitation renders "Authors · Journal/Publisher (type) · Year" for works
// without an abstract.
func coreCitation(entry coreEntry) string {
	parts := make([]string, 0, 3)
	if authors := coreAuthorLine(entry); authors != "" {
		parts = append(parts, authors)
	}
	venue := coreJournal(entry)
	if venue == "" {
		venue = engine.CleanSpace(entry.Publisher)
	}
	if typ := engine.CleanSpace(entry.DocumentType); typ != "" {
		if venue != "" {
			venue += " (" + typ + ")"
		} else {
			venue = typ
		}
	}
	if venue != "" {
		parts = append(parts, venue)
	}
	if date := coreDate(entry); date != nil {
		parts = append(parts, strconv.Itoa(date.Year()))
	}
	return strings.Join(parts, " · ")
}

// coreJournal returns the first journal title CORE attached to the work.
func coreJournal(entry coreEntry) string {
	for _, journal := range entry.Journals {
		if title := engine.CleanSpace(journal.Title); title != "" {
			return title
		}
	}
	return ""
}

func coreAuthorLine(entry coreEntry) string {
	names := make([]string, 0, len(entry.Authors))
	for _, author := range entry.Authors {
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

// coreDate prefers the full publication date ("2010-01-01T00:00:00+00:00") and
// falls back to the year.
func coreDate(entry coreEntry) *time.Time {
	if date := engine.ParseDate(entry.PublishedDate); date != nil {
		return date
	}
	if entry.YearPublished > 0 {
		date := time.Date(entry.YearPublished, time.January, 1, 0, 0, 0, 0, time.UTC)
		return &date
	}
	return nil
}

func coreLanguageLabel(entry coreEntry) string {
	if name := engine.CleanSpace(entry.Language.Name); name != "" {
		return name
	}
	return engine.CleanSpace(entry.Language.Code)
}

func coreMeta(entry coreEntry) map[string]string {
	meta := map[string]string{}
	if doi := engine.CleanSpace(entry.DOI); doi != "" {
		meta["doi"] = doi
	}
	if typ := engine.CleanSpace(entry.DocumentType); typ != "" {
		meta["type"] = typ
	}
	if journal := coreJournal(entry); journal != "" {
		meta["journal"] = journal
	}
	if publisher := engine.CleanSpace(entry.Publisher); publisher != "" {
		meta["publisher"] = publisher
	}
	if field := engine.CleanSpace(entry.FieldOfStudy); field != "" {
		meta["field"] = field
	}
	if language := coreLanguageLabel(entry); language != "" {
		meta["language"] = language
	}
	if entry.YearPublished > 0 {
		meta["year"] = strconv.Itoa(entry.YearPublished)
	}
	if authors := coreAuthorLine(entry); authors != "" {
		meta["author"] = authors
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// coreClip truncates on rune boundaries so multi-byte text is never split.
func coreClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
