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

// reddit reads Reddit's public listing API (search.json). Every child of the
// listing is a `t3` link to a thread: the parser uses the thread permalink as
// the result URL, because the discussion is what a social media tab is for,
// and keeps the submitted link in the snippet and metadata.
//
// Two caveats are worth knowing:
//
//   - Reddit answers 403 "Blocked" to datacenter addresses no matter which
//     User-Agent is sent. A descriptive agent is still set, as Reddit asks for
//     one, but it does not lift the block; the engine is therefore disabled by
//     default in settings.yml and reports ErrBlocked when it happens.
//   - /search.json has no offset parameter: page 2 is only reachable with the
//     `after` fullname of the last item of page 1, which a stateless Request
//     cannot know. Paging is advertised as unsupported and the engine opts out
//     of page > 1.
type reddit struct{ *engine.Base }

func init() {
	engine.Register("reddit", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &reddit{Base: engine.NewBase(cfg, engine.Info{
			Name:       "reddit",
			Key:        "reddit",
			Shortcut:   "re",
			Categories: engine.JoinCategories("social media"),
			Paging:     false,
			MaxPage:    1,
			Weight:     1.0,
		})}, nil
	})
}

const (
	redditBase      = "https://www.reddit.com"
	redditSearchURL = redditBase + "/search.json"
	// redditUserAgent follows Reddit's recommended descriptive shape; a bare
	// browser string gets the same 403 as this one.
	redditUserAgent = "metasucherengine:metasearch:v0.2 (metasearch engine)"
)

// redditListing is the subset of a Listing the engine reads.
type redditListing struct {
	Data struct {
		// After is the fullname ("t3_abc123") of the next page, documented here
		// because paging would need it and Request cannot reach it.
		After    string `json:"after"`
		Children []struct {
			Data struct {
				Title                 string  `json:"title"`
				Permalink             string  `json:"permalink"`
				URL                   string  `json:"url"`
				Selftext              string  `json:"selftext"`
				SubredditNamePrefixed string  `json:"subreddit_name_prefixed"`
				CreatedUTC            float64 `json:"created_utc"`
				Score                 int     `json:"score"`
				NumComments           int     `json:"num_comments"`
				Thumbnail             string  `json:"thumbnail"`
			} `json:"data"`
		} `json:"children"`
	} `json:"data"`
}

func (r *reddit) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > 1 {
		// No offset parameter and no way to carry the `after` token between
		// calls: opt out instead of serving page 1 under a page 2 label.
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("limit", "25")
	args.Set("sort", "relevance")
	// raw_json=1 keeps "&", "<" and ">" as themselves instead of returning
	// them HTML-escaped inside the JSON strings.
	args.Set("raw_json", "1")

	req := netx.NewRequest(http.MethodGet, redditSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("User-Agent", redditUserAgent)
	return req, nil
}

func (r *reddit) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	body := strings.TrimSpace(resp.Text())
	lower := strings.ToLower(body)
	// The block wall is HTML served with 403, which netx already turns into an
	// error; the body check keeps a stray 200 page from looking like a parse
	// failure.
	if strings.Contains(lower, "blocked by network security") || strings.Contains(lower, "whoa there") {
		return nil, fmt.Errorf("reddit: blocked by network security")
	}

	var api redditListing
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		if strings.HasPrefix(lower, "<") {
			return nil, fmt.Errorf("reddit: HTML instead of JSON (blocked)")
		}
		return nil, fmt.Errorf("reddit: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, child := range api.Data.Children {
		data := child.Data
		title := engine.CleanSpace(engine.Unescape(data.Title))
		if title == "" {
			continue
		}

		thread := engine.UnwrapSearchURL(engine.AbsURL(redditBase, data.Permalink))
		if thread == "" {
			thread = engine.UnwrapSearchURL(engine.AbsURL(redditBase, data.URL))
		}
		if !strings.HasPrefix(thread, "http") {
			continue
		}

		content := socialTruncate(engine.CleanSpace(engine.Unescape(data.Selftext)), 320)
		if content == "" {
			// Link posts have no text of their own: describe them instead of
			// emitting an empty snippet.
			parts := make([]string, 0, 4)
			if host := redditLinkHost(data.URL); host != "" {
				parts = append(parts, host)
			}
			if data.SubredditNamePrefixed != "" {
				parts = append(parts, data.SubredditNamePrefixed)
			}
			parts = append(parts, fmt.Sprintf("%d points", data.Score), fmt.Sprintf("%d comments", data.NumComments))
			content = strings.Join(parts, " · ")
		}

		res := models.Result{
			URL:     thread,
			Title:   title,
			Content: content,
			Metadata: map[string]string{
				"subreddit": data.SubredditNamePrefixed,
				"score":     strconv.Itoa(data.Score),
				"comments":  strconv.Itoa(data.NumComments),
			},
		}
		if link := engine.UnwrapSearchURL(engine.AbsURL(redditBase, data.URL)); link != thread && strings.HasPrefix(link, "http") {
			res.Metadata["link"] = link
		}
		if data.CreatedUTC > 0 {
			seconds := int64(data.CreatedUTC)
			published := time.Unix(seconds, int64((data.CreatedUTC-float64(seconds))*1e9)).UTC()
			res.PublishedDate = &published
		}
		// "self", "default" and "nsfw" are placeholders, not URLs.
		if thumb := strings.TrimSpace(engine.Unescape(data.Thumbnail)); strings.HasPrefix(thumb, "http") {
			res.ThumbnailSrc = thumb
			res.ImgSrc = thumb
		}
		out.Add(r.Info().Name, res)
	}

	return out, nil
}

// redditLinkHost returns the host of an external submission link, or "" when
// the link is a reddit thread (self post) or unparsable.
func redditLinkHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if host == "reddit.com" || strings.HasSuffix(host, ".reddit.com") {
		return ""
	}
	return host
}

// socialTruncate shortens s to at most max runes and marks the cut with an
// ellipsis. Rune aware, so a multibyte character is never split in half.
func socialTruncate(s string, max int) string {
	if max <= 0 {
		return ""
	}
	count := 0
	for i := range s {
		if count == max {
			return strings.TrimSpace(s[:i]) + "…"
		}
		count++
	}
	return s
}
