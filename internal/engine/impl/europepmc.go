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

// europepmc searches the Europe PMC literature index through its REST API.
//
// The answer is JSON: resultList.result[] with id, source, pmid, pmcid, doi,
// title, authorString, journalTitle, pubYear, firstPublicationDate and — for
// resultType=core — an abstractText that mixes plain text with JATS/HTML
// headings ("<h4>Background</h4>", "<jats:p>"), which is stripped here.
//
// Paging is windowed on our side. The endpoint accepts "page" but ignores it:
// page=1 and page=2 return the same leading records (verified against the live
// API, which echoes no page at all), while pageSize is honoured and the
// ranking is stable across window sizes. Page N therefore asks for N windows of
// 25 records and keeps its own window, the same technique
// internal/engine/impl/pubmed.go uses.
type europepmc struct{ *engine.Base }

const (
	europepmcEndpoint = "https://www.ebi.ac.uk/europepmc/webservices/rest/search"
	// europepmcPageSize is the number of hits one page carries.
	europepmcPageSize = 25
	// europepmcMaxPage caps the window so a deep page cannot ask for a
	// thousand records.
	europepmcMaxPage = 10
	// europepmcSnippet bounds the abstract or citation line under the title.
	europepmcSnippet = 300
)

func init() {
	engine.Register("europepmc", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &europepmc{Base: engine.NewBase(cfg, engine.Info{
			Name:       "europepmc",
			Key:        "europepmc",
			Shortcut:   "epmc",
			Categories: engine.JoinCategories(models.CategoryScience),
			Paging:     true,
			MaxPage:    europepmcMaxPage,
			Weight:     1.0,
		})}, nil
	})
}

// europepmcResponse is the part of the payload the engine reads.
type europepmcResponse struct {
	HitCount   int `json:"hitCount"`
	ResultList struct {
		Result []europepmcRecord `json:"result"`
	} `json:"resultList"`
}

// europepmcRecord is one literature record. resultType=lite leaves
// AbstractText empty, but some records carry one, so the field is kept and
// becomes the snippet whenever it is there.
type europepmcRecord struct {
	ID                   string `json:"id"`
	Source               string `json:"source"`
	PMID                 string `json:"pmid"`
	PMCID                string `json:"pmcid"`
	DOI                  string `json:"doi"`
	Title                string `json:"title"`
	AuthorString         string `json:"authorString"`
	JournalTitle         string `json:"journalTitle"`
	PubYear              string `json:"pubYear"`
	PubType              string `json:"pubType"`
	AbstractText         string `json:"abstractText"`
	FirstPublicationDate string `json:"firstPublicationDate"`
	// JournalInfo replaces the flat JournalTitle on resultType=core records.
	JournalInfo struct {
		Journal struct {
			Title string `json:"title"`
		} `json:"journal"`
	} `json:"journalInfo"`
}

func (e *europepmc) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > e.Info().MaxPage {
		// Nothing behind the last page: opt out instead of refetching page one.
		return nil, nil
	}

	args := url.Values{}
	args.Set("query", text)
	args.Set("format", "json")
	args.Set("resultType", "lite")
	// page is sent for completeness but the endpoint drops it; the window is
	// built from pageSize, which it does honour.
	args.Set("page", strconv.Itoa(page))
	args.Set("pageSize", strconv.Itoa(page*europepmcPageSize))

	req := netx.NewRequest(http.MethodGet, europepmcEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (e *europepmc) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var payload europepmcResponse
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("europepmc: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, record := range europepmcWindow(payload.ResultList.Result, q) {
		title := strings.TrimSuffix(europepmcPlain(record.Title), ".")
		link := europepmcRecordURL(record)
		if title == "" || link == "" {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: europepmcContent(record),
		}
		if date := europepmcDate(record); date != nil {
			res.PublishedDate = date
		}
		res.Metadata = europepmcMeta(record)
		out.Add(e.Info().Name, res)
	}

	return out, nil
}

// europepmcWindow cuts the requested page out of the over-fetched answer.
func europepmcWindow(records []europepmcRecord, q *models.SearchQuery) []europepmcRecord {
	page := 1
	if q != nil && q.PageNo > 1 {
		page = q.PageNo
	}
	if skip := (page - 1) * europepmcPageSize; skip > 0 {
		if skip >= len(records) {
			return nil
		}
		records = records[skip:]
	}
	if len(records) > europepmcPageSize {
		records = records[:europepmcPageSize]
	}
	return records
}

// europepmcRecordURL links to the Europe PMC record page of the record's own
// source database and falls back to the DOI only when the record has no
// identifier of its own.
func europepmcRecordURL(record europepmcRecord) string {
	if pmid := strings.TrimSpace(record.PMID); pmid != "" {
		return "https://europepmc.org/article/MED/" + url.PathEscape(pmid)
	}
	if id := strings.TrimSpace(record.ID); id != "" {
		source := strings.ToUpper(strings.TrimSpace(record.Source))
		if source == "" {
			source = "MED"
		}
		return "https://europepmc.org/article/" + source + "/" + url.PathEscape(id)
	}
	if doi := strings.TrimSpace(record.DOI); strings.HasPrefix(doi, "10.") {
		return "https://doi.org/" + doi
	}
	return ""
}

// europepmcContent prefers the abstract and falls back to a citation line for
// the lite records that carry none.
func europepmcContent(record europepmcRecord) string {
	if abstract := europepmcPlain(record.AbstractText); abstract != "" {
		return europepmcClip(abstract, europepmcSnippet)
	}
	return europepmcClip(europepmcCitation(record), europepmcSnippet)
}

// europepmcCitation renders journal, year and authors as one line.
func europepmcCitation(record europepmcRecord) string {
	parts := make([]string, 0, 3)
	if journal := europepmcPlain(europepmcJournal(record)); journal != "" {
		parts = append(parts, journal)
	}
	if year := engine.CleanSpace(record.PubYear); year != "" {
		parts = append(parts, year)
	}
	if authors := strings.TrimSuffix(europepmcPlain(record.AuthorString), "."); authors != "" {
		parts = append(parts, europepmcClip(authors, 100))
	}
	return strings.Join(parts, " · ")
}

// europepmcMarkupRE matches the JATS and HTML tags Europe PMC leaves in
// abstracts ("<h4>Background</h4>", "<p>", "<jats:sup>1</jats:sup>").
var europepmcMarkupRE = regexp.MustCompile(`<[^<>]*>`)

// europepmcPlain flattens a field into plain text. Entities are decoded first so
// that escaped markup is stripped as well, then the tags go and the whitespace
// is collapsed.
func europepmcPlain(s string) string {
	if s == "" {
		return ""
	}
	return engine.CleanSpace(europepmcMarkupRE.ReplaceAllString(engine.Unescape(s), " "))
}

// europepmcJournal returns the journal name. lite records carry it flat,
// core records nest it under journalInfo.journal.title.
func europepmcJournal(record europepmcRecord) string {
	return engine.FirstNonEmpty(engine.CleanSpace(record.JournalTitle), engine.CleanSpace(record.JournalInfo.Journal.Title))
}

// europepmcDate prefers the full first publication date and falls back to the
// publication year.
func europepmcDate(record europepmcRecord) *time.Time {
	if date := engine.ParseDate(record.FirstPublicationDate); date != nil {
		return date
	}
	if year, err := strconv.Atoi(engine.CleanSpace(record.PubYear)); err == nil && year > 0 {
		date := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
		return &date
	}
	return nil
}

func europepmcMeta(record europepmcRecord) map[string]string {
	meta := map[string]string{}
	if doi := engine.CleanSpace(record.DOI); doi != "" {
		meta["doi"] = doi
	}
	if pmid := engine.CleanSpace(record.PMID); pmid != "" {
		meta["pmid"] = pmid
	}
	if journal := engine.CleanSpace(europepmcJournal(record)); journal != "" {
		meta["journal"] = journal
	}
	if year := engine.CleanSpace(record.PubYear); year != "" {
		meta["year"] = year
	}
	if typ := engine.CleanSpace(record.PubType); typ != "" {
		meta["type"] = typ
	}
	if source := strings.ToUpper(engine.CleanSpace(record.Source)); source != "" {
		meta["source"] = source
	}
	if authors := strings.TrimSuffix(engine.CleanSpace(record.AuthorString), "."); authors != "" {
		meta["author"] = europepmcClip(authors, 100)
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// europepmcClip truncates on rune boundaries so multi-byte text is never split.
func europepmcClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
