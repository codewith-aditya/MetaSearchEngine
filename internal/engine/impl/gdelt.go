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

// gdelt searches the GDELT Project's DOC 2.0 article list: GDELT indexes
// worldwide news coverage and answers with JSON, so nothing is scraped.
//
// Three properties of the endpoint shape the engine:
//
//   - artlist selects records by count (maxrecords), not by offset, so a query
//     is one request and page two does not exist;
//   - the endpoint is rate limited per address to roughly one call every five
//     seconds and answers 429 with a plain-text notice otherwise. netx turns
//     that into ErrBlocked before parsing, so a throttled instance reports the
//     engine as unresponsive instead of showing an empty result page;
//   - a hit carries no description at all. The snippet is rebuilt from the
//     outlet domain, the language and the country, which is everything artlist
//     exposes next to the headline.
//
// The query language understands quotes, parentheses, pipes and colons as
// operators, so those characters are stripped from the user text: a stray
// bracket would otherwise turn the whole request into an "Invalid Query" 400.
type gdelt struct{ *engine.Base }

const (
	// gdeltSearchURL is the DOC 2.0 endpoint.
	gdeltSearchURL = "https://api.gdeltproject.org/api/v2/doc/doc"
	// gdeltMaxRecords is the page size DOC 2.0 serves.
	gdeltMaxRecords = 20
	// gdeltSnippetRunes is the display budget, ellipsis included.
	gdeltSnippetRunes = 300
	// gdeltDateLayout is the seendate format ("20261226T063000Z").
	gdeltDateLayout = "20060102T150405Z"
)

func init() {
	engine.Register("gdelt", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newGdeltEngine(cfg), nil
	})
}

// newGdeltEngine builds the engine with its default metadata. The test calls it
// directly, so it asserts the same Info the registry serves.
func newGdeltEngine(cfg config.EngineConfig) *gdelt {
	return &gdelt{Base: engine.NewBase(cfg, engine.Info{
		Name:       "gdelt",
		Key:        "gdelt",
		Shortcut:   "gd",
		Categories: engine.JoinCategories(models.CategoryNews),
		Paging:     false,
		MaxPage:    1,
		TimeRange:  true,
		Weight:     1.0,
	})}
}

// gdeltTimeRange maps the generic range onto the timespan windows DOC 2.0
// accepts. Verified live with timespan=1d: every seendate in the answer was
// from the last day.
var gdeltTimeRange = map[string]string{
	models.TimeRangeDay:   "1d",
	models.TimeRangeWeek:  "1w",
	models.TimeRangeMonth: "1m",
	models.TimeRangeYear:  "1y",
}

// gdeltAnswer is the envelope. DOC 2.0 answers {"articles": [...]} in artlist
// mode and, when nothing matched, an empty articles array.
type gdeltAnswer struct {
	Articles []gdeltArticle `json:"articles"`
}

// gdeltArticle is one record. url_mobile duplicates url and is ignored; the
// remaining fields are decoded only where the result shows them.
type gdeltArticle struct {
	URL           string `json:"url"`
	Title         string `json:"title"`
	SeenDate      string `json:"seendate"`
	SocialImage   string `json:"socialimage"`
	Domain        string `json:"domain"`
	Language      string `json:"language"`
	SourceCountry string `json:"sourcecountry"`
}

func (g *gdelt) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// artlist has no offset, so page one is the whole answer.
	if q.PageNo > 1 {
		return nil, nil
	}
	query := gdeltQuery(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("query", query)
	args.Set("mode", "artlist")
	args.Set("format", "json")
	args.Set("maxrecords", strconv.Itoa(gdeltMaxRecords))
	if span := engine.TimeRangeParam(q.TimeRange, gdeltTimeRange); span != "" {
		args.Set("timespan", span)
	}

	req := netx.NewRequest(http.MethodGet, gdeltSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (g *gdelt) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer gdeltAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("gdelt: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, article := range answer.Articles {
		title := engine.CleanSpace(article.Title)
		link := engine.CleanSpace(article.URL)
		// The advisory-style records GDELT picks up occasionally have no
		// headline; without one the hit would be a bare link, so it is dropped.
		if title == "" || !strings.HasPrefix(link, "http") {
			continue
		}

		res := models.Result{
			URL:      link,
			Title:    title,
			Content:  gdeltContent(article),
			Metadata: gdeltMeta(article),
		}
		if image := engine.CleanSpace(article.SocialImage); strings.HasPrefix(image, "http") {
			res.ThumbnailSrc = image
		}
		if published := gdeltDate(article.SeenDate); published != nil {
			res.PublishedDate = published
		}
		out.Add(g.Info().Name, res)
	}

	return out, nil
}

// gdeltQuery reduces the query to plain search terms. DOC 2.0 gives quotes,
// parentheses, brackets and the pipe a meaning; dropping them keeps the user's
// words while making sure no fragment of syntax reaches the parser.
func gdeltQuery(raw string) string {
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case '"', '(', ')', '[', ']', '{', '}', '<', '>', '|', ':', ';', '\\':
			return ' '
		}
		return r
	}, raw)
	return engine.CleanSpace(cleaned)
}

// gdeltContent rebuilds the snippet from the only descriptive fields artlist
// has: the outlet domain, the language of the coverage and the source country.
func gdeltContent(article gdeltArticle) string {
	parts := make([]string, 0, 3)
	for _, value := range []string{article.Domain, article.Language, article.SourceCountry} {
		value = engine.CleanSpace(value)
		if value == "" || gdeltContains(parts, value) {
			continue
		}
		parts = append(parts, value)
	}
	if len(parts) == 0 {
		if u, err := url.Parse(engine.CleanSpace(article.URL)); err == nil && u.Host != "" {
			parts = append(parts, u.Host)
		}
	}
	return gdeltClip(strings.Join(parts, " · "), gdeltSnippetRunes)
}

// gdeltContains reports whether value is already in list, case insensitively:
// a national outlet often has the same country name as its language.
func gdeltContains(list []string, value string) bool {
	for _, seen := range list {
		if strings.EqualFold(seen, value) {
			return true
		}
	}
	return false
}

// gdeltMeta keeps the provenance the UI can show next to the headline.
func gdeltMeta(article gdeltArticle) map[string]string {
	meta := map[string]string{}
	for key, value := range map[string]string{
		"domain":   article.Domain,
		"language": article.Language,
		"country":  article.SourceCountry,
	} {
		if value = engine.CleanSpace(value); value != "" {
			meta[key] = value
		}
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// gdeltDate parses the compact seendate; ParseDate's layouts do not cover it.
func gdeltDate(value string) *time.Time {
	value = engine.CleanSpace(value)
	if value == "" {
		return nil
	}
	if t, err := time.Parse(gdeltDateLayout, value); err == nil {
		utc := t.UTC()
		return &utc
	}
	return engine.ParseDate(value)
}

// gdeltClip truncates s to at most max runes, marking the cut.
func gdeltClip(s string, max int) string {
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
