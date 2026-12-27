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

// mixcloud searches Mixcloud, the platform for DJ mixes, radio shows and
// podcasts. Its public API answers key-free in one request:
//
//	GET /search/?q=jazz&type=cloudcast&limit=20
//	{"data": [{"key": "/JazzDiscover/top-new-smooth-jazz-…/",
//	           "url": "https://www.mixcloud.com/JazzDiscover/…/",
//	           "name": "Top Smooth Jazz (90 Mins of New Smooth Jazz Mix)",
//	           "audio_length": 5786, "play_count": 40074,
//	           "favorite_count": 317, "listener_count": 4491,
//	           "created_time": "2022-07-23T02:08:14Z",
//	           "user": {"name": "Jazz Discover", "username": "JazzDiscover"},
//	           "tags": [{"name": "Smooth jazz"}, {"name": "Jazz"}],
//	           "pictures": {"medium": "https://thumbnailer.mixcloud.com/…"}}],
//	 "paging": {"next": "https://api.mixcloud.com/search/?limit=20&offset=20…"}}
//
// A hit is a *mix*, not a track: the answer names the set and the DJ, and the
// length is the whole show. That is still the right shape for the music tab —
// a search for an artist surfaces mixes that play them, which no track
// catalogue indexes — but it is why the snippet leads with the uploader and
// carries the duration in hours.
//
// `type=cloudcast` is what the site's own search box sends; without it the API
// returns users and genres mixed into the same list.
type mixcloud struct{ *engine.Base }

const (
	// mixcloudSearchURL is the public search endpoint.
	mixcloudSearchURL = "https://api.mixcloud.com/search/"
	// mixcloudCloudcast is the result type: a mix or show, not a user or tag.
	mixcloudCloudcast = "cloudcast"
	// mixcloudPerPage is the page size. The API pages with an offset.
	mixcloudPerPage = 20
	// mixcloudMaxPage bounds the fan-out; every page is an 85 kB download.
	mixcloudMaxPage = 5
	// mixcloudSnippetRunes is the display budget, ellipsis included.
	mixcloudSnippetRunes = 300
	// mixcloudTagLimit is how many tags a snippet shows.
	mixcloudTagLimit = 3
	// mixcloudTimeout outlives the 4 s default: the search answered in 1.4 s
	// during the live check but ships ~85 kB per page.
	mixcloudTimeout = 8 * time.Second
)

func init() {
	engine.Register("mixcloud", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newMixcloudEngine(cfg), nil
	})
}

// newMixcloudEngine builds the engine with its default metadata; the test calls
// it directly so it asserts against the same Info the registry sees.
func newMixcloudEngine(cfg config.EngineConfig) *mixcloud {
	return &mixcloud{Base: engine.NewBase(cfg, engine.Info{
		Name:       "mixcloud",
		Key:        "mixcloud",
		Shortcut:   "mc",
		Categories: engine.JoinCategories(models.CategoryMusic),
		Paging:     true,
		MaxPage:    mixcloudMaxPage,
		Weight:     1.0,
		Timeout:    mixcloudTimeout,
	})}
}

// mixcloudAnswer is the envelope. The `paging` block that comes with it is not
// decoded: the next offset is derivable from the page number.
type mixcloudAnswer struct {
	Data []mixcloudCloudcastItem `json:"data"`
}

// mixcloudCloudcastItem is one hit.
type mixcloudCloudcastItem struct {
	Key           string `json:"key"`
	URL           string `json:"url"`
	Name          string `json:"name"`
	AudioLength   int    `json:"audio_length"`
	PlayCount     int    `json:"play_count"`
	FavoriteCount int    `json:"favorite_count"`
	ListenerCount int    `json:"listener_count"`
	CreatedTime   string `json:"created_time"`
	User          struct {
		Name     string `json:"name"`
		Username string `json:"username"`
	} `json:"user"`
	Tags []struct {
		Name string `json:"name"`
	} `json:"tags"`
	Pictures struct {
		Small     string `json:"small"`
		Thumbnail string `json:"thumbnail"`
		Medium    string `json:"medium"`
	} `json:"pictures"`
}

func (m *mixcloud) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := m.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", query)
	args.Set("type", mixcloudCloudcast)
	args.Set("limit", strconv.Itoa(mixcloudPerPage))
	// The search pages with an offset and defaults to 0, so page one asks for
	// nothing extra.
	if page > 1 {
		args.Set("offset", strconv.Itoa((page-1)*mixcloudPerPage))
	}

	req := netx.NewRequest(http.MethodGet, mixcloudSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (m *mixcloud) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer mixcloudAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("mixcloud: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, item := range answer.Data {
		name := engine.CleanSpace(item.Name)
		if name == "" {
			continue
		}
		// url is the canonical page; key is the host-relative path and only a
		// fallback.
		link := engine.CleanSpace(item.URL)
		if !strings.HasPrefix(link, "http") {
			if key := engine.CleanSpace(item.Key); key != "" {
				link = "https://www.mixcloud.com/" + strings.TrimPrefix(key, "/")
			}
		}
		if !strings.HasPrefix(link, "http") {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   name,
			Content: mixcloudClip(mixcloudContent(item), mixcloudSnippetRunes),
		}
		if image := engine.CleanSpace(engine.FirstNonEmpty(item.Pictures.Medium, item.Pictures.Thumbnail, item.Pictures.Small)); strings.HasPrefix(image, "http") {
			res.ThumbnailSrc = image
		}
		if published := engine.ParseDate(item.CreatedTime); published != nil {
			res.PublishedDate = published
		}
		if meta := mixcloudMeta(item); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(m.Info().Name, res)
	}

	return out, nil
}

// mixcloudContent renders "by Jazz Discover · 1h 36m · 40074 plays · Smooth
// jazz, Jazz, Acid jazz".
func mixcloudContent(item mixcloudCloudcastItem) string {
	parts := make([]string, 0, 4)
	if uploader := engine.CleanSpace(engine.FirstNonEmpty(item.User.Name, item.User.Username)); uploader != "" {
		parts = append(parts, "by "+uploader)
	}
	if length := mixcloudLength(item.AudioLength); length != "" {
		parts = append(parts, length)
	}
	if item.PlayCount > 0 {
		parts = append(parts, strconv.Itoa(item.PlayCount)+" plays")
	}
	if tags := mixcloudTags(item, mixcloudTagLimit); tags != "" {
		parts = append(parts, tags)
	}
	if len(parts) == 0 {
		return "mix on Mixcloud"
	}
	return strings.Join(parts, " · ")
}

// mixcloudLength renders the second duration for a mix: "1h 36m" once it runs
// past an hour, "48m" below that. 0 means the upload did not declare one.
func mixcloudLength(seconds int) string {
	if seconds <= 0 {
		return ""
	}
	hours := seconds / 3600
	minutes := (seconds % 3600) / 60
	if hours > 0 {
		return strconv.Itoa(hours) + "h " + strconv.Itoa(minutes) + "m"
	}
	if minutes > 0 {
		return strconv.Itoa(minutes) + "m"
	}
	return strconv.Itoa(seconds) + "s"
}

// mixcloudTags joins the first limit tag names.
func mixcloudTags(item mixcloudCloudcastItem, limit int) string {
	names := make([]string, 0, len(item.Tags))
	for _, tag := range item.Tags {
		if name := engine.CleanSpace(tag.Name); name != "" {
			names = append(names, name)
		}
		if limit > 0 && len(names) == limit {
			break
		}
	}
	return strings.Join(names, ", ")
}

// mixcloudMeta keeps the fields the snippet abbreviates.
func mixcloudMeta(item mixcloudCloudcastItem) map[string]string {
	meta := map[string]string{}
	if uploader := engine.CleanSpace(engine.FirstNonEmpty(item.User.Name, item.User.Username)); uploader != "" {
		meta["uploader"] = uploader
	}
	if length := mixcloudLength(item.AudioLength); length != "" {
		meta["length"] = length
	}
	if item.PlayCount > 0 {
		meta["plays"] = strconv.Itoa(item.PlayCount)
	}
	if item.FavoriteCount > 0 {
		meta["favorites"] = strconv.Itoa(item.FavoriteCount)
	}
	if tags := mixcloudTags(item, 0); tags != "" {
		meta["tags"] = tags
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// mixcloudClip truncates s to at most max runes, marking the cut.
func mixcloudClip(s string, max int) string {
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
