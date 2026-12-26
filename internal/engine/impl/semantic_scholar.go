package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// semanticScholar queries the Semantic Scholar Graph API.
//
// The endpoint is free but aggressively rate limited: without an API key a
// request is regularly answered with 429 ("Too Many Requests") before any
// query is parsed, and netx already turns that into ErrBlocked, so the engine
// is reported as blocked rather than broken. Paging is off: the API pages with
// limit/offset, and every extra request spends the same tiny quota, so one
// page of ten is what an engine is allowed to ask for.
type semanticScholar struct{ *engine.Base }

const (
	semanticScholarEndpoint = "https://api.semanticscholar.org/graph/v1/paper/search"
	// semanticScholarFields is sent verbatim as the fields parameter, so the
	// response never grows beyond what the parser reads.
	semanticScholarFields = "title,abstract,url,year,authors,venue,externalIds,citationCount"
	// semanticScholarLimit is the page size the engine asks for.
	semanticScholarLimit = 10
	// semanticScholarSnippetLen bounds the abstract part of a snippet.
	semanticScholarSnippetLen = 240
)

func init() {
	engine.Register("semantic_scholar", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &semanticScholar{Base: engine.NewBase(cfg, engine.Info{
			Name:       "semantic scholar",
			Key:        "semantic_scholar",
			Shortcut:   "ss",
			Categories: engine.JoinCategories("science", "scientific publications"),
			Paging:     false,
			Weight:     1.0,
		})}, nil
	})
}

// semanticScholarResponse is the Graph API paper search answer. The API also
// reports client errors as a 200 body with an error/message pair, so both
// fields are read.
type semanticScholarResponse struct {
	Total   int                    `json:"total"`
	Data    []semanticScholarPaper `json:"data"`
	Error   string                 `json:"error"`
	Message string                 `json:"message"`
}

// semanticScholarPaper is one hit. externalIds mixes strings and numbers
// (CorpusId is numeric), so it is decoded into a typed struct instead of a
// map[string]string.
type semanticScholarPaper struct {
	PaperID       string                  `json:"paperId"`
	Title         string                  `json:"title"`
	Abstract      string                  `json:"abstract"`
	URL           string                  `json:"url"`
	Year          int                     `json:"year"`
	Venue         string                  `json:"venue"`
	CitationCount int                     `json:"citationCount"`
	Authors       []semanticScholarAuthor `json:"authors"`
	ExternalIDs   semanticScholarIDs      `json:"externalIds"`
}

type semanticScholarAuthor struct {
	Name string `json:"name"`
}

type semanticScholarIDs struct {
	DOI      string `json:"DOI"`
	PubMed   string `json:"PubMed"`
	ArXiv    string `json:"ArXiv"`
	CorpusID int64  `json:"CorpusId"`
}

func (s *semanticScholar) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	args := url.Values{}
	args.Set("query", q.Query)
	args.Set("limit", strconv.Itoa(semanticScholarLimit))
	args.Set("fields", semanticScholarFields)

	req := netx.NewRequest(http.MethodGet, semanticScholarEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (s *semanticScholar) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api semanticScholarResponse
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("semantic_scholar: parse error: %w", err)
	}
	if reason := engine.FirstNonEmpty(api.Error, api.Message); reason != "" && len(api.Data) == 0 {
		// The API reports client errors as a 200 body with an error/message
		// pair and no papers, so an empty list plus a message is a failure.
		return nil, fmt.Errorf("semantic_scholar: %s", reason)
	}

	out := &engine.Results{}
	for _, paper := range api.Data {
		title := strings.TrimSuffix(engine.CleanSpace(engine.Unescape(paper.Title)), ".")
		link := semanticScholarPaperURL(paper)
		if title == "" || link == "" {
			continue
		}
		out.Add(s.Info().Name, models.Result{
			URL:     link,
			Title:   title,
			Content: semanticScholarSnippet(paper),
		})
	}

	return out, nil
}

// semanticScholarPaperURL prefers the page the API advertises, then the DOI
// resolver, then the paper id the service always knows.
func semanticScholarPaperURL(paper semanticScholarPaper) string {
	if u := strings.TrimSpace(paper.URL); strings.HasPrefix(u, "http") {
		return u
	}
	if doi := strings.TrimSpace(paper.ExternalIDs.DOI); strings.HasPrefix(doi, "10.") {
		return "https://doi.org/" + doi
	}
	if doi := strings.TrimSpace(paper.ExternalIDs.ArXiv); doi != "" {
		return "https://arxiv.org/abs/" + doi
	}
	if id := strings.TrimSpace(paper.PaperID); id != "" {
		return "https://www.semanticscholar.org/paper/" + id
	}
	return ""
}

// semanticScholarSnippet renders venue, year, authors and citation count as a
// metadata line followed by the abstract.
func semanticScholarSnippet(paper semanticScholarPaper) string {
	bits := make([]string, 0, 3)
	if venue := engine.CleanSpace(paper.Venue); venue != "" {
		bits = append(bits, venue)
	}
	if paper.Year > 0 {
		bits = append(bits, strconv.Itoa(paper.Year))
	}
	if authors := semanticScholarAuthorLine(paper.Authors); authors != "" {
		bits = append(bits, authors)
	}
	if paper.CitationCount > 0 {
		bits = append(bits, fmt.Sprintf("%d citations", paper.CitationCount))
	}
	if pmid := strings.TrimSpace(paper.ExternalIDs.PubMed); pmid != "" {
		bits = append(bits, "PMID "+pmid)
	}

	meta := strings.Join(bits, " · ")
	abstract := engine.CleanSpace(engine.Unescape(paper.Abstract))
	if abstract != "" {
		abstract = semanticScholarClip(abstract, semanticScholarSnippetLen)
	}

	switch {
	case meta != "" && abstract != "":
		return meta + ": " + abstract
	case meta != "":
		return meta
	default:
		return abstract
	}
}

// semanticScholarAuthorLine lists up to three authors and marks the rest.
func semanticScholarAuthorLine(authors []semanticScholarAuthor) string {
	names := make([]string, 0, 3)
	total := 0
	for _, author := range authors {
		name := engine.CleanSpace(author.Name)
		if name == "" {
			continue
		}
		total++
		if len(names) < 3 {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	line := strings.Join(names, ", ")
	if total > len(names) {
		line += " et al."
	}
	return semanticScholarClip(line, 90)
}

// semanticScholarClip cuts s to at most n runes, appending an ellipsis when it
// cut.
func semanticScholarClip(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return strings.TrimSpace(string(runes[:n])) + "…"
}
