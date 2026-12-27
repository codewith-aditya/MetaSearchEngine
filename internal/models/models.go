// Package models contains the data types shared by every layer of metasucherengine:
// the query a user typed, the results an engine returns and the response the
// web layer serialises.
package models

import (
	"net/url"
	"strings"
	"time"
)

// Search categories. These are the SearXNG categories and keep the same
// slugs; the UI shows them as tabs.
const (
	CategoryGeneral                = "general"
	CategoryImages                 = "images"
	CategoryVideos                 = "videos"
	CategoryNews                   = "news"
	CategoryMap                    = "map"
	CategoryMusic                  = "music"
	CategoryIT                     = "it"
	CategoryScience                = "science"
	CategoryFiles                  = "files"
	CategorySocialMedia            = "social media"
	CategoryRepos                  = "repos"
	CategoryScientificPublications = "scientific publications"
)

// AllCategories lists every category the instance can advertise.
var AllCategories = []string{
	CategoryGeneral,
	CategoryImages,
	CategoryVideos,
	CategoryNews,
	CategoryMap,
	CategoryMusic,
	CategoryIT,
	CategoryScience,
	CategoryFiles,
	CategorySocialMedia,
	CategoryRepos,
	CategoryScientificPublications,
}

// Time ranges accepted in the time_range parameter.
const (
	TimeRangeDay   = "day"
	TimeRangeWeek  = "week"
	TimeRangeMonth = "month"
	TimeRangeYear  = "year"
)

// ValidTimeRange reports whether v is a supported time range value.
func ValidTimeRange(v string) bool {
	switch v {
	case TimeRangeDay, TimeRangeWeek, TimeRangeMonth, TimeRangeYear:
		return true
	}
	return false
}

// NormalizeCategory turns the URL slug form into the canonical name, so that
// "social_media" and "social media" address the same tab.
func NormalizeCategory(c string) string {
	c = strings.ToLower(strings.TrimSpace(c))
	c = strings.ReplaceAll(c, "_", " ")
	return c
}

// SearchQuery is a fully resolved query: the user's text plus every option
// the orchestrator and the engines need.
type SearchQuery struct {
	// Raw is the query string exactly as submitted by the client.
	Raw string
	// Query is the text with all bang/language tokens removed.
	Query string

	// Engines holds the engine names to query. Empty means "derive from
	// Categories".
	Engines []string
	// Categories holds the requested categories (default: general).
	Categories []string

	// Language is the primary language code ("en", "de", "auto").
	Language string
	// Locale is the full locale used for engine parameters ("en-US").
	Locale string

	// SafeSearch: 0 off, 1 moderate, 2 strict.
	SafeSearch int
	// TimeRange is one of day/week/month/year, or "" for no restriction.
	TimeRange string
	// PageNo is 1-based.
	PageNo int
	// Timeout bounds a single engine, zero means the configured default.
	Timeout time.Duration

	// Explain asks the searcher to attach a score breakdown to every result and
	// a query understanding block to the response. Off by default: the numbers
	// are only useful to someone debugging a ranking, and they cost bytes.
	Explain bool
	// IncludeDomains, when non-empty, keeps only results whose host matches one
	// of the entries. ExcludeDomains drops matches and wins over the include
	// list, so "example.com" can be excluded from a wide include set.
	IncludeDomains []string
	ExcludeDomains []string

	// RequestFormat is the output format requested by the client.
	RequestFormat string
	// Preferences carries per-request UI preferences (theme, ...).
	Preferences map[string]string

	// ClientIP is the address the instance saw, already resolved through the
	// trusted-proxy rules. Answer plugins use it.
	ClientIP string
	// UserAgent is the browser identity of the request, for self-information
	// plugins.
	UserAgent string
}

// EnginesForCategory filters a query down to one category. Engines are only
// selected by category when the caller did not name engines explicitly.
func (q *SearchQuery) EngineList() []string { return q.Engines }

// Result is a single search hit, shaped so that encoding it produces the
// SearXNG JSON API payload.
type Result struct {
	URL       string   `json:"url"`
	Title     string   `json:"title"`
	Content   string   `json:"content,omitempty"`
	Engine    string   `json:"engine"`
	Engines   []string `json:"engines,omitempty"`
	Positions []int    `json:"positions,omitempty"`
	Score     float64  `json:"score"`
	Category  string   `json:"category,omitempty"`
	Template  string   `json:"template,omitempty"`

	PrettyURL string   `json:"pretty_url,omitempty"`
	ParsedURL []string `json:"parsed_url,omitempty"`

	ThumbnailSrc  string     `json:"thumbnail_src,omitempty"`
	ImgSrc        string     `json:"img_src,omitempty"`
	IFrameSrc     string     `json:"iframe_src,omitempty"`
	AudioSrc      string     `json:"audio_src,omitempty"`
	PublishedDate *time.Time `json:"publishedDate,omitempty"`
	// Breakdown is the component view of Score, filled only when the request
	// asked for explain=1. It is how a user answers "why is this first".
	Breakdown *ScoreBreakdown `json:"score_breakdown,omitempty"`
	// Metadata carries engine specific extras (author, length, ...).
	Metadata map[string]string `json:"metadata,omitempty"`
}

// SetParsedURL fills PrettyURL and ParsedURL from the result URL.
func (r *Result) SetParsedURL() {
	u, err := url.Parse(r.URL)
	if err != nil || u.Host == "" {
		return
	}
	pretty := strings.TrimPrefix(u.Host, "www.")
	if path := strings.TrimSuffix(u.Path, "/"); path != "" {
		pretty += path
	}
	r.PrettyURL = pretty
	r.ParsedURL = []string{u.Scheme, u.Host, u.Path, u.RawQuery, u.Fragment}
}

// Owns reports whether name already appears in the result's engine list.
func (r *Result) Owns(name string) bool {
	for _, e := range r.Engines {
		if e == name {
			return true
		}
	}
	return false
}

// Answer is a direct answer shown above the results.
type Answer struct {
	Answer string `json:"answer"`
	URL    string `json:"url,omitempty"`
	Engine string `json:"engine,omitempty"`
}

// Infobox is a rich summary card for an entity.
type Infobox struct {
	Infobox    string        `json:"infobox"`
	ID         string        `json:"id,omitempty"`
	Content    string        `json:"content,omitempty"`
	Engine     string        `json:"engine,omitempty"`
	Attributes []InfoboxAttr `json:"attributes,omitempty"`
	URLs       []InfoboxURL  `json:"urls,omitempty"`
	// Engines lists every engine that produced this card after merging.
	Engines []string          `json:"engines,omitempty"`
	Meta    map[string]string `json:"-"`
}

// InfoboxAttr is one labelled field of an infobox.
type InfoboxAttr struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// InfoboxURL is a reference link attached to an infobox.
type InfoboxURL struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Timing reports how long an engine needed and how long its HTTP round trip
// took, in seconds.
type Timing struct {
	Engine string  `json:"engine"`
	Total  float64 `json:"total"`
	Load   float64 `json:"load"`
}

// ScoreBreakdown is one result's ranking arithmetic, spelled out.
//
// Final is MergeScore * Relevance * HostIntent * Freshness. MergeScore itself is
// sum(WeightProduct * Authority * Agreement / position), so a reader can see
// whether a result won on engine agreement, on trust, on matching the query, or
// on being recent - and argue with the exact number they disagree with.
type ScoreBreakdown struct {
	WeightProduct float64 `json:"weight_product"`
	Authority     float64 `json:"authority"`
	Agreement     float64 `json:"agreement"`
	MergeScore    float64 `json:"merge_score"`
	Relevance     float64 `json:"relevance"`
	HostIntent    float64 `json:"host_intent"`
	Freshness     float64 `json:"freshness"`
	Final         float64 `json:"final"`
}

// QueryUnderstanding is what the engine did with the text it was given: the
// terms it ranked against, the filters it applied and the tokens it stripped.
// Only present with explain=1.
type QueryUnderstanding struct {
	Terms          []string `json:"terms"`
	Query          string   `json:"query"`
	Language       string   `json:"language,omitempty"`
	Categories     []string `json:"categories,omitempty"`
	Engines        []string `json:"engines,omitempty"`
	TimeRange      string   `json:"time_range,omitempty"`
	Years          []int    `json:"years,omitempty"`
	IncludeDomains []string `json:"include_domains,omitempty"`
	ExcludeDomains []string `json:"exclude_domains,omitempty"`
	PageNo         int      `json:"pageno,omitempty"`
	SafeSearch     int      `json:"safesearch,omitempty"`
}

// Response is the aggregated answer for one query.
type Response struct {
	Query           string `json:"query"`
	NumberOfResults int    `json:"number_of_results"`
	// ResultsReturned is len(Results) after the per-page cap, so a client can
	// say "showing 100 of 334" instead of pretending the rest does not exist.
	ResultsReturned int       `json:"results_returned,omitempty"`
	Results         []Result  `json:"results"`
	Answers         []Answer  `json:"answers"`
	Corrections     []string  `json:"corrections"`
	Infoboxes       []Infobox `json:"infoboxes"`
	Suggestions     []string  `json:"suggestions"`
	Timings         []Timing  `json:"timings"`

	// UnresponsiveEngines lists [engine, reason] pairs, mirroring SearXNG.
	UnresponsiveEngines [][2]string `json:"unresponsive_engines"`

	// QueryUnderstanding is set only when the request asked for explain=1.
	QueryUnderstanding *QueryUnderstanding `json:"query_understanding,omitempty"`

	// Category order + counts are used by the UI to render tabs.
	PageNo int `json:"-"`
}

// ResultCount is the number of hits currently in the response.
func (r *Response) ResultCount() int { return len(r.Results) }
