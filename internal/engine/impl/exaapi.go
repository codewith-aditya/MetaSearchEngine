// SPDX-License-Identifier: AGPL-3.0-or-later

package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// exaAPI queries Exa, a neural search engine built for agents. The API answers
// a POSTed JSON body with a ranked URL list plus per-result excerpts
// ("highlights"), which is what the snippet under the title shows.
//
// Request shape (SearXNG's searx/engines/exaapi.py):
//
//	POST https://api.exa.ai/search
//	Content-Type: application/json
//	x-api-key: <api_key>
//	{"query":"...","type":"auto","numResults":10,
//	 "contents":{"highlights":{"maxCharacters":500}},
//	 "startPublishedDate":"2024-01-01T00:00:00+00:00",  // time_range only
//	 "moderation":true,                                 // safesearch only
//	 "userLocation":"DE"}                               // locale region only
//
// Response shape:
//
//	{"requestId":"...","resolvedSearchType":"neural","results":[
//	  {"id":"...","title":"...","url":"https://...","publishedDate":"...+00:00",
//	   "author":"...","image":"https://...","highlights":["..."],
//	   "highlightScores":[0.4],"text":"...","summary":"..."}],
//	 "costDollars":{"total":0.005}}
//
// Errors arrive as {"requestId":"...","error":"...","tag":"..."} — a missing key
// is answered with HTTP 402 and the x402 payment challenge, which netx already
// reports as an HTTP error.
type exaAPI struct {
	*engine.Base

	apiKey string
}

const (
	// exaAPIEndpoint is the search endpoint.
	exaAPIEndpoint = "https://api.exa.ai/search"
	// exaAPIPerPage is the default page size; the API accepts 1..100.
	exaAPIPerPage = 10
	// exaAPIMaxResults is the API's upper bound on numResults.
	exaAPIMaxResults = 100
	// exaAPISnippet caps the excerpt shown under the title.
	exaAPISnippet = 300
	// exaAPIMaxCharacters is the requested excerpt budget per result, before
	// the display cap is applied.
	exaAPIMaxCharacters = 500
)

// exaAPISearchTypes are the search modes the API documents.
var exaAPISearchTypes = map[string]bool{
	"auto": true, "lite": true, "deep": true, "deep-lite": true,
	"fast": true, "instant": true, "deep-reasoning": true,
}

// exaAPIContentModes are the two excerpt modes the API offers.
var exaAPIContentModes = map[string]bool{"highlights": true, "text": true}

func init() {
	engine.Register("exaapi", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newExaAPI(cfg)
	})
}

// newExaAPI validates the settings entry: the key is mandatory, and the three
// optional knobs must hold values the API accepts.
func newExaAPI(cfg config.EngineConfig) (*exaAPI, error) {
	key := strings.TrimSpace(cfg.ExtraStr("api_key", ""))
	if key == "" {
		return nil, fmt.Errorf("exaapi: option %q is required (Exa API key from dashboard.exa.ai)", "api_key")
	}
	perPage := cfg.ExtraInt("results_per_page", exaAPIPerPage)
	if perPage < 1 || perPage > exaAPIMaxResults {
		return nil, fmt.Errorf("exaapi: results_per_page = %d, want 1..%d", perPage, exaAPIMaxResults)
	}
	searchType := strings.TrimSpace(cfg.ExtraStr("search_type", "auto"))
	if !exaAPISearchTypes[searchType] {
		return nil, fmt.Errorf("exaapi: search_type = %q, want one of auto, lite, deep, deep-lite, fast, instant, deep-reasoning", searchType)
	}
	contentMode := strings.TrimSpace(cfg.ExtraStr("content_mode", "highlights"))
	if !exaAPIContentModes[contentMode] {
		return nil, fmt.Errorf("exaapi: content_mode = %q, want highlights or text", contentMode)
	}
	return &exaAPI{
		Base: engine.NewBase(cfg, engine.Info{
			Name:       "exaapi",
			Key:        "exaapi",
			Shortcut:   "exa",
			Categories: engine.JoinCategories(models.CategoryGeneral),
			Paging:     false,
			MaxPage:    1,
			TimeRange:  true,
			SafeSearch: true,
			Weight:     1.0,
		}),
		apiKey: key,
	}, nil
}

// exaAPITimeDelta turns a time range into the age cutoff the API expects.
var exaAPITimeDelta = map[string]time.Duration{
	"day":   24 * time.Hour,
	"week":  7 * 24 * time.Hour,
	"month": 30 * 24 * time.Hour,
	"year":  365 * 24 * time.Hour,
}

// exaAPIRequestBody is the POSTed document. Only the fields this engine sets
// are modelled; the API accepts many more.
type exaAPIRequestBody struct {
	Query              string         `json:"query"`
	Type               string         `json:"type"`
	NumResults         int            `json:"numResults"`
	Contents           exaAPIContents `json:"contents"`
	StartPublishedDate string         `json:"startPublishedDate,omitempty"`
	Moderation         bool           `json:"moderation,omitempty"`
	UserLocation       string         `json:"userLocation,omitempty"`
}

// exaAPIContents selects the excerpt mode: highlights (default) or full text.
type exaAPIContents struct {
	Highlights *exaAPIText `json:"highlights,omitempty"`
	Text       *exaAPIText `json:"text,omitempty"`
}

// exaAPIText carries the per-result character budget.
type exaAPIText struct {
	MaxCharacters int  `json:"maxCharacters"`
	StripLinks    bool `json:"stripLinks,omitempty"`
}

// exaAPIAnswer is the response envelope.
type exaAPIAnswer struct {
	RequestID string        `json:"requestId"`
	Error     string        `json:"error"`
	Tag       string        `json:"tag"`
	Results   []exaAPIEntry `json:"results"`
}

// exaAPIEntry is one hit. `highlights` is present in highlights mode, `text` in
// text mode; `summary` only when the request asked for it.
type exaAPIEntry struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	URL           string   `json:"url"`
	PublishedDate string   `json:"publishedDate"`
	Author        string   `json:"author"`
	Image         string   `json:"image"`
	Favicon       string   `json:"favicon"`
	Highlights    []string `json:"highlights"`
	Text          string   `json:"text"`
	Summary       string   `json:"summary"`
}

func (e *exaAPI) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}
	if q.PageNo > 1 {
		// Exa has no offset paging: page 2 would repeat page 1.
		return nil, nil
	}

	body := exaAPIRequestBody{
		Query:      text,
		Type:       strings.TrimSpace(e.Config().ExtraStr("search_type", "auto")),
		NumResults: e.Config().ExtraInt("results_per_page", exaAPIPerPage),
	}
	if strings.TrimSpace(e.Config().ExtraStr("content_mode", "highlights")) == "text" {
		body.Contents.Text = &exaAPIText{MaxCharacters: exaAPIMaxCharacters, StripLinks: true}
	} else {
		body.Contents.Highlights = &exaAPIText{MaxCharacters: exaAPIMaxCharacters}
	}
	if delta, ok := exaAPITimeDelta[q.TimeRange]; ok {
		body.StartPublishedDate = time.Now().UTC().Add(-delta).Format(time.RFC3339)
	}
	// The API has no safesearch level, only a moderation switch: any level
	// above "off" asks for moderated results.
	body.Moderation = q.SafeSearch > 0
	if region := exaAPIRegion(queryLocale(q)); region != "" {
		body.UserLocation = region
	}

	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("exaapi: encode request: %w", err)
	}

	req := netx.NewRequest(http.MethodPost, exaAPIEndpoint)
	req.Body = encoded
	// netx only fills Content-Type for form posts, and the API rejects a JSON
	// body without it.
	req.SetHeader("Content-Type", "application/json")
	req.SetHeader("Accept", "application/json")
	req.SetHeader("x-api-key", e.apiKey)
	return req, nil
}

func (e *exaAPI) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer exaAPIAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("exaapi: parse error: %w", err)
	}
	if answer.Error != "" {
		return nil, fmt.Errorf("exaapi: API error %s: %s", answer.Tag, engine.CleanSpace(answer.Error))
	}

	textMode := strings.TrimSpace(e.Config().ExtraStr("content_mode", "highlights")) == "text"
	out := &engine.Results{}
	for _, hit := range answer.Results {
		link := strings.TrimSpace(hit.URL)
		if link == "" || !strings.HasPrefix(link, "http") {
			continue
		}
		title := exaAPIPlain(hit.Title)
		if title == "" {
			// The API documents the URL as the title fallback.
			title = link
		}

		content := ""
		if textMode {
			content = exaAPIPlain(hit.Text)
		} else {
			content = exaAPIPlain(strings.Join(hit.Highlights, " "))
		}
		if content == "" {
			content = exaAPIPlain(hit.Summary)
		}

		res := models.Result{
			URL:           link,
			Title:         title,
			Content:       exaAPIClip(content, exaAPISnippet),
			Engine:        e.Info().Name,
			ThumbnailSrc:  strings.TrimSpace(hit.Image),
			PublishedDate: exaAPIDate(hit.PublishedDate),
		}
		meta := map[string]string{}
		if hit.Author != "" {
			meta["author"] = engine.CleanSpace(hit.Author)
		}
		if hit.Favicon != "" {
			meta["favicon"] = hit.Favicon
		}
		if len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(e.Info().Name, res)
	}
	return out, nil
}

// exaAPIRegion reads the region out of a locale ("de-DE" -> "DE"). The API
// wants a two letter country code; anything else is left to the request
// default.
func exaAPIRegion(locale string) string {
	parts := strings.Split(strings.TrimSpace(locale), "-")
	if len(parts) < 2 {
		return ""
	}
	region := strings.ToUpper(strings.TrimSpace(parts[len(parts)-1]))
	if len(region) != 2 {
		return ""
	}
	return region
}

// exaAPIDate parses the published date, which the API prints with millisecond
// precision and a numeric offset ("2024-05-06T00:00:00.000Z").
func exaAPIDate(value string) *time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.999999999"} {
		if t, err := time.Parse(layout, value); err == nil {
			utc := t.UTC()
			return &utc
		}
	}
	return engine.ParseDate(value)
}

// exaAPIPlain turns a title or excerpt into plain text; both can carry markup.
func exaAPIPlain(s string) string {
	return engine.CleanSpace(engine.Unescape(exaAPIStripTags(s)))
}

// exaAPIStripTags removes the emphasis markup an excerpt may carry.
func exaAPIStripTags(s string) string {
	if !strings.ContainsAny(s, "<>") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	depth := 0
	for _, r := range s {
		switch {
		case r == '<':
			depth++
		case r == '>':
			if depth > 0 {
				depth--
			}
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// exaAPIClip truncates on rune boundaries; the ellipsis counts against the
// budget.
func exaAPIClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	if limit == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:limit-1])) + "…"
}
