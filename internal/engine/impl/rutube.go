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

// rutube searches Rutube, the Russian video platform, through the search API
// its own site calls. No key, one request, 20 videos per page:
//
//	{"count": 100, "has_next": true, "current_page": 1,
//	 "results": [{"id": "d8bf5fa4b988...", "title": "Что такое JSON",
//	  "description": "JSON (JavaScript Object Notation) — ...",
//	  "author": {"id": 41002751, "name": "Академия top"},
//	  "category": {"name": "Обучение"}, "hits": 927,
//	  "thumbnail_url": "https://pic.rtbcdn.ru/video/2025-05-27/...jpg",
//	  "created_ts": "2025-05-27T15:13:15", "duration": 698,
//	  "video_url": "https://rutube.ru/video/d8bf5fa4b988.../",
//	  "embed_url": "https://rutube.ru/play/embed/d8bf5fa4b988..."}]}
//
// video_url is absolute and always ends in a slash, so the parser keeps it as
// given. `duration` is in seconds while created_ts is a local timestamp without
// a zone ("2025-05-27T15:13:15"), which is why the shared date parser is
// enough here. Paging is native: limit/page are ordinary parameters and page 2
// answers a different set (verified on 2026-12-27: 20 videos for "json" in
// 51 kB, page 2 in 48 kB, 20 for "golang" in 60 kB).
type rutube struct{ *engine.Base }

const (
	// rutubeSearchURL is the video search endpoint.
	rutubeSearchURL = "https://rutube.ru/api/search/video/"
	// rutubePageSize is the number of hits requested per page.
	rutubePageSize = 20
	// rutubeContentLimit caps the description, which often repeats the video
	// outline, and the whole snippet.
	rutubeContentLimit = 300
	// rutubeTimeout outlives the 4 s default: one page is ~51 kB and the host
	// is in Russia.
	rutubeTimeout = 8 * time.Second
)

func init() {
	engine.Register("rutube", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &rutube{Base: engine.NewBase(cfg, engine.Info{
			Name:       "rutube",
			Key:        "rutube",
			Shortcut:   "rt",
			Categories: engine.JoinCategories(models.CategoryVideos),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
			Timeout:    rutubeTimeout,
		})}, nil
	})
}

// rutubeAnswer is the envelope: count is the number of hits the platform is
// willing to page through, not the size of results.
type rutubeAnswer struct {
	Count       int           `json:"count"`
	HasNext     bool          `json:"has_next"`
	CurrentPage int           `json:"current_page"`
	Results     []rutubeVideo `json:"results"`
}

// rutubeVideo is one hit. The payload also carries action_reason, category,
// feed_name, feed_url, embed_url, publication_ts, last_update_ts, is_hidden and
// the live fields; only what a result row shows is decoded.
type rutubeVideo struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Author      struct {
		Name string `json:"name"`
	} `json:"author"`
	Hits         int64  `json:"hits"`
	ThumbnailURL string `json:"thumbnail_url"`
	CreatedTS    string `json:"created_ts"`
	Duration     int    `json:"duration"`
	VideoURL     string `json:"video_url"`
	IsLivestream bool   `json:"is_livestream"`
}

func (r *rutube) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := r.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("query", q.Query)
	args.Set("limit", strconv.Itoa(rutubePageSize))
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, rutubeSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (r *rutube) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api rutubeAnswer
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("rutube: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, video := range api.Results {
		title := engine.CleanSpace(video.Title)
		link := rutubeLink(video)
		if title == "" || link == "" {
			continue
		}

		out.Add(r.Info().Name, models.Result{
			URL:           link,
			Title:         title,
			Content:       rutubeContent(video),
			ThumbnailSrc:  rutubeURL(video.ThumbnailURL),
			PublishedDate: engine.ParseDate(video.CreatedTS),
			Metadata:      rutubeMetadata(video),
		})
	}

	return out, nil
}

// rutubeLink keeps the absolute page the API reports and falls back to the
// /video/<id>/ pattern when a hit carries no URL of its own.
func rutubeLink(video rutubeVideo) string {
	raw := strings.TrimSpace(video.VideoURL)
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw
	}
	if id := engine.CleanSpace(video.ID); id != "" {
		return "https://rutube.ru/video/" + id + "/"
	}
	return ""
}

// rutubeURL normalises a thumbnail URL and drops anything unusable.
func rutubeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return ""
	}
	return raw
}

// rutubeContent renders "channel · 11:38 · 927 views · snippet".
func rutubeContent(video rutubeVideo) string {
	parts := make([]string, 0, 4)
	if v := engine.CleanSpace(video.Author.Name); v != "" {
		parts = append(parts, v)
	}
	if v := rutubeLength(video.Duration); v != "" {
		parts = append(parts, v)
	}
	if video.Hits > 0 {
		parts = append(parts, strconv.FormatInt(video.Hits, 10)+" views")
	}
	if v := rutubeClip(engine.CleanSpace(video.Description), rutubeContentLimit); v != "" {
		parts = append(parts, v)
	}
	return rutubeClip(strings.Join(parts, " · "), rutubeContentLimit)
}

// rutubeMetadata keeps the structured fields a video card can show.
func rutubeMetadata(video rutubeVideo) map[string]string {
	meta := map[string]string{}
	if v := engine.CleanSpace(video.Author.Name); v != "" {
		meta["channel"] = v
	}
	if v := rutubeLength(video.Duration); v != "" {
		meta["length"] = v
	}
	if video.Hits > 0 {
		meta["views"] = strconv.FormatInt(video.Hits, 10)
	}
	if video.IsLivestream {
		meta["live"] = "true"
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// rutubeLength renders a duration as "m:ss" or "h:mm:ss".
func rutubeLength(seconds int) string {
	if seconds <= 0 {
		return ""
	}
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, (seconds%3600)/60, seconds%60)
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

// rutubeClip bounds a snippet to a whole number of runes, cutting at a word
// boundary when one is close.
func rutubeClip(text string, limit int) string {
	runes := []rune(text)
	if limit <= 0 || len(runes) <= limit {
		return text
	}
	cut := runes[:limit]
	for i := len(cut) - 1; i > limit-40 && i > 0; i-- {
		if cut[i] == ' ' {
			cut = cut[:i]
			break
		}
	}
	return strings.TrimSpace(string(cut)) + "…"
}
