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

// spaceflightNews searches the Spaceflight News API v4, an open index that
// aggregates space and spaceflight reporting from dozens of outlets. Nothing is
// scraped: the answer is JSON and one hit is an articles[] record.
//
// The endpoint filters with ?search= and pages with offset = (page-1)*limit,
// which the API documents and which was verified live: page 2 of "climate"
// repeats no URL of page 1. A record carries the publisher in news_site, a
// ready-made summary and a publication timestamp, so a result is complete
// without a second request.
type spaceflightNews struct{ *engine.Base }

const (
	// spaceflightSearchURL is the articles endpoint of the v4 API.
	spaceflightSearchURL = "https://api.spaceflightnewsapi.net/v4/articles/"
	// spaceflightPerPage is the page size the engine asks for.
	spaceflightPerPage = 20
	// spaceflightMaxPage keeps a fan-out bounded; the API pages further.
	spaceflightMaxPage = 5
	// spaceflightSnippetRunes is the display budget, ellipsis included.
	spaceflightSnippetRunes = 300
)

func init() {
	engine.Register("spaceflightnews", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newSpaceflightNewsEngine(cfg), nil
	})
}

// newSpaceflightNewsEngine builds the engine with its default metadata. The
// test calls it directly, so it asserts the same Info the registry serves.
func newSpaceflightNewsEngine(cfg config.EngineConfig) *spaceflightNews {
	return &spaceflightNews{Base: engine.NewBase(cfg, engine.Info{
		Name:       "spaceflightnews",
		Key:        "spaceflightnews",
		Shortcut:   "sfn",
		Categories: engine.JoinCategories(models.CategoryNews, models.CategoryScience),
		Paging:     true,
		MaxPage:    spaceflightMaxPage,
		Weight:     1.0,
	})}
}

// spaceflightAnswer is the envelope: count is the number of matches across all
// pages, results the slice of the requested page.
type spaceflightAnswer struct {
	Count   int                  `json:"count"`
	Results []spaceflightArticle `json:"results"`
}

// spaceflightArticle is one record. authors, launches, events and featured are
// decoded nowhere because no result field shows them; unknown fields are
// ignored by encoding/json, so the parser survives additions.
type spaceflightArticle struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	ImageURL    string `json:"image_url"`
	NewsSite    string `json:"news_site"`
	Summary     string `json:"summary"`
	PublishedAt string `json:"published_at"`
}

func (s *spaceflightNews) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > s.Info().MaxPage {
		return nil, nil
	}
	// An empty search term would ask the API for the newest articles of every
	// topic; that is a feed, not a search result.
	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("search", query)
	args.Set("limit", strconv.Itoa(spaceflightPerPage))
	args.Set("offset", strconv.Itoa((page-1)*spaceflightPerPage))

	req := netx.NewRequest(http.MethodGet, spaceflightSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (s *spaceflightNews) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer spaceflightAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("spaceflightnews: parse error: %w", err)
	}

	out := &engine.Results{}
	seen := map[string]struct{}{}
	for _, article := range answer.Results {
		title := engine.CleanSpace(article.Title)
		link := engine.UnwrapSearchURL(engine.CleanSpace(article.URL))
		// The API indexes wire copy that occasionally has neither headline nor
		// a canonical link; a bare URL is worse than no result.
		if title == "" || !strings.HasPrefix(link, "http") {
			continue
		}
		if _, dup := seen[link]; dup {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: spaceflightContent(article),
		}
		if site := engine.CleanSpace(article.NewsSite); site != "" {
			res.Metadata = map[string]string{"source": site}
		}
		if image := engine.CleanSpace(article.ImageURL); strings.HasPrefix(image, "http") {
			res.ThumbnailSrc = image
		}
		if published := spaceflightDate(article.PublishedAt); published != nil {
			res.PublishedDate = published
		}

		seen[link] = struct{}{}
		out.Add(s.Info().Name, res)
	}

	return out, nil
}

// spaceflightContent builds the snippet: the API summary, with the publisher
// appended when the summary alone does not name it.
func spaceflightContent(article spaceflightArticle) string {
	summary := engine.CleanSpace(article.Summary)
	site := engine.CleanSpace(article.NewsSite)
	switch {
	case summary == "":
		return spaceflightClip(site, spaceflightSnippetRunes)
	case site == "":
		return spaceflightClip(summary, spaceflightSnippetRunes)
	default:
		return spaceflightClip(summary+" · "+site, spaceflightSnippetRunes)
	}
}

// spaceflightDate parses the API timestamps ("2026-12-20T23:40:59Z"). ParseDate
// covers RFC3339; whole-second layouts beyond that are tried as a fallback.
func spaceflightDate(value string) *time.Time {
	value = engine.CleanSpace(value)
	if value == "" {
		return nil
	}
	if date := engine.ParseDate(value); date != nil {
		return date
	}
	if t, err := time.Parse("2006-01-02T15:04:05Z0700", value); err == nil {
		utc := t.UTC()
		return &utc
	}
	return nil
}

// spaceflightClip truncates s to at most max runes, marking the cut.
func spaceflightClip(s string, max int) string {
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
