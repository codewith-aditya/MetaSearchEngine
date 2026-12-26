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

// discourse searches a Discourse forum through the JSON endpoint its own search
// page uses. Nothing is gated: search.json answers anonymous clients with the
// matching posts, their topics, users, categories and tags in one payload, so a
// hit resolves without a follow-up request.
//
// The instance is configurable (settings key `base_url`), because Discourse
// powers thousands of independent forums; meta.discourse.org is only the
// default. Links are built against the host that answered, so a mirrored
// instance still produces resolvable URLs.
//
// The payload is two parallel arrays: posts[] carry the matched text (blurb),
// author, likes and created_at, topics[] the title and slug. A post is linked as
// /t/<slug>/<topic_id>/<post_number>, which lands on the exact reply rather than
// the top of the thread.
type discourse struct{ *engine.Base }

const (
	// discourseDefaultHost is the forum used when the settings say nothing.
	discourseDefaultHost = "https://meta.discourse.org"
	// discourseSearchPath is the JSON endpoint behind /search.
	discourseSearchPath = "/search.json"
	// discourseSnippetRunes is the display budget, ellipsis included.
	discourseSnippetRunes = 300
)

func init() {
	engine.Register("discourse", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newDiscourseEngine(cfg), nil
	})
}

// newDiscourseEngine builds the engine with its default metadata. The test calls
// it directly, so it asserts the same Info the registry serves.
func newDiscourseEngine(cfg config.EngineConfig) *discourse {
	return &discourse{Base: engine.NewBase(cfg, engine.Info{
		Name:       "discourse",
		Key:        "discourse",
		Shortcut:   "dc",
		Categories: engine.JoinCategories(models.CategorySocialMedia),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

// discourseHost returns the configured forum without a trailing slash.
func (d *discourse) discourseHost() string {
	host := strings.TrimSpace(d.Config().ExtraStr("base_url", discourseDefaultHost))
	if host == "" {
		host = discourseDefaultHost
	}
	return strings.TrimRight(host, "/")
}

// discourseSearch is the subset of the answer the parser reads. users,
// categories, tags and grouped_search_result are dropped: nothing in the result
// list needs them.
type discourseSearch struct {
	Posts  []discoursePost  `json:"posts"`
	Topics []discourseTopic `json:"topics"`
}

// discoursePost is one matched post. blurb arrives with the surrounding text
// trimmed and an ellipsis marker, so it is used as the snippet verbatim.
type discoursePost struct {
	ID         int    `json:"id"`
	TopicID    int    `json:"topic_id"`
	PostNumber int    `json:"post_number"`
	Username   string `json:"username"`
	Name       string `json:"name"`
	CreatedAt  string `json:"created_at"`
	Blurb      string `json:"blurb"`
	LikeCount  int    `json:"like_count"`
}

// discourseTopic carries the headline a post is filed under.
type discourseTopic struct {
	ID         int    `json:"id"`
	Slug       string `json:"slug"`
	Title      string `json:"title"`
	PostsCount int    `json:"posts_count"`
	ReplyCount int    `json:"reply_count"`
}

func (d *discourse) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// search.json answers one page of hits; ?page=2 comes back empty, so the
	// engine does not advertise paging.
	if q.PageNo > 1 {
		return nil, nil
	}
	if strings.TrimSpace(q.Query) == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)

	req := netx.NewRequest(http.MethodGet, d.discourseHost()+discourseSearchPath+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (d *discourse) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer discourseSearch
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("discourse: parse error: %w", err)
	}

	// Prefer the instance that actually answered, so relative links resolve
	// against the forum that served them.
	base := d.discourseHost()
	if u, err := url.Parse(resp.URL); err == nil && u.Host != "" {
		base = u.Scheme + "://" + u.Host
	}

	topics := make(map[int]discourseTopic, len(answer.Topics))
	for _, topic := range answer.Topics {
		topics[topic.ID] = topic
	}

	out := &engine.Results{}
	for _, post := range answer.Posts {
		topic, ok := topics[post.TopicID]
		title := engine.CleanSpace(topic.Title)
		if !ok || title == "" {
			// Without the topic block there is no headline to show; a bare link
			// would be untitled noise, so the hit is dropped.
			continue
		}
		link := discoursePostURL(base, topic, post)
		if !strings.HasPrefix(link, "http") {
			continue
		}

		res := models.Result{
			URL:      link,
			Title:    title,
			Content:  discourseClip(discourseContent(post, topic), discourseSnippetRunes),
			Metadata: discourseMeta(post, topic),
		}
		if published := discourseDate(post.CreatedAt); published != nil {
			res.PublishedDate = published
		}
		out.Add(d.Info().Name, res)
	}

	return out, nil
}

// discoursePostURL builds the permalink of a single reply.
func discoursePostURL(base string, topic discourseTopic, post discoursePost) string {
	slug := strings.TrimSpace(topic.Slug)
	if slug == "" {
		// Old threads can arrive without a slug: /t/<id> still resolves.
		return fmt.Sprintf("%s/t/%d/%d", base, topic.ID, post.PostNumber)
	}
	return fmt.Sprintf("%s/t/%s/%d/%d", base, url.PathEscape(slug), topic.ID, post.PostNumber)
}

// discourseContent uses the matched text; a post whose blurb is empty (an image
// only reply, a one word answer) falls back to its counters so the snippet is
// never blank.
func discourseContent(post discoursePost, topic discourseTopic) string {
	if blurb := engine.CleanSpace(post.Blurb); blurb != "" {
		return blurb
	}
	parts := make([]string, 0, 3)
	if post.Username != "" {
		parts = append(parts, "by "+engine.CleanSpace(post.Username))
	}
	if topic.PostsCount > 0 {
		parts = append(parts, strconv.Itoa(topic.PostsCount)+" posts")
	}
	if post.LikeCount > 0 {
		parts = append(parts, strconv.Itoa(post.LikeCount)+" likes")
	}
	return strings.Join(parts, " · ")
}

// discourseMeta keeps the forum specific numbers next to the headline.
func discourseMeta(post discoursePost, topic discourseTopic) map[string]string {
	meta := map[string]string{}
	if author := engine.CleanSpace(engine.FirstNonEmpty(post.Username, post.Name)); author != "" {
		meta["author"] = author
	}
	if post.PostNumber > 0 {
		meta["post"] = strconv.Itoa(post.PostNumber)
	}
	if topic.ID > 0 {
		meta["topic"] = strconv.Itoa(topic.ID)
	}
	if topic.PostsCount > 0 {
		meta["posts"] = strconv.Itoa(topic.PostsCount)
	}
	if post.LikeCount > 0 {
		meta["likes"] = strconv.Itoa(post.LikeCount)
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// discourseDate parses the ISO timestamp Discourse emits, which carries
// fractional seconds ("2018-03-21T18:17:47.977Z") and therefore needs
// RFC3339Nano after ParseDate's whole-second layouts fail.
func discourseDate(value string) *time.Time {
	value = engine.CleanSpace(value)
	if value == "" {
		return nil
	}
	if date := engine.ParseDate(value); date != nil {
		return date
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		utc := t.UTC()
		return &utc
	}
	return nil
}

// discourseClip truncates s to at most max runes, marking the cut.
func discourseClip(s string, max int) string {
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
