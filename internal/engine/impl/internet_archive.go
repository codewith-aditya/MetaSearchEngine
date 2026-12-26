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

// internetarchive searches the Internet Archive's catalogue through its public
// Solr front end: no key, one request, JSON. The response nests the hits under
// response.docs[] and the requested fields are chosen with repeated fl[]
// parameters:
//
//	{"response": {"numFound": 1998, "start": 0, "docs": [
//	   {"identifier": "DTIC_ADA611756", "title": "DTIC ADA611756: ...",
//	    "creator": "Defense Technical Information Center", "year": 1985,
//	    "mediatype": "texts", "publicdate": "2018-09-27T19:22:11Z",
//	    "downloads": 129}]}}
//
// Two quirks the parser handles: every field is a scalar *or* a list (one
// creator arrives as "simdjson", several as ["a", "b"], and year arrives as a
// bare JSON number), and the item URL is built from the identifier
// (archive.org/details/<identifier>) because the API returns no link.
type internetarchive struct{ *engine.Base }

const (
	// internetArchiveSearchURL is the Solr search front end.
	internetArchiveSearchURL = "https://archive.org/advancedsearch.php"
	// internetArchiveItemURL renders an item page from its identifier.
	internetArchiveItemURL = "https://archive.org/details/"
	// internetArchiveRows is the page size; the API pages with page=1..N.
	internetArchiveRows = 20
	// internetArchiveTimeout outlives the 4 s default: the Solr front end
	// answered in 0.4..1.3 s during the live check and once needed more than
	// 4 s, which the default budget turned into a timeout.
	internetArchiveTimeout = 10 * time.Second
)

// internetArchiveFields is the fl[] list: exactly what a result shows, so the
// payload stays at ~250 bytes per hit.
var internetArchiveFields = []string{
	"identifier",
	"title",
	"creator",
	"year",
	"mediatype",
	"publicdate",
	"downloads",
}

func init() {
	engine.Register("internet_archive", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &internetarchive{Base: engine.NewBase(cfg, engine.Info{
			Name:       "internet archive",
			Key:        "internet_archive",
			Shortcut:   "ia",
			Categories: engine.JoinCategories("general", "files"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
			Timeout:    internetArchiveTimeout,
		})}, nil
	})
}

// internetArchiveAnswer is the envelope. numFound is informational only:
// paging is driven by the requested page number.
type internetArchiveAnswer struct {
	Response struct {
		NumFound int                  `json:"numFound"`
		Start    int                  `json:"start"`
		Docs     []internetArchiveDoc `json:"docs"`
	} `json:"response"`
}

// internetArchiveDoc is one item.
type internetArchiveDoc struct {
	Identifier string               `json:"identifier"`
	Title      internetArchiveField `json:"title"`
	Creator    internetArchiveField `json:"creator"`
	Year       internetArchiveField `json:"year"`
	MediaType  internetArchiveField `json:"mediatype"`
	PublicDate string               `json:"publicdate"`
	Downloads  int                  `json:"downloads"`
}

// internetArchiveField decodes a Solr field that may be a scalar or a list.
// The catalogue is inconsistent by design: the same field is a string for one
// item and an array for the next, and year is a bare number.
type internetArchiveField []string

func (f *internetArchiveField) UnmarshalJSON(raw []byte) error {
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
func (f internetArchiveField) First() string {
	for _, value := range f {
		if value = engine.CleanSpace(value); value != "" {
			return value
		}
	}
	return ""
}

// Join returns the values joined with commas, capped at limit entries when
// limit is positive.
func (f internetArchiveField) Join(limit int) string {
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

func (i *internetarchive) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := i.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	for _, field := range internetArchiveFields {
		args.Add("fl[]", field)
	}
	args.Set("rows", strconv.Itoa(internetArchiveRows))
	args.Set("page", strconv.Itoa(page))
	args.Set("output", "json")

	req := netx.NewRequest(http.MethodGet, internetArchiveSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (i *internetarchive) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer internetArchiveAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("internet archive: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, doc := range answer.Response.Docs {
		identifier := engine.CleanSpace(doc.Identifier)
		if identifier == "" {
			continue
		}
		title := doc.Title.First()
		if title == "" {
			title = identifier
		}

		res := models.Result{
			URL:     internetArchiveItemURL + url.PathEscape(identifier),
			Title:   title,
			Content: internetArchiveContent(doc),
		}
		if published := engine.ParseDate(doc.PublicDate); published != nil {
			res.PublishedDate = published
		}
		if meta := internetArchiveMeta(doc); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(i.Info().Name, res)
	}

	return out, nil
}

// internetArchiveContent renders "Defense Technical Information Center · texts
// · 1985 · 129 downloads".
func internetArchiveContent(doc internetArchiveDoc) string {
	parts := make([]string, 0, 4)
	if creator := doc.Creator.Join(2); creator != "" {
		parts = append(parts, creator)
	}
	if media := doc.MediaType.First(); media != "" {
		parts = append(parts, media)
	}
	if year := doc.Year.First(); year != "" {
		parts = append(parts, year)
	}
	if doc.Downloads > 0 {
		parts = append(parts, strconv.Itoa(doc.Downloads)+" downloads")
	}
	if len(parts) == 0 {
		return "item in the Internet Archive"
	}
	return strings.Join(parts, " · ")
}

// internetArchiveMeta keeps the item's media type and numbers, which the
// snippet only abbreviates.
func internetArchiveMeta(doc internetArchiveDoc) map[string]string {
	meta := map[string]string{}
	if media := doc.MediaType.First(); media != "" {
		meta["mediatype"] = media
	}
	if year := doc.Year.First(); year != "" {
		meta["year"] = year
	}
	if creators := doc.Creator.Join(3); creators != "" {
		meta["creator"] = creators
	}
	if doc.Downloads > 0 {
		meta["downloads"] = strconv.Itoa(doc.Downloads)
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}
