package impl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// archiveaudio searches the audio items of the Internet Archive: live concert
// recordings, netlabel releases, radio shows, field recordings and the 78 rpm
// collection. It is the same Solr front end the internet_archive engine uses,
// with the media type pinned to audio so the music tab does not fill up with
// texts and films:
//
//	GET /advancedsearch.php?q=(title:("jazz piano") OR creator:("jazz piano"))
//	                        AND mediatype:audio&fl[]=…&rows=20&page=1&output=json
//	{"response": {"numFound": 86, "docs": [{"identifier": "DaveHatch…",
//	   "title": "Jazz Piano Intro", "creator": "Dave Hatch", "year": 2015,
//	   "mediatype": "audio", "publicdate": "2015-12-26T18:28:46Z",
//	   "downloads": 129}]}}
//
// Why the query is fielded rather than plain: the advanced search matches the
// entire item text by default, and "jazz piano AND mediatype:audio" answered
// with 14.866 items whose titles had nothing to do with the words (a radio
// show, a tribute set, a soundscape). Restricting the terms to title and
// creator answers with 86 items that are all jazz piano recordings, which is
// the difference between a usable music engine and noise.
//
// Two payload quirks, both inherited from Solr: every field is a scalar *or* a
// list (one creator as a string, several as an array, year as a bare number),
// and the item URL is not in the answer at all — it is built from the
// identifier (archive.org/details/<identifier>).
type archiveaudio struct{ *engine.Base }

const (
	// archiveAudioSearchURL is the Solr search front end shared with the
	// internet_archive engine.
	archiveAudioSearchURL = "https://archive.org/advancedsearch.php"
	// archiveAudioItemURL renders an item page from its identifier.
	archiveAudioItemURL = "https://archive.org/details/"
	// archiveAudioRows is the page size; the API pages with page=1..N.
	archiveAudioRows = 20
	// archiveAudioMaxPage keeps the fan-out bounded; the front end is slow
	// enough that page 10 is already a stretch.
	archiveAudioMaxPage = 10
	// archiveAudioSnippetRunes is the display budget, ellipsis included.
	archiveAudioSnippetRunes = 300
	// archiveAudioQueryRunes caps the search terms: the Solr front end answers
	// 400 on very long expressions and the URL should stay short.
	archiveAudioQueryRunes = 200
	// archiveAudioTimeout outlives the 4 s default: the same front end answered
	// in 1.2 s during the live check and once needed more than 4 s for the
	// internet_archive engine.
	archiveAudioTimeout = 10 * time.Second
)

// archiveAudioFields is the fl[] list: exactly what a result shows, so the
// payload stays at ~230 bytes per hit.
var archiveAudioFields = []string{
	"identifier",
	"title",
	"creator",
	"year",
	"mediatype",
	"publicdate",
	"downloads",
}

func init() {
	engine.Register("archive_audio", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newArchiveAudioEngine(cfg), nil
	})
}

// newArchiveAudioEngine builds the engine with its default metadata; the test
// calls it directly so it asserts against the same Info the registry sees.
func newArchiveAudioEngine(cfg config.EngineConfig) *archiveaudio {
	return &archiveaudio{Base: engine.NewBase(cfg, engine.Info{
		Name:       "archive audio",
		Key:        "archive_audio",
		Shortcut:   "iaa",
		Categories: engine.JoinCategories(models.CategoryMusic),
		Paging:     true,
		MaxPage:    archiveAudioMaxPage,
		Weight:     1.0,
		Timeout:    archiveAudioTimeout,
	})}
}

// archiveAudioAnswer is the envelope. numFound is informational only: paging is
// driven by the requested page number.
type archiveAudioAnswer struct {
	Response struct {
		NumFound int                `json:"numFound"`
		Start    int                `json:"start"`
		Docs     []archiveAudioItem `json:"docs"`
	} `json:"response"`
}

// archiveAudioItem is one item.
type archiveAudioItem struct {
	Identifier string            `json:"identifier"`
	Title      archiveAudioField `json:"title"`
	Creator    archiveAudioField `json:"creator"`
	Year       archiveAudioField `json:"year"`
	MediaType  archiveAudioField `json:"mediatype"`
	PublicDate string            `json:"publicdate"`
	Downloads  int               `json:"downloads"`
}

// archiveAudioField decodes a Solr field that may be a scalar or a list. The
// catalogue is inconsistent by design: the same field is a string for one item
// and an array for the next, and year is a bare number.
type archiveAudioField []string

func (f *archiveAudioField) UnmarshalJSON(raw []byte) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		*f = nil
		return nil
	}
	if raw[0] == '[' {
		var list []string
		if err := json.Unmarshal(raw, &list); err != nil {
			return err
		}
		*f = list
		return nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		*f = []string{text}
		return nil
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err != nil {
		return err
	}
	*f = []string{number.String()}
	return nil
}

// First returns the first non-empty value.
func (f archiveAudioField) First() string {
	for _, value := range f {
		if value = engine.CleanSpace(value); value != "" {
			return value
		}
	}
	return ""
}

// Join returns the values joined with commas, capped at limit entries when
// limit is positive.
func (f archiveAudioField) Join(limit int) string {
	values := make([]string, 0, len(f))
	for _, value := range f {
		if value = engine.CleanSpace(value); value != "" {
			values = append(values, value)
		}
		if limit > 0 && len(values) == limit {
			break
		}
	}
	return strings.Join(values, ", ")
}

func (a *archiveaudio) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := a.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	query := archiveAudioQuery(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", query)
	for _, field := range archiveAudioFields {
		args.Add("fl[]", field)
	}
	args.Set("rows", strconv.Itoa(archiveAudioRows))
	args.Set("page", strconv.Itoa(page))
	args.Set("output", "json")

	req := netx.NewRequest(http.MethodGet, archiveAudioSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

// archiveAudioQuery builds the Solr expression: the user's words as a phrase
// over the title and the creator, restricted to audio items. The terms are
// reduced to letters, digits, spaces and apostrophes first, so no bracket, colon
// or quote a user types can turn the expression into a syntax error.
func archiveAudioQuery(raw string) string {
	terms := archiveAudioTerms(raw)
	if terms == "" {
		return ""
	}
	phrase := `"` + terms + `"`
	return "(title:(" + phrase + ") OR creator:(" + phrase + ")) AND mediatype:audio"
}

// archiveAudioTerms reduces the query to the words Solr can match inside a
// phrase: letters, digits and apostrophes survive, every other character
// becomes a separator, and the result is collapsed and capped. A query made of
// punctuation only leaves no terms, which is how Request knows to opt out.
func archiveAudioTerms(raw string) string {
	raw = engine.CleanSpace(raw)
	if raw == "" {
		return ""
	}

	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r):
			b.WriteRune(r)
		case r == '\'':
			// "Guns N' Roses" searches better with the apostrophe than without.
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}

	terms := engine.CleanSpace(b.String())
	if runes := []rune(terms); len(runes) > archiveAudioQueryRunes {
		terms = strings.TrimSpace(string(runes[:archiveAudioQueryRunes]))
	}
	return terms
}

func (a *archiveaudio) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer archiveAudioAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("archive audio: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, item := range answer.Response.Docs {
		identifier := engine.CleanSpace(item.Identifier)
		if identifier == "" {
			continue
		}
		title := item.Title.First()
		if title == "" {
			title = identifier
		}

		res := models.Result{
			URL:     archiveAudioItemURL + url.PathEscape(identifier),
			Title:   title,
			Content: archiveAudioClip(archiveAudioContent(item), archiveAudioSnippetRunes),
		}
		if published := engine.ParseDate(item.PublicDate); published != nil {
			res.PublishedDate = published
		}
		if meta := archiveAudioMeta(item); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(a.Info().Name, res)
	}

	return out, nil
}

// archiveAudioContent renders "Dave Hatch · audio · 2015 · 129 downloads".
func archiveAudioContent(item archiveAudioItem) string {
	parts := make([]string, 0, 4)
	if creator := item.Creator.Join(2); creator != "" {
		parts = append(parts, creator)
	}
	if media := item.MediaType.First(); media != "" {
		parts = append(parts, media)
	}
	if year := item.Year.First(); year != "" {
		parts = append(parts, year)
	}
	if item.Downloads > 0 {
		parts = append(parts, strconv.Itoa(item.Downloads)+" downloads")
	}
	if len(parts) == 0 {
		return "audio item in the Internet Archive"
	}
	return strings.Join(parts, " · ")
}

// archiveAudioMeta keeps the item's media type and numbers, which the snippet
// only abbreviates.
func archiveAudioMeta(item archiveAudioItem) map[string]string {
	meta := map[string]string{}
	if media := item.MediaType.First(); media != "" {
		meta["mediatype"] = media
	}
	if year := item.Year.First(); year != "" {
		meta["year"] = year
	}
	if creators := item.Creator.Join(3); creators != "" {
		meta["creator"] = creators
	}
	if item.Downloads > 0 {
		meta["downloads"] = strconv.Itoa(item.Downloads)
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// archiveAudioClip truncates s to at most max runes, marking the cut.
func archiveAudioClip(s string, max int) string {
	s = engine.CleanSpace(s)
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
	// The ellipsis counts against the budget, so a snippet never exceeds max runes.
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
