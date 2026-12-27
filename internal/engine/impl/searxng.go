// SPDX-License-Identifier: AGPL-3.0-or-later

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

// searxng queries another SearXNG instance through its JSON API, so one
// instance can use the engines a remote one has (a regional locale, a set of
// scrapers that answer only from another network) without reimplementing them.
//
// Request shape (the documented API, docs.searxng.org/dev/search_api.html):
//
//	GET https://<base_url>/search
//	    ?q=<query>&format=json[&pageno=<n>][&language=<lang>]
//	    [&safesearch=0|1|2][&time_range=day|week|month|year]
//
// Response shape — the same document this project serves on /search?format=json:
//
//	{"query":"...","number_of_results":149,
//	 "results":[{"url":"https://...","title":"...","content":"...",
//	   "engine":"duckduckgo","engines":["duckduckgo","google"],
//	   "positions":[1,2],"score":26.4,"category":"general",
//	   "pretty_url":"...","parsed_url":["https","host","/path","",""]}],
//	 "answers":[],"corrections":[],"infoboxes":[],"suggestions":[...],
//	 "unresponsive_engines":[["brave","too many requests"]]}
//
// Two failure modes are specific to instances and are reported explicitly: an
// instance whose `search.formats` does not list json answers HTTP 403, and an
// instance behind an antibot gate (Anubis, "Making sure you're not a bot", the
// SearXNG limiter) answers HTTP 200 with an HTML challenge — never with JSON.
// A body that is not a SearXNG JSON document is therefore an engine error, not
// an empty result set.
type searxng struct {
	*engine.Base

	baseURL string
}

const (
	// searxngMaxPage caps deep paging: an instance's own result window ends
	// long before this.
	searxngMaxPage = 10
	// searxngSnippet caps the snippet shown under the title.
	searxngSnippet = 300
	// searxngChallengeBytes is how much of a non-JSON body the error quotes.
	searxngChallengeBytes = 120
)

func init() {
	engine.Register("searxng", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newSearxng(cfg)
	})
}

// newSearxng validates the settings entry: the instance URL is the credential,
// and an entry without one cannot be queried at all.
func newSearxng(cfg config.EngineConfig) (*searxng, error) {
	raw := strings.TrimSpace(cfg.ExtraStr("base_url", ""))
	if raw == "" {
		return nil, fmt.Errorf(`searxng: option "base_url" is required, e.g. "https://searx.example.org"`)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("searxng: base_url %q is not a URL: %w", raw, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("searxng: base_url %q needs an http or https scheme", raw)
	}
	if parsed.Host == "" {
		return nil, fmt.Errorf("searxng: base_url %q has no host", raw)
	}
	// Drop a path the operator may have copied from a search URL: the API path
	// is appended to the instance root.
	parsed.RawQuery = ""
	parsed.Fragment = ""

	return &searxng{
		Base: engine.NewBase(cfg, engine.Info{
			Name:       "searxng",
			Key:        "searxng",
			Shortcut:   "sxng",
			Categories: engine.JoinCategories(models.CategoryGeneral),
			Paging:     true,
			MaxPage:    searxngMaxPage,
			TimeRange:  true,
			Language:   true,
			SafeSearch: true,
			Weight:     1.0,
		}),
		baseURL: strings.TrimSuffix(parsed.String(), "/"),
	}, nil
}

// searxngAnswer is the document the instance serves. Only the fields the
// results need are decoded: the instance's own scoring, its number_of_results
// estimate, its answers and infoboxes and its unresponsive_engines list are
// ignored, because this engine contributes results only.
type searxngAnswer struct {
	Query       string          `json:"query"`
	Error       string          `json:"error"`
	Results     []searxngResult `json:"results"`
	Suggestions []string        `json:"suggestions"`
}

// searxngResult is one hit of the remote instance.
type searxngResult struct {
	URL           string   `json:"url"`
	Title         string   `json:"title"`
	Content       string   `json:"content"`
	Engine        string   `json:"engine"`
	Engines       []string `json:"engines"`
	PublishedDate string   `json:"publishedDate"`
	ThumbnailSrc  string   `json:"thumbnail_src"`
	ImgSrc        string   `json:"img_src"`
	IFrameSrc     string   `json:"iframe_src"`
	Category      string   `json:"category"`
}

func (s *searxng) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > s.Info().MaxPage {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", text)
	args.Set("format", "json")
	args.Set("safesearch", strconv.Itoa(searxngSafeSearch(q.SafeSearch)))
	if page > 1 {
		args.Set("pageno", strconv.Itoa(page))
	}
	if tr := engine.TimeRangeParam(q.TimeRange, searxngTimeRange); tr != "" {
		args.Set("time_range", tr)
	}
	if lang := searxngLanguage(q.Language); lang != "" {
		args.Set("language", lang)
	}

	req := netx.NewRequest(http.MethodGet, s.baseURL+"/search?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (s *searxng) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	body := strings.TrimSpace(string(resp.Body))
	if body == "" {
		return nil, fmt.Errorf("searxng: %s answered an empty body", s.baseURL)
	}
	if !strings.HasPrefix(body, "{") {
		// Every HTML answer of a SearXNG instance (bot gate, limiter, disabled
		// json format) lands here.
		return nil, fmt.Errorf("searxng: %s did not answer JSON (formats: json disabled, or an antibot gate): %q",
			s.baseURL, searxngClip(engine.CleanSpace(body), searxngChallengeBytes))
	}

	var answer searxngAnswer
	if err := json.Unmarshal([]byte(body), &answer); err != nil {
		return nil, fmt.Errorf("searxng: parse error: %w", err)
	}
	if answer.Error != "" {
		return nil, fmt.Errorf("searxng: instance error: %s", engine.CleanSpace(answer.Error))
	}

	out := &engine.Results{}
	for _, hit := range answer.Results {
		link := strings.TrimSpace(hit.URL)
		title := engine.CleanSpace(hit.Title)
		if link == "" || title == "" || !strings.HasPrefix(link, "http") {
			continue
		}

		res := models.Result{
			URL:           link,
			Title:         title,
			Content:       searxngClip(engine.CleanSpace(hit.Content), searxngSnippet),
			Engine:        s.Info().Name,
			ThumbnailSrc:  strings.TrimSpace(hit.ThumbnailSrc),
			ImgSrc:        strings.TrimSpace(hit.ImgSrc),
			IFrameSrc:     strings.TrimSpace(hit.IFrameSrc),
			PublishedDate: engine.ParseDate(hit.PublishedDate),
		}
		meta := map[string]string{}
		// The remote instance merges several of its engines into one hit; that
		// agreement is worth showing, so it survives in the metadata.
		if sources := searxngSources(hit); sources != "" {
			meta["sources"] = sources
		}
		if hit.Category != "" {
			meta["instance_category"] = hit.Category
		}
		if len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(s.Info().Name, res)
	}

	for _, suggestion := range answer.Suggestions {
		if suggestion = engine.CleanSpace(suggestion); suggestion != "" {
			out.Suggestions = append(out.Suggestions, suggestion)
		}
	}
	return out, nil
}

// searxngTimeRange is the instance's freshness vocabulary, identical to the one
// this project serves.
var searxngTimeRange = map[string]string{
	"day":   "day",
	"week":  "week",
	"month": "month",
	"year":  "year",
}

// searxngSafeSearch clamps the level; the API takes the same 0..2 integers.
func searxngSafeSearch(level int) int {
	if level < 0 {
		return 0
	}
	if level > 2 {
		return 2
	}
	return level
}

// searxngLanguage passes the primary language through; "auto"/"all" leave the
// instance default.
func searxngLanguage(language string) string {
	language = strings.TrimSpace(language)
	if language == "" || language == "auto" || language == "all" {
		return ""
	}
	return language
}

// searxngSources joins the engines the instance merged into a hit.
func searxngSources(hit searxngResult) string {
	list := hit.Engines
	if len(list) == 0 && hit.Engine != "" {
		list = []string{hit.Engine}
	}
	cleaned := make([]string, 0, len(list))
	for _, name := range list {
		if name = engine.CleanSpace(name); name != "" {
			cleaned = append(cleaned, name)
		}
	}
	return strings.Join(cleaned, ", ")
}

// searxngClip truncates on rune boundaries; the ellipsis counts against the
// budget.
func searxngClip(s string, limit int) string {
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
