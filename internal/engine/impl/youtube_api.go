// SPDX-License-Identifier: AGPL-3.0-or-later

package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// youtubeAPI searches YouTube through the official Data API v3. It fills the
// videos and music categories next to the scraped `youtube_noapi` style
// engines, and unlike them it returns a stable `videoId` for every hit, so the
// watch URL and the embed URL need no parsing.
//
// Request shape (SearXNG's searx/engines/youtube_api.py):
//
//	GET https://www.googleapis.com/youtube/v3/search
//	    ?part=snippet&q=<query>&maxResults=20&key=<api_key>
//	    [&relevanceLanguage=<language>]
//
// Response shape:
//
//	{"items":[{"kind":"youtube#searchResult","id":{"kind":"youtube#video",
//	  "videoId":"dQw4w9WgXcQ"},
//	  "snippet":{"publishedAt":"2024-05-06T09:00:00Z",
//	    "channelId":"...","title":"...","description":"...",
//	    "thumbnails":{"default":{...},"medium":{...},"high":{"url":"https://i.ytimg.com/..."}},
//	    "channelTitle":"...","liveBroadcastContent":"none"}}],
//	 "nextPageToken":"...","pageInfo":{"totalResults":1000000,"resultsPerPage":20}}
//
// A request without a key never reaches the results: the API answers
// {"error":{"code":403,"message":"...","errors":[{"reason":"..."}]}}, which the
// parser reports with the API's own wording.
//
// The API has no offset paging — page 2 needs a page token the engine does not
// keep — so paging stays off, exactly as in the Python engine.
type youtubeAPI struct {
	*engine.Base

	apiKey string
}

const (
	// youtubeAPISearchURL is the search endpoint.
	youtubeAPISearchURL = "https://www.googleapis.com/youtube/v3/search"
	// youtubeAPIWatchURL builds a watch page from a video id.
	youtubeAPIWatchURL = "https://www.youtube.com/watch?v="
	// youtubeAPIEmbedURL builds the privacy preserving embed.
	youtubeAPIEmbedURL = "https://www.youtube-nocookie.com/embed/"
	// youtubeAPIPerPage is the requested page size (the API maximum).
	youtubeAPIPerPage = 20
	// youtubeAPISnippet caps the description shown under the title.
	youtubeAPISnippet = 300
)

func init() {
	engine.Register("youtube_api", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newYouTubeAPI(cfg)
	})
}

// newYouTubeAPI validates the settings entry: without a key the API answers 403,
// so a missing key fails at start-up instead of on every query.
func newYouTubeAPI(cfg config.EngineConfig) (*youtubeAPI, error) {
	key := strings.TrimSpace(cfg.ExtraStr("api_key", ""))
	if key == "" {
		return nil, fmt.Errorf("youtube_api: option %q is required (Google API key with the YouTube Data API v3 enabled)", "api_key")
	}
	return &youtubeAPI{
		Base: engine.NewBase(cfg, engine.Info{
			Name:       "youtube_api",
			Key:        "youtube_api",
			Shortcut:   "yta",
			Categories: engine.JoinCategories(models.CategoryVideos, models.CategoryMusic),
			Paging:     false,
			MaxPage:    1,
			Language:   true,
			Weight:     1.0,
		}),
		apiKey: key,
	}, nil
}

// youtubeAPIAnswer is the response envelope.
type youtubeAPIAnswer struct {
	Error *youtubeAPIError `json:"error"`
	Items []youtubeAPIItem `json:"items"`
}

// youtubeAPIError is the standard Google error envelope.
type youtubeAPIError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Errors  []struct {
		Message string `json:"message"`
		Domain  string `json:"domain"`
		Reason  string `json:"reason"`
	} `json:"errors"`
}

// youtubeAPIItem is one search hit. `id` is a video, channel or playlist
// reference: only the video form carries the videoId this engine needs.
type youtubeAPIItem struct {
	Kind string `json:"kind"`
	ID   struct {
		Kind    string `json:"kind"`
		VideoID string `json:"videoId"`
	} `json:"id"`
	Snippet struct {
		PublishedAt          string `json:"publishedAt"`
		ChannelID            string `json:"channelId"`
		Title                string `json:"title"`
		Description          string `json:"description"`
		ChannelTitle         string `json:"channelTitle"`
		LiveBroadcastContent string `json:"liveBroadcastContent"`
		Thumbnails           struct {
			Default youtubeAPIThumb `json:"default"`
			Medium  youtubeAPIThumb `json:"medium"`
			High    youtubeAPIThumb `json:"high"`
		} `json:"thumbnails"`
	} `json:"snippet"`
}

// youtubeAPIThumb is one thumbnail size.
type youtubeAPIThumb struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (y *youtubeAPI) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}
	if q.PageNo > 1 {
		// No page token is kept between requests, so page 2 would repeat page 1.
		return nil, nil
	}

	args := url.Values{}
	args.Set("part", "snippet")
	args.Set("q", text)
	args.Set("maxResults", fmt.Sprint(youtubeAPIPerPage))
	args.Set("type", "video")
	args.Set("key", y.apiKey)
	if lang := youtubeAPILanguage(q.Language); lang != "" {
		args.Set("relevanceLanguage", lang)
	}

	req := netx.NewRequest(http.MethodGet, youtubeAPISearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (y *youtubeAPI) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer youtubeAPIAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("youtube_api: parse error: %w", err)
	}
	if answer.Error != nil {
		message := engine.CleanSpace(answer.Error.Message)
		for _, item := range answer.Error.Errors {
			if reason := engine.CleanSpace(item.Reason); reason != "" {
				message = strings.TrimSpace(message + " (" + reason + ")")
				break
			}
		}
		return nil, fmt.Errorf("youtube_api: API error %d: %s", answer.Error.Code, message)
	}

	out := &engine.Results{}
	for _, item := range answer.Items {
		videoid := strings.TrimSpace(item.ID.VideoID)
		if videoid == "" {
			// Channels and playlists have no videoId: they are not videos.
			continue
		}
		title := engine.CleanSpace(item.Snippet.Title)
		if title == "" {
			continue
		}
		thumb := engine.FirstNonEmpty(
			item.Snippet.Thumbnails.High.URL,
			item.Snippet.Thumbnails.Medium.URL,
			item.Snippet.Thumbnails.Default.URL,
		)

		res := models.Result{
			URL:           youtubeAPIWatchURL + url.QueryEscape(videoid),
			Title:         title,
			Content:       youtubeAPIClip(engine.CleanSpace(item.Snippet.Description), youtubeAPISnippet),
			Engine:        y.Info().Name,
			ThumbnailSrc:  thumb,
			IFrameSrc:     youtubeAPIEmbedURL + url.QueryEscape(videoid),
			PublishedDate: youTubeAPIDate(item.Snippet.PublishedAt),
		}
		meta := map[string]string{"video_id": videoid}
		if channel := engine.CleanSpace(item.Snippet.ChannelTitle); channel != "" {
			meta["channel"] = channel
		}
		if item.Snippet.ChannelID != "" {
			meta["channel_id"] = item.Snippet.ChannelID
		}
		if live := item.Snippet.LiveBroadcastContent; live != "" && live != "none" {
			meta["live"] = live
		}
		res.Metadata = meta
		out.Add(y.Info().Name, res)
	}
	return out, nil
}

// youtubeAPILanguage reduces a locale to the two letter code the relevance
// parameter takes ("de-DE" -> "de"). "auto"/"all" leave the API default.
func youtubeAPILanguage(language string) string {
	language = strings.TrimSpace(language)
	if language == "" || language == "auto" || language == "all" {
		return ""
	}
	return strings.ToLower(strings.SplitN(language, "-", 2)[0])
}

// youTubeAPIDate parses the ISO 8601 timestamp of a snippet.
func youTubeAPIDate(value string) *time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		utc := t.UTC()
		return &utc
	}
	return engine.ParseDate(value)
}

// youtubeAPIClip truncates on rune boundaries; the ellipsis counts against the
// budget.
func youtubeAPIClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	if limit == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:limit-1])) + "…"
}
