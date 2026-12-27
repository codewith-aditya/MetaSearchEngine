// SPDX-License-Identifier: AGPL-3.0-or-later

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

// braveAPI queries the Brave Search API, the paid endpoint behind
// api.search.brave.com. It is the official counterpart of the scraped `brave`
// engine: instead of a server rendered page with cloaked `/go/v1/<token>`
// links, it answers JSON with a plain `url` per hit, so no URL reconstruction
// is needed.
//
// The engine ships with `disabled: true` in the settings entry: without an
// `api_key` the constructor refuses the entry, and an entry that carries
// `disabled: true` is never asked for a request. Once an operator supplies the
// key, the adapter is a normal engine in the general category.
//
// Request shape (SearXNG's searx/engines/braveapi.py):
//
//	GET https://api.search.brave.com/res/v1/web/search
//	    ?q=<query>&count=<n>&offset=<page-1>&text_decorations=false
//	    [&time_range=past_day|past_week|past_month|past_year]
//	    [&safesearch=off|moderate|strict]
//	X-Subscription-Token: <api_key>
//
// Response shape:
//
//	{"type":"search","web":{"results":[{"title":"...","url":"https://...",
//	  "description":"<strong>html</strong> snippet","page_age":"2024-05-06T...Z",
//	  "age":"2 days ago","profile":{"name":"Go Packages"},
//	  "thumbnail":{"src":"https://...","logo":false},
//	  "meta_url":{"netloc":"pkg.go.dev","hostname":"pkg.go.dev"}}]}}
//
// An invalid key is answered with a 200 `ErrorResponse` body carrying
// `{"error":{"code":"SUBSCRIPTION_TOKEN_INVALID","detail":"..."}}`; that is
// reported as an engine error instead of silently producing zero results.
type braveAPI struct {
	*engine.Base

	apiKey string
}

const (
	// braveAPIEndpoint is the web search endpoint; the same path serves every
	// parameter combination this engine uses.
	braveAPIEndpoint = "https://api.search.brave.com/res/v1/web/search"
	// braveAPIPerPage is the page size. The API caps `count` at 20.
	braveAPIPerPage = 20
	// braveAPIMaxPage caps paging. The API's own window ends at 400 results.
	braveAPIMaxPage = 10
	// braveAPISnippet caps the snippet under the title.
	braveAPISnippet = 300
)

func init() {
	engine.Register("braveapi", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newBraveAPI(cfg)
	})
}

// newBraveAPI validates the settings entry. A missing key fails here, so the
// search package skips the entry with a warning at start-up instead of failing
// every query later.
func newBraveAPI(cfg config.EngineConfig) (*braveAPI, error) {
	key := strings.TrimSpace(cfg.ExtraStr("api_key", ""))
	if key == "" {
		return nil, fmt.Errorf("braveapi: option %q is required (Brave Search API subscription token)", "api_key")
	}
	return &braveAPI{
		Base: engine.NewBase(cfg, engine.Info{
			Name:       "braveapi",
			Key:        "braveapi",
			Shortcut:   "braveapi",
			Categories: engine.JoinCategories(models.CategoryGeneral),
			Paging:     true,
			MaxPage:    braveAPIMaxPage,
			TimeRange:  true,
			SafeSearch: true,
			Weight:     1.0,
		}),
		apiKey: key,
	}, nil
}

// braveAPITimeRange is the API's freshness vocabulary.
var braveAPITimeRange = map[string]string{
	"day":   "past_day",
	"week":  "past_week",
	"month": "past_month",
	"year":  "past_year",
}

// braveAPISafeSearch spells the level out by name.
var braveAPISafeSearch = map[int]string{0: "off", 1: "moderate", 2: "strict"}

// braveAPIAnswer is the envelope. `type` is "search" for a hit list and
// "ErrorResponse" for an API error, which the parser reports explicitly.
type braveAPIAnswer struct {
	Type  string         `json:"type"`
	Error *braveAPIError `json:"error"`
	Web   struct {
		Results []braveAPIHit `json:"results"`
	} `json:"web"`
}

// braveAPIError is the error object the API returns with HTTP 200 as well as
// with 4xx, e.g. {"code":"VALIDATION","detail":"...","status":422}.
type braveAPIError struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
	Status int    `json:"status"`
}

// braveAPIHit is one organic result.
type braveAPIHit struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
	// PageAge is an absolute ISO 8601 timestamp, Age a humanized "2 days ago".
	PageAge string `json:"page_age"`
	Age     string `json:"age"`
	Profile struct {
		Name     string `json:"name"`
		LongName string `json:"long_name"`
	} `json:"profile"`
	Thumbnail struct {
		Src  string `json:"src"`
		Logo bool   `json:"logo"`
	} `json:"thumbnail"`
	Language string `json:"language"`
	MetaURL  struct {
		Netloc   string `json:"netloc"`
		Hostname string `json:"hostname"`
	} `json:"meta_url"`
}

func (b *braveAPI) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > b.Info().MaxPage {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", text)
	args.Set("count", fmt.Sprint(braveAPIPerPage))
	// Brave's offset counts pages, not results.
	args.Set("offset", fmt.Sprint(page-1))
	args.Set("text_decorations", "false")
	if tf := engine.TimeRangeParam(q.TimeRange, braveAPITimeRange); tf != "" {
		args.Set("time_range", tf)
	}
	// Always send the level: the account default is "moderate", so an explicit
	// "off" is the only way to honour SafeSearch 0.
	args.Set("safesearch", engine.SafeSearchParam(q.SafeSearch, braveAPISafeSearch))

	req := netx.NewRequest(http.MethodGet, braveAPIEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("Cache-Control", "no-cache")
	req.SetHeader("X-Subscription-Token", b.apiKey)
	return req, nil
}

func (b *braveAPI) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer braveAPIAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("braveapi: parse error: %w", err)
	}
	if answer.Error != nil {
		return nil, fmt.Errorf("braveapi: API error %s: %s", answer.Error.Code, engine.CleanSpace(answer.Error.Detail))
	}
	if answer.Type != "" && answer.Type != "search" {
		return nil, fmt.Errorf("braveapi: unexpected answer type %q", answer.Type)
	}

	out := &engine.Results{}
	for _, hit := range answer.Web.Results {
		link := strings.TrimSpace(hit.URL)
		title := braveAPIPlain(hit.Title)
		if link == "" || title == "" || !strings.HasPrefix(link, "http") {
			continue
		}

		res := models.Result{
			URL:           link,
			Title:         title,
			Content:       braveAPIClip(braveAPIPlain(hit.Description), braveAPISnippet),
			Engine:        b.Info().Name,
			PublishedDate: engine.ParseDate(hit.PageAge),
		}
		// The thumbnail is only useful when it is a picture of the page; the
		// API also mints logo images, which the UI must not show as a preview.
		if hit.Thumbnail.Src != "" && !hit.Thumbnail.Logo {
			res.ThumbnailSrc = hit.Thumbnail.Src
		}
		meta := map[string]string{}
		if site := engine.FirstNonEmpty(hit.Profile.LongName, hit.Profile.Name, hit.MetaURL.Netloc); site != "" {
			meta["site"] = site
		}
		if hit.Age != "" {
			meta["age"] = engine.CleanSpace(hit.Age)
		}
		if hit.Language != "" {
			meta["language"] = hit.Language
		}
		if len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(b.Info().Name, res)
	}
	return out, nil
}

// braveAPIPlain turns the API's HTML decorated snippet into plain text: the
// description arrives with <strong> around the matched terms.
func braveAPIPlain(s string) string {
	return engine.CleanSpace(engine.Unescape(braveAPIStripTags(s)))
}

// braveAPIStripTags removes the emphasis markup of a snippet.
func braveAPIStripTags(s string) string {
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

// braveAPIClip truncates on rune boundaries so multi-byte text is never split.
// The ellipsis counts against the budget, so a snippet never exceeds limit
// runes.
func braveAPIClip(s string, limit int) string {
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
