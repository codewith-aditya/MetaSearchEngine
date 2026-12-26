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

// hackernews queries Hacker News through Algolia's JSON search API. Two
// details of that API matter here:
//
//   - a hit with url == null is an "Ask HN"/text post, whose permalink lives on
//     news.ycombinator.com/item?id=<objectID>;
//   - a hit can be a comment, which has no title and no url of its own but
//     carries story_title/story_id, so it is linked to its discussion.
//
// A time range switches the endpoint to search_by_date, which is the only way
// to ask Algolia for "newer than X" (numericFilters=created_at_i>epoch).
type hackernews struct{ *engine.Base }

const (
	hnAPIBase      = "https://hn.algolia.com/api/v1"
	hnItemBase     = "https://news.ycombinator.com/item?id="
	hnHitsPerPage  = 20
	hnSnippetRunes = 300
)

func init() {
	engine.Register("hackernews", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &hackernews{Base: engine.NewBase(cfg, engine.Info{
			Name:       "hackernews",
			Key:        "hackernews",
			Shortcut:   "hn",
			Categories: engine.JoinCategories("it", "news"),
			Paging:     true,
			MaxPage:    10,
			TimeRange:  true,
			Weight:     1.0,
		})}, nil
	})
}

// hnHit is the subset of an Algolia hit the engine reads. points and
// num_comments are null on comment hits, hence the pointers.
type hnHit struct {
	ObjectID    string `json:"objectID"`
	Title       string `json:"title"`
	StoryTitle  string `json:"story_title"`
	URL         string `json:"url"`
	StoryText   string `json:"story_text"`
	CommentText string `json:"comment_text"`
	Author      string `json:"author"`
	Points      *int   `json:"points"`
	NumComments *int   `json:"num_comments"`
	CreatedAt   string `json:"created_at"`
	CreatedAtI  int64  `json:"created_at_i"`
	StoryID     int64  `json:"story_id"`
}

// hnResponse is the Algolia envelope; message is only set on errors.
type hnResponse struct {
	Hits    []hnHit `json:"hits"`
	NbHits  int     `json:"nbHits"`
	NbPages int     `json:"nbPages"`
	Page    int     `json:"page"`
	Message string  `json:"message"`
}

// hnTimeWindow maps the generic time range to the numericFilters lookback.
var hnTimeWindow = map[string]time.Duration{
	models.TimeRangeDay:   24 * time.Hour,
	models.TimeRangeWeek:  7 * 24 * time.Hour,
	models.TimeRangeMonth: 31 * 24 * time.Hour,
	models.TimeRangeYear:  365 * 24 * time.Hour,
}

// hnSince returns the created_at_i lower bound for a time range, 0 when the
// query has none.
func hnSince(timeRange string) int64 {
	window, ok := hnTimeWindow[timeRange]
	if !ok || window <= 0 {
		return 0
	}
	return time.Now().Add(-window).Unix()
}

func (h *hackernews) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}

	endpoint := hnAPIBase + "/search"
	args := url.Values{}
	args.Set("query", q.Query)
	args.Set("page", strconv.Itoa(page-1))
	args.Set("hitsPerPage", strconv.Itoa(hnHitsPerPage))

	if since := hnSince(q.TimeRange); since > 0 {
		endpoint = hnAPIBase + "/search_by_date"
		args.Set("numericFilters", fmt.Sprintf("created_at_i>%d", since))
	}

	req := netx.NewRequest(http.MethodGet, endpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (h *hackernews) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api hnResponse
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("hackernews: parse error: %w", err)
	}
	if api.Message != "" {
		return nil, fmt.Errorf("hackernews: %s", api.Message)
	}

	out := &engine.Results{}
	for _, hit := range api.Hits {
		title, link, text := hnHitTarget(hit)
		if title == "" || link == "" {
			continue
		}
		link = engine.UnwrapSearchURL(engine.AbsURL("https://news.ycombinator.com", link))
		if !strings.HasPrefix(link, "http") {
			continue
		}

		res := models.Result{
			URL:           link,
			Title:         title,
			Content:       hnSnippet(hit, text),
			PublishedDate: hnPublished(hit),
		}
		if meta := hnMeta(hit); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(h.Info().Name, res)
	}

	return out, nil
}

// hnHitTarget resolves a hit into its title, its result URL and the HTML
// fragment used for the snippet. Comment hits fall back to the thread they
// belong to.
func hnHitTarget(hit hnHit) (title, link, text string) {
	switch {
	case hit.Title != "":
		title = engine.CleanSpace(engine.Unescape(hit.Title))
		text = hit.StoryText
		link = engine.CleanSpace(hit.URL)
		if link == "" {
			link = hnItemBase + hit.ObjectID
		}
	case hit.StoryTitle != "":
		title = engine.CleanSpace(engine.Unescape(hit.StoryTitle))
		text = hit.CommentText
		switch {
		case hit.StoryID > 0:
			link = hnItemBase + strconv.FormatInt(hit.StoryID, 10)
		case hit.ObjectID != "":
			link = hnItemBase + hit.ObjectID
		}
	}
	return title, link, text
}

// hnSnippet builds the result content: score, author and the post/comment body
// when the API ships one.
func hnSnippet(hit hnHit, text string) string {
	parts := make([]string, 0, 4)
	if hit.Points != nil {
		parts = append(parts, strconv.Itoa(*hit.Points)+" points")
	}
	if hit.NumComments != nil {
		parts = append(parts, strconv.Itoa(*hit.NumComments)+" comments")
	}
	if hit.Author != "" {
		parts = append(parts, "by "+engine.CleanSpace(hit.Author))
	}
	if body := hnClip(hnPlainText(text), hnSnippetRunes); body != "" {
		parts = append(parts, body)
	}
	return strings.Join(parts, " · ")
}

// hnPlainText flattens the HTML fragments story_text/comment_text contain
// ("<p>", entities such as &#x27;) into a single line of plain text.
func hnPlainText(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	return engine.Text(engine.ParseHTML([]byte("<div>" + raw + "</div>")))
}

// hnClip truncates s to at most max runes, marking the cut.
func hnClip(s string, max int) string {
	s = engine.CleanSpace(s)
	if max <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return strings.TrimSpace(string(runes[:max])) + "…"
}

// hnPublished prefers the RFC3339 created_at and falls back to the epoch.
func hnPublished(hit hnHit) *time.Time {
	if date := engine.ParseDate(hit.CreatedAt); date != nil {
		return date
	}
	if hit.CreatedAtI > 0 {
		utc := time.Unix(hit.CreatedAtI, 0).UTC()
		return &utc
	}
	return nil
}

// hnMeta keeps the HN specific numbers around for the UI.
func hnMeta(hit hnHit) map[string]string {
	meta := map[string]string{}
	if hit.Author != "" {
		meta["author"] = hit.Author
	}
	if hit.ObjectID != "" {
		meta["hn_id"] = hit.ObjectID
	}
	if hit.Points != nil {
		meta["points"] = strconv.Itoa(*hit.Points)
	}
	if hit.NumComments != nil {
		meta["comments"] = strconv.Itoa(*hit.NumComments)
	}
	return meta
}
