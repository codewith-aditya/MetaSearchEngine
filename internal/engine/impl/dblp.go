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

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// dblp searches the DBLP computer science bibliography through its publication
// API.
//
// The answer is JSON under result.hits.hit[].info, where info carries title,
// url (the dblp.org record page), year, venue, type, doi and authors. Three
// shapes need care because the API was designed for XML first:
//
//   - authors is an object ({"author": {"@pid": ..., "text": ...}}) that turns
//     into an array only when a record has more than one author;
//   - venue and type are strings that become arrays for cross-listed records;
//   - a single hit collapses the hit array into the bare object, exactly like
//     the author list does.
//
// DBLP publishes no abstract, so the snippet is a citation line built from the
// authors, the venue and the year.
//
// Note for operators: dblp.org currently fronts the whole site, API included,
// with an Anubis proof-of-work gate that a non-JavaScript client cannot solve.
// A browser user agent receives HTTP 202 and an HTML challenge, so the engine
// reports that explicitly instead of failing with a JSON syntax error. The
// parser below is written against the documented schema and is exercised by
// testdata/dblp.json; live access was not possible from the development host.
type dblp struct{ *engine.Base }

const (
	dblpEndpoint = "https://dblp.org/search/publ/api"
	// dblpHitsPerPage is the page size the engine asks DBLP for.
	dblpHitsPerPage = 30
	// dblpMaxPage caps deep paging; DBLP's own result window ends at 1000 hits.
	dblpMaxPage = 10
	// dblpSnippet caps the citation line under the title.
	dblpSnippet = 300
)

func init() {
	engine.Register("dblp", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &dblp{Base: engine.NewBase(cfg, engine.Info{
			Name:       "dblp",
			Key:        "dblp",
			Shortcut:   "dblp",
			Categories: engine.JoinCategories(models.CategoryScience),
			Paging:     true,
			MaxPage:    dblpMaxPage,
			Weight:     1.0,
		})}, nil
	})
}

// dblpResponse is the part of the payload the engine reads. JSON attributes
// keep their "@" prefix, because DBLP serialises the XML attributes verbatim.
type dblpResponse struct {
	Result struct {
		Hits struct {
			Hit dblpHitSet `json:"hit"`
		} `json:"hits"`
	} `json:"result"`
}

// dblpInfo is one publication record.
type dblpInfo struct {
	Title   string        `json:"title"`
	URL     string        `json:"url"`
	EE      dblpStrings   `json:"ee"`
	Year    string        `json:"year"`
	Venue   dblpStrings   `json:"venue"`
	Type    dblpStrings   `json:"type"`
	DOI     string        `json:"doi"`
	Key     string        `json:"key"`
	Authors dblpAuthorSet `json:"authors"`
}

// dblpHit is one search hit; info is the record itself.
type dblpHit struct {
	Score string   `json:"@score"`
	ID    string   `json:"@id"`
	Info  dblpInfo `json:"info"`
}

// dblpHitSet decodes the hit field, which is an array of hits or, when DBLP
// found exactly one publication, that hit on its own.
type dblpHitSet []dblpHit

func (h *dblpHitSet) UnmarshalJSON(data []byte) error {
	elements, err := dblpElements(data)
	if err != nil {
		return err
	}
	hits := make(dblpHitSet, 0, len(elements))
	for _, raw := range elements {
		var hit dblpHit
		if err := json.Unmarshal(raw, &hit); err != nil {
			return err
		}
		hits = append(hits, hit)
	}
	*h = hits
	return nil
}

// dblpAuthorSet mirrors the wrapping object DBLP uses for the author list.
type dblpAuthorSet struct {
	Author dblpAuthors `json:"author"`
}

// dblpAuthor is one author: the display name in text, the DBLP person
// identifier in "@pid".
type dblpAuthor struct {
	PID  string `json:"@pid"`
	Text string `json:"text"`
}

// dblpAuthors decodes the author list, which arrives as an array of objects or,
// for a single author publication, as one bare object. A bare string is
// accepted too, because the XML lineage still allows <author>Turing</author>.
type dblpAuthors []dblpAuthor

func (a *dblpAuthors) UnmarshalJSON(data []byte) error {
	elements, err := dblpElements(data)
	if err != nil {
		return err
	}
	authors := make(dblpAuthors, 0, len(elements))
	for _, raw := range elements {
		var name string
		if err := json.Unmarshal(raw, &name); err == nil {
			if name = engine.CleanSpace(name); name != "" {
				authors = append(authors, dblpAuthor{Text: name})
			}
			continue
		}
		var author dblpAuthor
		if err := json.Unmarshal(raw, &author); err != nil {
			return err
		}
		if engine.CleanSpace(author.Text) != "" {
			authors = append(authors, author)
		}
	}
	*a = authors
	return nil
}

// dblpStrings decodes a text field that DBLP may emit as a string or as an
// array of strings (a cross-listed venue, a record filed under several types).
type dblpStrings []string

func (s *dblpStrings) UnmarshalJSON(data []byte) error {
	elements, err := dblpElements(data)
	if err != nil {
		return err
	}
	values := make(dblpStrings, 0, len(elements))
	for _, raw := range elements {
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			var named struct {
				Text string `json:"text"`
			}
			if err := json.Unmarshal(raw, &named); err != nil {
				return err
			}
			value = named.Text
		}
		if value = engine.CleanSpace(value); value != "" {
			values = append(values, value)
		}
	}
	*s = values
	return nil
}

// First returns the first non-empty value.
func (s dblpStrings) First() string {
	for _, value := range s {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// dblpElements splits a field that DBLP serialises either as an array or, when
// it holds a single value, as that value on its own.
func dblpElements(data []byte) ([]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if trimmed[0] != '[' {
		return []json.RawMessage{json.RawMessage(trimmed)}, nil
	}
	var elements []json.RawMessage
	if err := json.Unmarshal(trimmed, &elements); err != nil {
		return nil, err
	}
	return elements, nil
}

func (d *dblp) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > d.Info().MaxPage {
		// Nothing behind the last page: opt out instead of refetching page one.
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", text)
	args.Set("format", "json")
	args.Set("h", strconv.Itoa(dblpHitsPerPage))
	// f is the offset into the hit list, so page N starts at (N-1)*h.
	args.Set("f", strconv.Itoa((page-1)*dblpHitsPerPage))

	req := netx.NewRequest(http.MethodGet, dblpEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (d *dblp) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	if resp == nil {
		return nil, fmt.Errorf("dblp: empty response")
	}
	if dblpChallenge(resp) {
		// The wording matters: search.classify reports a failure it cannot
		// place as "unexpected crash", but an anti-bot sweep is the CAPTCHA
		// case, so the message names it.
		return nil, fmt.Errorf("dblp: blocked by an anti-bot challenge (CAPTCHA style proof-of-work, HTTP %d)", resp.StatusCode)
	}

	var payload dblpResponse
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("dblp: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, hit := range payload.Result.Hits.Hit {
		info := hit.Info
		title := strings.TrimSuffix(engine.CleanSpace(engine.Unescape(info.Title)), ".")
		link := dblpRecordURL(info)
		if title == "" || link == "" {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: dblpClip(dblpCitation(info), dblpSnippet),
		}
		if date := dblpDate(info.Year); date != nil {
			res.PublishedDate = date
		}
		res.Metadata = dblpMeta(info)
		out.Add(d.Info().Name, res)
	}

	return out, nil
}

// dblpChallenge reports whether the answer is DBLP's bot gate rather than the
// API payload. The gate is an HTML page served with HTTP 202, a success code
// netx cannot object to, so the parser has to recognise it by hand.
func dblpChallenge(resp *netx.Response) bool {
	body := bytes.TrimSpace(resp.Body)
	if len(body) > 0 && body[0] == '{' {
		return false
	}
	if resp.StatusCode == http.StatusAccepted {
		return true
	}
	return strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/html")
}

// dblpRecordURL prefers the dblp.org record page, then the first electronic
// edition, then a record page rebuilt from the record key. Legacy records carry
// relative "ee" values (db/conf/...), which are dropped rather than emitted as
// a result URL that goes nowhere.
func dblpRecordURL(info dblpInfo) string {
	if link := dblpAbsolute(info.URL); link != "" {
		return link
	}
	for _, edition := range info.EE {
		if link := dblpAbsolute(edition); link != "" {
			return link
		}
	}
	if key := engine.CleanSpace(info.Key); key != "" {
		return "https://dblp.org/rec/" + key + ".html"
	}
	return ""
}

// dblpAbsolute returns raw only when it is an absolute http(s) URL.
func dblpAbsolute(raw string) string {
	link := strings.TrimSpace(engine.Unescape(raw))
	if !strings.HasPrefix(link, "http://") && !strings.HasPrefix(link, "https://") {
		return ""
	}
	u, err := url.Parse(link)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.String()
}

// dblpCitation renders the line shown under the title: authors, venue, year.
// A record with none of them falls back to its publication type.
func dblpCitation(info dblpInfo) string {
	parts := make([]string, 0, 3)
	if authors := dblpAuthorLine(info); authors != "" {
		parts = append(parts, authors)
	}
	if venue := engine.CleanSpace(info.Venue.First()); venue != "" {
		parts = append(parts, venue)
	}
	if year := engine.CleanSpace(info.Year); year != "" {
		parts = append(parts, year)
	}
	if len(parts) == 0 {
		if typ := engine.CleanSpace(info.Type.First()); typ != "" {
			parts = append(parts, typ)
		}
	}
	return strings.Join(parts, " · ")
}

// dblpAuthorLine names at most three authors and summarises the rest.
func dblpAuthorLine(info dblpInfo) string {
	names := make([]string, 0, len(info.Authors.Author))
	for _, author := range info.Authors.Author {
		if name := engine.CleanSpace(author.Text); name != "" {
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

// dblpDate turns the publication year into a date; DBLP publishes no month or
// day.
func dblpDate(year string) *time.Time {
	value, err := strconv.Atoi(strings.TrimSpace(year))
	if err != nil || value <= 0 {
		return nil
	}
	date := time.Date(value, time.January, 1, 0, 0, 0, 0, time.UTC)
	return &date
}

func dblpMeta(info dblpInfo) map[string]string {
	meta := map[string]string{}
	if doi := engine.CleanSpace(info.DOI); doi != "" {
		meta["doi"] = doi
	}
	if year := engine.CleanSpace(info.Year); year != "" {
		meta["year"] = year
	}
	if venue := engine.CleanSpace(info.Venue.First()); venue != "" {
		meta["venue"] = venue
	}
	if typ := engine.CleanSpace(info.Type.First()); typ != "" {
		meta["type"] = typ
	}
	if authors := dblpAuthorLine(info); authors != "" {
		meta["author"] = authors
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// dblpClip truncates on rune boundaries so multi-byte text is never split.
func dblpClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
