package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// pubmed searches biomedical literature through the Europe PMC REST API.
//
// Europe PMC is used instead of the NCBI E-utilities on purpose: E-utilities
// needs esearch followed by esummary before it yields a single title, while
// this endpoint returns title, authors, journal, year, DOI and (for
// resultType=core) the abstract in one JSON answer, so the engine keeps its
// one-request budget.
//
// Paging is windowed on our side. The endpoint honours pageSize but ignores
// page and offset (page=1/2/3 and offset=10 all return the same leading
// records, and POST is a 405); its only real deep-paging mechanism is
// cursorMark, a token chained from the previous response, which an engine
// cannot have because it gets exactly one request per query. Ranking is stable
// across pageSize, so page N asks for N*pageSize records and keeps its own
// window of ten.
type pubmed struct{ *engine.Base }

const (
	pubmedEndpoint = "https://www.ebi.ac.uk/europepmc/webservices/rest/search"
	// pubmedPageSize is the number of hits one page carries.
	pubmedPageSize = 10
	// pubmedMaxPage caps the window so a deep page cannot ask for a
	// thousand records.
	pubmedMaxPage = 10
	// pubmedSnippetLen bounds the abstract part of a snippet.
	pubmedSnippetLen = 240
)

func init() {
	engine.Register("pubmed", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &pubmed{Base: engine.NewBase(cfg, engine.Info{
			Name:       "pubmed",
			Key:        "pubmed",
			Shortcut:   "pm",
			Categories: engine.JoinCategories("science"),
			Paging:     true,
			MaxPage:    pubmedMaxPage,
			Weight:     1.0,
		})}, nil
	})
}

// pubmedResponse is the part of the Europe PMC answer the engine reads.
type pubmedResponse struct {
	HitCount   int `json:"hitCount"`
	ResultList struct {
		Result []pubmedRecord `json:"result"`
	} `json:"resultList"`
}

// pubmedRecord is one literature record. resultType=lite does not fill
// AbstractText; the field is kept so a core response still yields a snippet.
type pubmedRecord struct {
	ID                   string `json:"id"`
	Source               string `json:"source"`
	PMID                 string `json:"pmid"`
	DOI                  string `json:"doi"`
	Title                string `json:"title"`
	AuthorString         string `json:"authorString"`
	JournalTitle         string `json:"journalTitle"`
	PubYear              string `json:"pubYear"`
	AbstractText         string `json:"abstractText"`
	FirstPublicationDate string `json:"firstPublicationDate"`
}

func (p *pubmed) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := p.Info().MaxPage; max > 0 && page > max {
		// Nothing beyond the last page: opt out instead of refetching page one.
		return nil, nil
	}

	args := url.Values{}
	args.Set("query", q.Query)
	args.Set("format", "json")
	args.Set("resultType", "lite")
	args.Set("pageSize", fmt.Sprint(page*pubmedPageSize))

	req := netx.NewRequest(http.MethodGet, pubmedEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (p *pubmed) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api pubmedResponse
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("pubmed: parse error: %w", err)
	}

	records := api.ResultList.Result
	if skip := (pubmedPageNo(q) - 1) * pubmedPageSize; skip > 0 {
		if skip >= len(records) {
			records = nil
		} else {
			records = records[skip:]
		}
	}
	if len(records) > pubmedPageSize {
		records = records[:pubmedPageSize]
	}

	out := &engine.Results{}
	for _, rec := range records {
		title := strings.TrimSuffix(engine.CleanSpace(engine.Unescape(rec.Title)), ".")
		link := pubmedRecordURL(rec)
		if title == "" || link == "" {
			continue
		}
		res := models.Result{
			URL:     link,
			Title:   title,
			Content: pubmedSnippet(rec),
		}
		if date := engine.ParseDate(rec.FirstPublicationDate); date != nil {
			res.PublishedDate = date
		}
		out.Add(p.Info().Name, res)
	}

	return out, nil
}

// pubmedPageNo normalises the requested page.
func pubmedPageNo(q *models.SearchQuery) int {
	if q == nil || q.PageNo < 1 {
		return 1
	}
	return q.PageNo
}

// pubmedRecordURL prefers the Europe PMC record page for the record's own
// database, and falls back to the DOI resolver only when the record has no
// landing page at all.
func pubmedRecordURL(rec pubmedRecord) string {
	if pmid := strings.TrimSpace(rec.PMID); pmid != "" {
		return "https://europepmc.org/article/MED/" + url.PathEscape(pmid)
	}
	source := strings.ToUpper(strings.TrimSpace(rec.Source))
	if id := strings.TrimSpace(rec.ID); source != "" && id != "" {
		return "https://europepmc.org/article/" + source + "/" + url.PathEscape(id)
	}
	if doi := strings.TrimSpace(rec.DOI); strings.HasPrefix(doi, "10.") {
		return "https://doi.org/" + doi
	}
	return ""
}

// pubmedSnippet starts with the source database, as asked for the science
// engines, then the citation line and a short abstract when the response
// carries one.
func pubmedSnippet(rec pubmedRecord) string {
	parts := make([]string, 0, 3)
	if db := pubmedDatabase(rec.Source); db != "" {
		parts = append(parts, db)
	}
	if cite := pubmedCitation(rec); cite != "" {
		parts = append(parts, cite)
	}
	if abs := engine.CleanSpace(engine.Unescape(rec.AbstractText)); abs != "" {
		parts = append(parts, pubmedClip(abs, pubmedSnippetLen))
	}
	return strings.Join(parts, " · ")
}

// pubmedDatabase maps the Europe PMC source code to a readable database name.
func pubmedDatabase(source string) string {
	switch strings.ToUpper(strings.TrimSpace(source)) {
	case "MED":
		return "PubMed"
	case "PMC":
		return "PubMed Central"
	case "PPR":
		return "Europe PMC preprints"
	case "PAT":
		return "Patent abstracts"
	case "AGR":
		return "AGRICOLA"
	case "CBA":
		return "Chinese Biological Abstracts"
	case "CTX", "XRX":
		return "Grey literature"
	case "":
		return ""
	default:
		return strings.ToUpper(strings.TrimSpace(source))
	}
}

// pubmedCitation renders journal, year and authors as one line.
func pubmedCitation(rec pubmedRecord) string {
	bits := make([]string, 0, 3)
	if journal := engine.CleanSpace(rec.JournalTitle); journal != "" {
		bits = append(bits, journal)
	}
	if year := engine.CleanSpace(rec.PubYear); year != "" {
		bits = append(bits, year)
	}
	if authors := strings.TrimSuffix(engine.CleanSpace(rec.AuthorString), "."); authors != "" {
		bits = append(bits, pubmedClip(authors, 80))
	}
	return strings.Join(bits, " · ")
}

// pubmedClip cuts s to at most n runes, appending an ellipsis when it cut.
func pubmedClip(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return strings.TrimSpace(string(runes[:n])) + "…"
}
