package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// ntrs searches NTRS, the NASA Technical Reports Server: technical memoranda,
// contractor reports, conference papers and datasets produced or funded by NASA.
// Most of it is not in Crossref or OpenAlex — the reports predate DOIs, and the
// ones that have one are still not indexed by the publication registries — so
// the engine gives the science category material nothing else reaches.
//
// The API is a POST with a JSON body: q carries the query, page.size the window
// and page.from the offset. The answer holds every match under results[] with
// the record metadata next to it, which is also the reason a page is a sizeable
// download: a record carries its copyright, export-control and funding blocks.
//
// A record is addressed by its numeric id: https://ntrs.nasa.gov/citations/<id>.
type ntrs struct{ *engine.Base }

const (
	// ntrsSearchURL is the citation search endpoint.
	ntrsSearchURL = "https://ntrs.nasa.gov/api/citations/search"
	// ntrsSiteURL builds the citation page from the record id.
	ntrsSiteURL = "https://ntrs.nasa.gov/citations/"
	// ntrsPerPage is the page size.
	ntrsPerPage = 10
	// ntrsMaxPage caps paging: the API pages with an offset, and deep offsets
	// are expensive for it.
	ntrsMaxPage = 5
	// ntrsSnippetChars is the display budget of the snippet, ellipsis included.
	ntrsSnippetChars = 300
	// ntrsTimeout is this engine's own budget: measured 3 s idle, 12 s while the
	// index is being rebuilt.
	ntrsTimeout = 12 * time.Second
)

func init() {
	engine.Register("ntrs", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &ntrs{Base: engine.NewBase(cfg, engine.Info{
			Name:       "ntrs",
			Key:        "ntrs",
			Shortcut:   "ntrs",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     true,
			MaxPage:    ntrsMaxPage,
			Timeout:    ntrsTimeout,
			Weight:     1.0,
		})}, nil
	})
}

// ntrsQuery is the request body: the query text and the window. The API rejects
// an empty query, so Request never sends one.
type ntrsQuery struct {
	Query string    `json:"q"`
	Page  ntrsRange `json:"page"`
}

// ntrsRange is the window object: size entries starting at from.
type ntrsRange struct {
	Size int `json:"size"`
	From int `json:"from"`
}

// ntrsAnswer is the envelope: stats holds the relevance counters, results the
// records.
type ntrsAnswer struct {
	Stats struct {
		Total int `json:"total"`
	} `json:"stats"`
	Results []ntrsRecord `json:"results"`
}

// ntrsRecord is one citation. Only the fields a result shows are decoded; the
// record carries dozens more (copyright, export control, funding numbers).
type ntrsRecord struct {
	ID               int64  `json:"id"`
	Title            string `json:"title"`
	Abstract         string `json:"abstract"`
	STIType          string `json:"stiType"`
	DistributionDate string `json:"distributionDate"`
	Created          string `json:"created"`
}

func (n *ntrs) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > n.Info().MaxPage {
		return nil, nil
	}

	body, err := json.Marshal(ntrsQuery{
		Query: text,
		Page: ntrsRange{
			Size: ntrsPerPage,
			From: (page - 1) * ntrsPerPage,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("ntrs: encode request: %w", err)
	}

	req := netx.NewRequest(http.MethodPost, ntrsSearchURL)
	req.Body = body
	// netx sets Content-Type for form posts only, and the API needs it for a
	// JSON body.
	req.SetHeader("Content-Type", "application/json")
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (n *ntrs) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer ntrsAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("ntrs: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, record := range answer.Results {
		title := engine.CleanSpace(record.Title)
		if title == "" || record.ID <= 0 {
			continue
		}

		res := models.Result{
			URL:     ntrsSiteURL + strconv.FormatInt(record.ID, 10),
			Title:   title,
			Content: ntrsContent(record),
		}
		if date := ntrsDate(record.DistributionDate); date != nil {
			res.PublishedDate = date
		} else if date := ntrsDate(record.Created); date != nil {
			res.PublishedDate = date
		}
		if kind := ntrsLabel(record.STIType); kind != "" {
			res.Metadata = map[string]string{"type": kind}
		}
		out.Add(n.Info().Name, res)
	}

	return out, nil
}

// ntrsContent is the report type followed by the abstract.
func ntrsContent(record ntrsRecord) string {
	abstract := engine.CleanSpace(record.Abstract)
	if kind := ntrsLabel(record.STIType); kind != "" {
		if abstract == "" {
			return kind
		}
		return ntrsClip(kind+" — "+abstract, ntrsSnippetChars)
	}
	return ntrsClip(abstract, ntrsSnippetChars)
}

// ntrsLabel turns the STI type code into a readable label
// ("TECHNICAL_MEMORANDUM" → "Technical Memorandum").
func ntrsLabel(raw string) string {
	raw = engine.CleanSpace(strings.ReplaceAll(raw, "_", " "))
	if raw == "" {
		return ""
	}
	words := strings.Fields(raw)
	for i, word := range words {
		runes := []rune(strings.ToLower(word))
		runes[0] = unicode.ToUpper(runes[0])
		words[i] = string(runes)
	}
	return strings.Join(words, " ")
}

// ntrsDate parses the API timestamps, which carry seven fractional digits and
// an offset ("2022-08-24T04:00:00.0000000+00:00"). engine.ParseDate stops at
// whole seconds, so RFC3339Nano is tried as well.
func ntrsDate(value string) *time.Time {
	value = engine.CleanSpace(value)
	if value == "" {
		return nil
	}
	if date := engine.ParseDate(value); date != nil {
		return date
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		utc := t.UTC()
		return &utc
	}
	return nil
}

// ntrsClip truncates on rune boundaries so multi-byte text is never split.
func ntrsClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
