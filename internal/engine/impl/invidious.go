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

// invidious searches YouTube through an Invidious instance. Invidious is a
// front end that does the YouTube scrape itself; its /api/v1/search endpoint
// answers plain JSON, needs no key, no cookie and no browser, and one request
// returns a whole page of videos:
//
//	[{"type": "video", "title": "What is JSON? (Explained in 5 minutes)",
//	  "videoId": "cj3h3Fb10QY", "author": "Hostinger Academy",
//	  "lengthSeconds": 344, "viewCount": 268077, "published": 1672119768,
//	  "publishedText": "4 years ago", "description": "...",
//	  "videoThumbnails": [{"quality": "maxres", "url": "...", "width": 1280}]}]
//
// type is not always "video" - a mixed answer can carry "channel" or
// "playlist" entries - so the parser keeps only videos.
//
// The instance is a setting and not a constant, because no public Invidious
// host is permanent: of the ten hosts tried on 2026-12-27, six answered with
// 401/403/410 or not at all, and only invidious.materialio.us returned a full
// page (20 videos for "json", 49 kB, 0.6 s). Set `base_url:` to move to
// another instance without touching code.
//
// The link points at youtube.com instead of the instance: the instance is a
// search backend, and a result has to keep working after that instance is
// gone.
type invidious struct{ *engine.Base }

const (
	// invidiousDefaultBase is the instance verified on 2026-12-27.
	invidiousDefaultBase = "https://invidious.materialio.us"
	// invidiousPageSize is the number of videos the API returns per page; it
	// is the paging stride, not a parameter.
	invidiousPageSize = 20
	// invidiousWatchURL renders the video page from a videoId.
	invidiousWatchURL = "https://www.youtube.com/watch?v="
	// invidiousContentLimit caps the snippet, which can be a whole transcript.
	invidiousContentLimit = 300
	// invidiousTimeout outlives the 4 s default: a page is ~50 kB of JSON and
	// a cold instance spends seconds on the first YouTube scrape.
	invidiousTimeout = 8 * time.Second
)

func init() {
	engine.Register("invidious", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &invidious{Base: engine.NewBase(cfg, engine.Info{
			Name:       "invidious",
			Key:        "invidious",
			Shortcut:   "iv",
			Categories: engine.JoinCategories(models.CategoryVideos),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
			Timeout:    invidiousTimeout,
		})}, nil
	})
}

// invidiousVideo is one hit. The API returns more (authorThumbnails,
// authorUrl, subCountText, sortBy, liveNow, premium, isUpcoming); decoding only
// what a result row shows keeps the parser readable when new fields appear.
type invidiousVideo struct {
	Type          string `json:"type"`
	Title         string `json:"title"`
	VideoID       string `json:"videoId"`
	Author        string `json:"author"`
	LengthSeconds int    `json:"lengthSeconds"`
	ViewCount     int64  `json:"viewCount"`
	Published     int64  `json:"published"`
	PublishedText string `json:"publishedText"`
	Description   string `json:"description"`
	Thumbnails    []struct {
		Quality string `json:"quality"`
		URL     string `json:"url"`
	} `json:"videoThumbnails"`
}

func (i *invidious) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := i.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	// type=video drops channels and playlists from the answer.
	args.Set("type", "video")
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, invidiousBase(i.Config())+"/api/v1/search?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

// invidiousBase is the instance root, honouring the `base_url` setting. A bare
// host ("invidious.example.org") is accepted and gets the scheme it needs.
func invidiousBase(cfg config.EngineConfig) string {
	base := strings.TrimSuffix(strings.TrimSpace(cfg.ExtraStr("base_url", invidiousDefaultBase)), "/")
	if base == "" {
		return invidiousDefaultBase
	}
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		base = "https://" + base
	}
	return base
}

func (i *invidious) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var videos []invidiousVideo
	if err := json.Unmarshal(resp.Body, &videos); err != nil {
		// A failing instance answers {"error": "..."} instead of a list.
		var apiErr struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(resp.Body, &apiErr) == nil && apiErr.Error != "" {
			return nil, fmt.Errorf("invidious: %s", apiErr.Error)
		}
		return nil, fmt.Errorf("invidious: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, video := range videos {
		if video.Type != "" && video.Type != "video" {
			continue
		}
		title := engine.CleanSpace(video.Title)
		id := engine.CleanSpace(video.VideoID)
		if title == "" || id == "" {
			continue
		}

		out.Add(i.Info().Name, models.Result{
			URL:           invidiousWatchURL + id,
			Title:         title,
			Content:       invidiousContent(video),
			ThumbnailSrc:  invidiousThumbnail(video.Thumbnails),
			PublishedDate: invidiousDate(video.Published),
			Metadata:      invidiousMetadata(video),
		})
	}

	return out, nil
}

// invidiousThumbnail picks the smallest "good enough" still: high (hqdefault)
// is 480x360 and present for every video, while maxres is missing on older
// uploads and weighs 100 kB.
func invidiousThumbnail(thumbs []struct {
	Quality string `json:"quality"`
	URL     string `json:"url"`
}) string {
	preferred := []string{"high", "medium", "sddefault", "default"}
	for _, want := range preferred {
		for _, thumb := range thumbs {
			if thumb.Quality == want && thumb.URL != "" {
				return thumb.URL
			}
		}
	}
	for _, thumb := range thumbs {
		if thumb.URL != "" {
			return thumb.URL
		}
	}
	return ""
}

// invidiousContent renders "author · 1:02:40 · 268077 views · age · snippet".
func invidiousContent(video invidiousVideo) string {
	parts := make([]string, 0, 5)
	if v := engine.CleanSpace(video.Author); v != "" {
		parts = append(parts, v)
	}
	if v := invidiousLength(video.LengthSeconds); v != "" {
		parts = append(parts, v)
	}
	if video.ViewCount > 0 {
		parts = append(parts, strconv.FormatInt(video.ViewCount, 10)+" views")
	}
	if v := engine.CleanSpace(video.PublishedText); v != "" {
		parts = append(parts, v)
	}
	if v := invidiousClip(engine.CleanSpace(video.Description), invidiousContentLimit); v != "" {
		parts = append(parts, v)
	}
	return invidiousClip(strings.Join(parts, " · "), invidiousContentLimit)
}

// invidiousMetadata keeps the structured fields a video card can show.
func invidiousMetadata(video invidiousVideo) map[string]string {
	meta := map[string]string{}
	if v := engine.CleanSpace(video.Author); v != "" {
		meta["channel"] = v
	}
	if v := invidiousLength(video.LengthSeconds); v != "" {
		meta["length"] = v
	}
	if video.ViewCount > 0 {
		meta["views"] = strconv.FormatInt(video.ViewCount, 10)
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// invidiousLength renders a duration as "m:ss" or "h:mm:ss".
func invidiousLength(seconds int) string {
	if seconds <= 0 {
		return ""
	}
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, (seconds%3600)/60, seconds%60)
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

// invidiousDate converts the unix publication timestamp into a date.
func invidiousDate(published int64) *time.Time {
	if published <= 0 {
		return nil
	}
	utc := time.Unix(published, 0).UTC()
	return &utc
}

// invidiousClip bounds a snippet to a whole number of runes, cutting at a word
// boundary when one is close so a description does not end mid-word.
func invidiousClip(text string, limit int) string {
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
