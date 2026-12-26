package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// devto searches dev.to through its public article API.
//
// The API is a tag index, not a full-text index: /api/articles?tag=… answers the
// articles filed under one tag, and the site's own search box does not go
// through it at all. Its internal endpoint (/search/feed_content) was tried and
// rejected: it answers 200 with {"result":[]} for every term without the
// browser session and Algolia credentials the search page ships, so it cannot
// serve a key-free engine.
//
// The consequence is stated plainly: a multi-word query only matches when the
// words form one tag, and dev.to writes multi-word tags without a separator
// ("machine learning" is the tag `machinelearning`), which is why devtoTag drops
// whitespace instead of replacing it. A query that fits no tag returns no hits —
// that is the API, not a parser failure, and it is why this engine is one of the
// last to be asked.
type devto struct{ *engine.Base }

const (
	// devtoAPIURL is the public article endpoint.
	devtoAPIURL = "https://dev.to/api/articles"
	// devtoPerPage is the largest page the API serves.
	devtoPerPage = 20
	// devtoMaxPage keeps the fan-out bounded; every page is a tag lookup.
	devtoMaxPage = 5
	// devtoSnippetRunes is the display budget, ellipsis included.
	devtoSnippetRunes = 300
)

func init() {
	engine.Register("devto", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newDevtoEngine(cfg), nil
	})
}

// newDevtoEngine builds the engine with its default metadata. The test calls it
// directly, so it asserts the same Info the registry serves.
func newDevtoEngine(cfg config.EngineConfig) *devto {
	return &devto{Base: engine.NewBase(cfg, engine.Info{
		Name:       "devto",
		Key:        "devto",
		Shortcut:   "dt",
		Categories: engine.JoinCategories(models.CategoryIT),
		Paging:     true,
		MaxPage:    devtoMaxPage,
		Weight:     1.0,
	})}
}

// devtoArticle is one hit. The API returns far more (cover art, canonical URL,
// organisation, public reactions); only what the result row shows is decoded.
type devtoArticle struct {
	Title        string   `json:"title"`
	Description  string   `json:"description"`
	URL          string   `json:"url"`
	CanonicalURL string   `json:"canonical_url"`
	PublishedAt  string   `json:"published_at"`
	Tags         []string `json:"tag_list"`
	ReadingTime  int      `json:"reading_time_minutes"`
	Reactions    int      `json:"positive_reactions_count"`
	Comments     int      `json:"comments_count"`
	CoverImage   string   `json:"cover_image"`
	SocialImage  string   `json:"social_image"`
	User         struct {
		Name     string `json:"name"`
		Username string `json:"username"`
	} `json:"user"`
}

func (d *devto) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > d.Info().MaxPage {
		return nil, nil
	}
	tag := devtoTag(q.Query)
	if tag == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("tag", tag)
	args.Set("per_page", strconv.Itoa(devtoPerPage))
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, devtoAPIURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

// devtoTag reduces the query to the single tag the API understands: dev.to tags
// are lower-case tokens with no spaces, so whitespace is dropped rather than
// joined, and characters that cannot appear in a tag are removed. An empty
// result means the query cannot name a tag and the engine opts out.
func devtoTag(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range strings.ToLower(raw) {
		switch {
		case unicode.IsSpace(r):
			// "machine learning" and "machinelearning" are the same tag here.
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_', r == '+', r == '#':
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (d *devto) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var articles []devtoArticle
	if err := json.Unmarshal(resp.Body, &articles); err != nil {
		return nil, fmt.Errorf("devto: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, article := range articles {
		title := engine.CleanSpace(article.Title)
		// url is the dev.to permalink; canonical_url can point off site, so it is
		// only a fallback for the rare row without one.
		link := engine.CleanSpace(engine.FirstNonEmpty(article.URL, article.CanonicalURL))
		if title == "" || !strings.HasPrefix(link, "http") {
			continue
		}

		res := models.Result{
			URL:      link,
			Title:    title,
			Content:  devtoClip(devtoContent(article), devtoSnippetRunes),
			Metadata: devtoMeta(article),
		}
		for _, image := range []string{article.CoverImage, article.SocialImage} {
			if image = engine.CleanSpace(image); strings.HasPrefix(image, "http") {
				res.ThumbnailSrc = image
				break
			}
		}
		if published := engine.ParseDate(article.PublishedAt); published != nil {
			res.PublishedDate = published
		}
		out.Add(d.Info().Name, res)
	}

	return out, nil
}

// devtoContent prefers the article summary and falls back to the reading time
// and the tags, so a post without a description still shows something.
func devtoContent(article devtoArticle) string {
	if description := engine.CleanSpace(article.Description); description != "" {
		return description
	}
	parts := make([]string, 0, 2)
	if article.ReadingTime > 0 {
		parts = append(parts, strconv.Itoa(article.ReadingTime)+" min read")
	}
	if len(article.Tags) > 0 {
		parts = append(parts, strings.Join(devtoCleanTags(article.Tags), ", "))
	}
	return strings.Join(parts, " · ")
}

// devtoMeta keeps the counters the UI can show next to the headline.
func devtoMeta(article devtoArticle) map[string]string {
	meta := map[string]string{}
	author := engine.CleanSpace(engine.FirstNonEmpty(article.User.Name, article.User.Username))
	if author != "" {
		meta["author"] = author
	}
	if tags := devtoCleanTags(article.Tags); len(tags) > 0 {
		meta["tags"] = strings.Join(tags, ", ")
	}
	if article.ReadingTime > 0 {
		meta["reading_time"] = strconv.Itoa(article.ReadingTime)
	}
	if article.Reactions > 0 {
		meta["reactions"] = strconv.Itoa(article.Reactions)
	}
	if article.Comments > 0 {
		meta["comments"] = strconv.Itoa(article.Comments)
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// devtoCleanTags normalises the tag list and drops the empty entries dev.to
// occasionally leaves in it.
func devtoCleanTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		if tag = engine.CleanSpace(tag); tag != "" {
			out = append(out, tag)
		}
	}
	return out
}

// devtoClip truncates s to at most max runes, marking the cut.
func devtoClip(s string, max int) string {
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
