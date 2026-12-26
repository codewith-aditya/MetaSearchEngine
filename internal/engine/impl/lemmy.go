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

// lemmy searches a Lemmy instance through its public v3 API with
// type_=Posts. The response carries the post, its creator, its community and
// its vote counts in one object, so no follow-up call is needed.
//
// The instance is configurable (settings key `base_url`), because Lemmy is
// federated and any instance indexes the same network; lemmy.world is only the
// default.
type lemmy struct{ *engine.Base }

func init() {
	engine.Register("lemmy", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &lemmy{Base: engine.NewBase(cfg, engine.Info{
			Name:       "lemmy",
			Key:        "lemmy",
			Shortcut:   "ly",
			Categories: engine.JoinCategories("social media"),
			Paging:     true,
			MaxPage:    10,
			TimeRange:  true,
			Weight:     1.0,
		})}, nil
	})
}

const lemmyDefaultInstance = "https://lemmy.world"

// lemmyTimeRange maps the generic range onto the API's sort values: Lemmy has
// no date parameter, TopDay/TopWeek/TopMonth/TopYear are the equivalent filter.
var lemmyTimeRange = map[string]string{
	"day":   "TopDay",
	"week":  "TopWeek",
	"month": "TopMonth",
	"year":  "TopYear",
}

// lemmySearch is the subset of /api/v3/search the parser reads. The creator
// and community names are nested in this API build, but creator_name is still
// decoded because other versions return it flattened at the top of the item.
type lemmySearch struct {
	Posts []struct {
		Post struct {
			ID            int     `json:"id"`
			Name          string  `json:"name"`
			URL           *string `json:"url"`
			Body          *string `json:"body"`
			APID          string  `json:"ap_id"`
			Published     string  `json:"published"`
			ThumbnailURL  *string `json:"thumbnail_url"`
			NSFW          bool    `json:"nsfw"`
			EmbedTitle    string  `json:"embed_title"`
			EmbedDescript string  `json:"embed_description"`
		} `json:"post"`
		Creator struct {
			Name        string `json:"name"`
			DisplayName string `json:"display_name"`
			ActorID     string `json:"actor_id"`
		} `json:"creator"`
		CreatorName string `json:"creator_name"`
		Community   struct {
			Name    string `json:"name"`
			Title   string `json:"title"`
			ActorID string `json:"actor_id"`
		} `json:"community"`
		Counts struct {
			Score    int `json:"score"`
			Comments int `json:"comments"`
		} `json:"counts"`
	} `json:"posts"`
}

// instance returns the configured API base without a trailing slash.
func (l *lemmy) instance() string {
	base := strings.TrimSpace(l.Config().ExtraStr("base_url", lemmyDefaultInstance))
	if base == "" {
		base = lemmyDefaultInstance
	}
	return strings.TrimRight(base, "/")
}

func (l *lemmy) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	sort := engine.TimeRangeParam(q.TimeRange, lemmyTimeRange)
	if sort == "" {
		sort = "TopAll"
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("type_", "Posts")
	args.Set("sort", sort)
	args.Set("limit", "20")
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, l.instance()+"/api/v3/search?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (l *lemmy) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api lemmySearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("lemmy: parse error: %w", err)
	}

	// Prefer the instance that actually answered: it is the one that can serve
	// /post/<id> links for posts that carry no url of their own.
	base := l.instance()
	if u, err := url.Parse(resp.URL); err == nil && u.Host != "" {
		base = u.Scheme + "://" + u.Host
	}

	out := &engine.Results{}
	for _, item := range api.Posts {
		title := engine.CleanSpace(item.Post.Name)
		if title == "" {
			continue
		}

		// Link posts point at the submitted page, self posts at the
		// ActivityPub id; the local /post/<id> path is the last resort.
		link := ""
		if item.Post.URL != nil {
			link = strings.TrimSpace(*item.Post.URL)
		}
		if link == "" {
			link = strings.TrimSpace(item.Post.APID)
		}
		if link == "" && item.Post.ID > 0 {
			link = fmt.Sprintf("%s/post/%d", base, item.Post.ID)
		}
		link = engine.UnwrapSearchURL(engine.AbsURL(base, link))
		if !strings.HasPrefix(link, "http") {
			continue
		}

		author := engine.CleanSpace(item.CreatorName)
		if author == "" {
			author = engine.CleanSpace(engine.FirstNonEmpty(item.Creator.Name, item.Creator.DisplayName))
		}
		community := engine.CleanSpace(item.Community.Name)

		content := ""
		if item.Post.Body != nil {
			content = socialTruncate(engine.CleanSpace(*item.Post.Body), 320)
		}
		if content == "" {
			content = engine.CleanSpace(item.Post.EmbedDescript)
		}
		if content == "" {
			parts := make([]string, 0, 3)
			if community != "" {
				parts = append(parts, "c/"+community)
			}
			parts = append(parts, fmt.Sprintf("%d points", item.Counts.Score), fmt.Sprintf("%d comments", item.Counts.Comments))
			content = strings.Join(parts, " · ")
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: content,
			Metadata: map[string]string{
				"community": community,
				"author":    author,
				"score":     strconv.Itoa(item.Counts.Score),
				"comments":  strconv.Itoa(item.Counts.Comments),
			},
		}
		if item.Post.ThumbnailURL != nil {
			if thumb := strings.TrimSpace(*item.Post.ThumbnailURL); strings.HasPrefix(thumb, "http") {
				res.ThumbnailSrc = thumb
				res.ImgSrc = thumb
			}
		}
		if published := engine.ParseDate(item.Post.Published); published != nil {
			res.PublishedDate = published
		}
		out.Add(l.Info().Name, res)
	}

	return out, nil
}
