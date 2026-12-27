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

// bitchute searches the video catalogue of BitChute, the independent video
// host that distributes its files over WebTorrent. The search page itself is a
// JavaScript shell of 7.5 kB with no results in the markup, but the call it
// makes is a small JSON endpoint of the public API:
//
//	POST https://api.bitchute.com/api/beta/search2/videos
//	{"query": "json", "offset": 0, "limit": 20}
//	{"videos": [{"video_id": "qIiF3H7Ci61h",
//	   "video_name": "C# Expert OOP - Lecture 6: How to Dynamically Save/Load Objects with JSON",
//	   "duration": "1:56:02", "video_url": "/video/qIiF3H7Ci61h/",
//	   "thumbnail_url": "https://static-3.bitchute.com/live/cover_images/.../qIiF3H7Ci61h_640x360.jpg",
//	   "view_count": 1, "date_published": "2026-11-17T20:05:36Z",
//	   "category_name": "Science & Technology",
//	   "channel": {"channel_name": "SECourses", "channel_path": "/channel/secourses/"}}],
//	 "video_count": 47, "duration": 0.547}
//
// The endpoint is POST only - a GET answers 405 - and needs no key, no CSRF
// token and no cookie, so the engine sends the JSON body next to the headers
// of the search page. It has four traps. `video_url` is relative to www.bitchute.com. The title field is
// `video_name`, not `title`. A video's `duration` is a pre-rendered "h:mm:ss"
// string, while the *envelope* also has a `duration` that is the server's
// processing time - one is a length, the other a float, which is why the
// decoded type differs. And `video_count` is the total, so paging is a plain
// offset that works (offset 20 answered 20 fresh ids for the same query).
//
// Verified on 2026-12-27: 200 for "json" (20 videos, 33 294 bytes, 1.7 s,
// video_count 47), 200 for offset 20 (33 639 bytes, different ids), 405 for
// the same call as GET, and `sort` can be left out - {"query","offset","limit"}
// alone answered the same page as with "sort": "relevance".
type bitchute struct{ *engine.Base }

const (
	// bitchuteSearchURL is the search endpoint behind the JavaScript search
	// page.
	bitchuteSearchURL = "https://api.bitchute.com/api/beta/search2/videos"
	// bitchuteSite is the front end a video id is resolved against.
	bitchuteSite = "https://www.bitchute.com"
	// bitchuteSearchPage is the page the endpoint is called from.
	bitchuteSearchPage = "https://www.bitchute.com/search/"
	// bitchutePageSize is the page stride the site itself uses.
	bitchutePageSize = 20
	// bitchuteSnippet caps the description part of the content line.
	bitchuteSnippet = 300
	// bitchuteTimeout outlives the 4 s default: the answer is 33 kB and the
	// API sits behind a CDN that is cold on the first search.
	bitchuteTimeout = 8 * time.Second

	// bitchuteUserAgent is pinned because the API is called from a browser
	// and answers a bare client with a 400 from its request validator.
	bitchuteUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

func init() {
	engine.Register("bitchute", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &bitchute{Base: engine.NewBase(cfg, engine.Info{
			Name:       "bitchute",
			Key:        "bitchute",
			Shortcut:   "bit",
			Categories: engine.JoinCategories(models.CategoryVideos),
			Paging:     true,
			MaxPage:    5,
			Weight:     1.0,
			Timeout:    bitchuteTimeout,
		})}, nil
	})
}

// bitchuteSearchQuery is the request body. The fields are the ones the search
// page sends; `sort` and `period` are optional and left out.
type bitchuteSearchQuery struct {
	Query  string `json:"query"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

// bitchuteAnswer is the envelope. A rejected request carries an `errors` array
// instead of videos.
type bitchuteAnswer struct {
	Videos     []bitchuteVideo `json:"videos"`
	VideoCount int             `json:"video_count"`
	Errors     []struct {
		Context string `json:"context"`
		Message string `json:"message"`
	} `json:"errors"`
}

// bitchuteVideo is one hit. The payload also carries sensitivity_id,
// video_thumbnail_sizes, category_id, uploaded_by and the channel's
// subscriber_count; only what a result row shows is decoded.
type bitchuteVideo struct {
	VideoID       string `json:"video_id"`
	VideoName     string `json:"video_name"`
	VideoURL      string `json:"video_url"`
	ThumbnailURL  string `json:"thumbnail_url"`
	DatePublished string `json:"date_published"`
	CategoryName  string `json:"category_name"`
	ViewCount     int64  `json:"view_count"`
	// Duration is decoded loosely: the site ships "1:56:02", but the same
	// field is a number for rows that were never processed.
	Duration any `json:"duration"`
	Channel  struct {
		ChannelName string `json:"channel_name"`
	} `json:"channel"`
}

func (b *bitchute) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := b.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	body, err := json.Marshal(bitchuteSearchQuery{
		Query:  q.Query,
		Offset: (page - 1) * bitchutePageSize,
		Limit:  bitchutePageSize,
	})
	if err != nil {
		return nil, fmt.Errorf("bitchute: encode body: %w", err)
	}

	req := netx.NewRequest(http.MethodPost, bitchuteSearchURL)
	req.Body = body
	req.SetHeader("User-Agent", bitchuteUserAgent)
	req.SetHeader("Content-Type", "application/json")
	req.SetHeader("Accept", "application/json, text/plain, */*")
	req.SetHeader("Origin", bitchuteSite)
	req.SetHeader("Referer", bitchuteSearchPage+"?query="+url.QueryEscape(q.Query)+"&kind=video")
	return req, nil
}

func (b *bitchute) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer bitchuteAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("bitchute: parse error: %w", err)
	}
	if len(answer.Errors) > 0 {
		return nil, fmt.Errorf("bitchute: %s", bitchuteError(answer.Errors))
	}

	out := &engine.Results{}
	for _, video := range answer.Videos {
		title := engine.CleanSpace(video.VideoName)
		link := bitchuteLink(video.VideoURL)
		if title == "" || link == "" {
			continue
		}

		out.Add(b.Info().Name, models.Result{
			URL:           link,
			Title:         engine.Unescape(title),
			Content:       bitchuteContent(video),
			ThumbnailSrc:  bitchuteThumb(video.ThumbnailURL),
			PublishedDate: bitchuteDate(video.DatePublished),
			Metadata:      bitchuteMetadata(video),
		})
	}

	return out, nil
}

// bitchuteError joins the messages of the validator's error array.
func bitchuteError(errs []struct {
	Context string `json:"context"`
	Message string `json:"message"`
}) string {
	parts := make([]string, 0, len(errs))
	for _, e := range errs {
		msg := engine.FirstNonEmpty(engine.CleanSpace(e.Message), "request refused")
		if ctx := engine.CleanSpace(e.Context); ctx != "" {
			msg += " (" + ctx + ")"
		}
		parts = append(parts, msg)
	}
	return engine.FirstNonEmpty(strings.Join(parts, "; "), "request refused")
}

// bitchuteLink resolves the relative video_url against the front end.
func bitchuteLink(raw string) string {
	raw = engine.CleanSpace(raw)
	switch {
	case raw == "":
		return ""
	case strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://"):
		return strings.Replace(raw, "http://", "https://", 1)
	case strings.HasPrefix(raw, "//"):
		return "https:" + raw
	case strings.HasPrefix(raw, "/"):
		return bitchuteSite + raw
	default:
		return ""
	}
}

// bitchuteThumb keeps an absolute still; the API always sends one from
// static-3.bitchute.com, so anything else is dropped rather than guessed.
func bitchuteThumb(raw string) string {
	raw = engine.CleanSpace(raw)
	if strings.HasPrefix(raw, "http://") {
		return "https://" + strings.TrimPrefix(raw, "http://")
	}
	if strings.HasPrefix(raw, "https://") {
		return raw
	}
	return ""
}

// bitchuteLength renders the duration field, which is a string for a normal
// row and a number (seconds) for a row that has none.
func bitchuteLength(v any) string {
	switch d := v.(type) {
	case string:
		return engine.CleanSpace(d)
	case float64:
		if d <= 0 {
			return ""
		}
		total := int64(d)
		return fmt.Sprintf("%d:%02d", total/60, total%60)
	default:
		return ""
	}
}

// bitchuteContent renders "SECourses · 1:56:02 · 1 view · Science & Technology".
func bitchuteContent(video bitchuteVideo) string {
	parts := make([]string, 0, 4)
	if v := engine.CleanSpace(video.Channel.ChannelName); v != "" {
		parts = append(parts, v)
	}
	if v := bitchuteLength(video.Duration); v != "" {
		parts = append(parts, v)
	}
	parts = append(parts, bitchuteViews(video.ViewCount))
	if v := engine.CleanSpace(video.CategoryName); v != "" {
		parts = append(parts, engine.Unescape(v))
	}
	return bitchuteClip(strings.Join(parts, " · "), bitchuteSnippet)
}

// bitchuteViews renders the count, keeping a zero visible: on BitChute a video
// with no plays is normal, not missing data.
func bitchuteViews(views int64) string {
	if views == 1 {
		return "1 view"
	}
	if views <= 0 {
		return "0 views"
	}
	return strconv.FormatInt(views, 10) + " views"
}

// bitchuteMetadata keeps the structured fields a video card can show.
func bitchuteMetadata(video bitchuteVideo) map[string]string {
	meta := map[string]string{}
	if v := engine.CleanSpace(video.Channel.ChannelName); v != "" {
		meta["channel"] = v
	}
	if v := bitchuteLength(video.Duration); v != "" {
		meta["length"] = v
	}
	if video.ViewCount > 0 {
		meta["views"] = strconv.FormatInt(video.ViewCount, 10)
	}
	if v := engine.CleanSpace(video.CategoryName); v != "" {
		meta["category"] = engine.Unescape(v)
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// bitchuteDate parses the RFC 3339 publication time.
func bitchuteDate(raw string) *time.Time {
	raw = engine.CleanSpace(raw)
	if raw == "" {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil
	}
	utc := parsed.UTC()
	return &utc
}

// bitchuteClip bounds a content line to a whole number of runes.
func bitchuteClip(text string, limit int) string {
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
