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

// openalex queries the OpenAlex works API. The answer is JSON where every work
// carries display_name, doi, publication_year, primary_location and
// authorships[].author.display_name; the abstract only exists as an inverted
// index (word -> positions), which is reassembled into a snippet here.
//
// OpenAlex bills keyless traffic against a shared daily budget and answers a
// browser user agent with 429 "Insufficient budget" even when a non-browser
// agent still gets 200, so the engine identifies itself instead of borrowing
// netx's rotating browser identity (verified against the live endpoint).
type openalex struct{ *engine.Base }

const (
	openalexEndpoint = "https://api.openalex.org/works"
	openalexPerPage  = 10
	// openalexSnippet caps the reassembled abstract.
	openalexSnippet = 300
	// openalexWords bounds how much of the inverted index is rebuilt; the
	// snippet never needs more than a few hundred words.
	openalexWords = 600
)

func init() {
	engine.Register("openalex", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &openalex{Base: engine.NewBase(cfg, engine.Info{
			Name:       "openalex",
			Key:        "openalex",
			Shortcut:   "oa",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// openalexResponse is the subset of the payload the engine reads.
type openalexResponse struct {
	Results []openalexWork `json:"results"`
}

type openalexWork struct {
	ID              string               `json:"id"`
	DOI             string               `json:"doi"`
	Title           string               `json:"title"`
	DisplayName     string               `json:"display_name"`
	PublicationYear int                  `json:"publication_year"`
	PublicationDate string               `json:"publication_date"`
	Type            string               `json:"type"`
	PrimaryLocation *openalexLocation    `json:"primary_location"`
	Authorships     []openalexAuthorship `json:"authorships"`
	// AbstractInvertedIndex maps a word to the positions it occupies in the
	// abstract; null for works without one.
	AbstractInvertedIndex map[string][]int `json:"abstract_inverted_index"`
}

type openalexLocation struct {
	LandingPageURL string `json:"landing_page_url"`
	PDFURL         string `json:"pdf_url"`
	Source         *struct {
		DisplayName string `json:"display_name"`
	} `json:"source"`
}

type openalexAuthorship struct {
	Author struct {
		DisplayName string `json:"display_name"`
	} `json:"author"`
}

func (o *openalex) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > o.Info().MaxPage {
		return nil, nil
	}

	args := url.Values{}
	args.Set("search", text)
	args.Set("per-page", strconv.Itoa(openalexPerPage))
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, openalexEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("User-Agent", o.userAgent())
	return req, nil
}

// userAgent names the client, optionally carrying the operator's contact
// address so OpenAlex can reach out about the traffic.
func (o *openalex) userAgent() string {
	if mailto := o.Config().ExtraStr("mailto", ""); mailto != "" {
		return "metasucherengine/1.0 (mailto:" + mailto + ")"
	}
	return "metasucherengine/1.0"
}

func (o *openalex) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var payload openalexResponse
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("openalex: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, work := range payload.Results {
		title := engine.CleanSpace(engine.FirstNonEmpty(work.DisplayName, work.Title))
		link := openalexURL(work)
		if title == "" || link == "" {
			continue
		}

		content := openalexClip(openalexAbstract(work.AbstractInvertedIndex), openalexSnippet)
		if content == "" {
			content = openalexCitation(work)
		}

		res := models.Result{URL: link, Title: title, Content: content}
		if date := openalexDate(work); date != nil {
			res.PublishedDate = date
		}
		res.Metadata = openalexMeta(work)
		out.Add(o.Info().Name, res)
	}

	return out, nil
}

// openalexURL prefers the publisher landing page, then the DOI, then the
// OpenAlex record. None of them is a redirect wrapper, so nothing is unwrapped.
func openalexURL(work openalexWork) string {
	if work.PrimaryLocation != nil {
		if link := strings.TrimSpace(work.PrimaryLocation.LandingPageURL); link != "" {
			return link
		}
	}
	if doi := strings.TrimSpace(work.DOI); doi != "" {
		return doi
	}
	return strings.TrimSpace(work.ID)
}

// openalexAbstract rebuilds the abstract text from the inverted index: each
// value lists the word positions, so the words are written back into a slice
// indexed by position and then joined.
func openalexAbstract(index map[string][]int) string {
	if len(index) == 0 {
		return ""
	}
	slots := make([]string, openalexWords)
	for word, positions := range index {
		if word == "" {
			continue
		}
		for _, pos := range positions {
			if pos >= 0 && pos < len(slots) {
				slots[pos] = word
			}
		}
	}
	var b strings.Builder
	for _, word := range slots {
		if word == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(word)
	}
	return engine.CleanSpace(b.String())
}

// openalexCitation renders "Authors · Venue · Year" for works without an
// abstract.
func openalexCitation(work openalexWork) string {
	parts := make([]string, 0, 3)
	if authors := openalexAuthorLine(work); authors != "" {
		parts = append(parts, authors)
	}
	if work.PrimaryLocation != nil && work.PrimaryLocation.Source != nil {
		if venue := engine.CleanSpace(work.PrimaryLocation.Source.DisplayName); venue != "" {
			parts = append(parts, venue)
		}
	}
	if work.PublicationYear > 0 {
		parts = append(parts, strconv.Itoa(work.PublicationYear))
	}
	return strings.Join(parts, " · ")
}

func openalexAuthorLine(work openalexWork) string {
	names := make([]string, 0, len(work.Authorships))
	for _, authorship := range work.Authorships {
		if name := engine.CleanSpace(authorship.Author.DisplayName); name != "" {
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

// openalexDate prefers the full publication date ("2021-03-01") and falls back
// to the publication year.
func openalexDate(work openalexWork) *time.Time {
	if date := engine.ParseDate(work.PublicationDate); date != nil {
		return date
	}
	if work.PublicationYear > 0 {
		date := time.Date(work.PublicationYear, time.January, 1, 0, 0, 0, 0, time.UTC)
		return &date
	}
	return nil
}

func openalexMeta(work openalexWork) map[string]string {
	meta := map[string]string{}
	if doi := engine.CleanSpace(work.DOI); doi != "" {
		meta["doi"] = doi
	}
	if work.PublicationYear > 0 {
		meta["year"] = strconv.Itoa(work.PublicationYear)
	}
	if typ := engine.CleanSpace(work.Type); typ != "" {
		meta["type"] = typ
	}
	if authors := openalexAuthorLine(work); authors != "" {
		meta["author"] = authors
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// openalexClip truncates on rune boundaries so multi-byte text is never split.
func openalexClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
