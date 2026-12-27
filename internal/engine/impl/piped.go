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

// piped searches YouTube through a Piped API instance. Piped is the second
// generation of the YouTube front ends: /search answers JSON, needs no key and
// no cookie, and `filter=videos` restricts the answer to videos (the same
// endpoint also serves channels and playlists):
//
//	{"items": [{"url": "/watch?v=sMUwM4ea01U", "type": "stream",
//	            "title": "JSON tutorial for Beginners | JSON Essential Training",
//	            "uploaderName": "miss google", "uploadedDate": "4 years ago",
//	            "duration": 7915, "views": 17273, "uploaded": 1672012800000,
//	            "shortDescription": "Welcome to my Channel...!"}],
//	 "nextpage": "...", "suggestion": "", "corrected": false}
//
// Piped has no page number: paging needs the opaque `nextpage` token and a
// second request to /nextpage/search, so this engine serves page 1 only and
// says so through Info.Paging.
//
// The instance is a setting for the same reason as on Invidious: public hosts
// come and go. Of the six Piped API hosts tried on 2026-12-27, kavin.rocks
// answered 403 (Cloudflare), adminforge 410, drgns.space and leptons.xyz
// nothing or 502, and only api.piped.private.coffee returned a page (20
// videos for "json", 17 kB, 0.4 s).
//
// Results link to youtube.com, not to the instance: the instance is the search
// backend, and a link has to outlive it.
type piped struct{ *engine.Base }

const (
	// pipedDefaultBase is the API host verified on 2026-12-27.
	pipedDefaultBase = "https://api.piped.private.coffee"
	// pipedWatchURL renders the video page from the id in item.url.
	pipedWatchURL = "https://www.youtube.com/watch?v="
	// pipedWatchPrefix is how the API spells the same link.
	pipedWatchPrefix = "/watch?v="
	// pipedContentLimit caps the shortDescription and the whole snippet.
	pipedContentLimit = 300
	// pipedTimeout outlives the 4 s default by a lot: a cold instance scrapes
	// YouTube before it answers, and the first call during verification took
	// 40 s while the following ones took 1-2 s. 12 s catches the warm case
	// without holding the fan-out for a minute.
	pipedTimeout = 12 * time.Second
)

func init() {
	engine.Register("piped", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &piped{Base: engine.NewBase(cfg, engine.Info{
			Name:       "piped",
			Key:        "piped",
			Shortcut:   "pp",
			Categories: engine.JoinCategories(models.CategoryVideos),
			Paging:     false,
			MaxPage:    1,
			Weight:     1.0,
			Timeout:    pipedTimeout,
		})}, nil
	})
}

// pipedSearch is the envelope. An error answer carries error/message instead of
// items, so both are decoded here and checked before the list is read.
type pipedSearch struct {
	Items    []pipedItem `json:"items"`
	NextPage string      `json:"nextpage"`
	Error    string      `json:"error"`
	Message  string      `json:"message"`
}

// pipedItem is one hit. The payload also carries uploaderUrl, uploaderAvatar,
// uploaderVerified, isShort and thumbnail proxied through the instance; only
// what a result row shows is decoded.
type pipedItem struct {
	URL              string `json:"url"`
	Type             string `json:"type"`
	Title            string `json:"title"`
	Thumbnail        string `json:"thumbnail"`
	UploaderName     string `json:"uploaderName"`
	UploadedDate     string `json:"uploadedDate"`
	ShortDescription string `json:"shortDescription"`
	Duration         int    `json:"duration"`
	Views            int64  `json:"views"`
	Uploaded         int64  `json:"uploaded"`
}

func (p *piped) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// Piped pages with a token, not a number: anything past page 1 is opted
	// out of rather than served as a duplicate of page 1.
	if q.PageNo > 1 {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("filter", "videos")

	req := netx.NewRequest(http.MethodGet, pipedBase(p.Config())+"/search?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

// pipedBase is the API root, honouring the `base_url` setting. A bare host is
// accepted and gets the scheme it needs.
func pipedBase(cfg config.EngineConfig) string {
	base := strings.TrimSuffix(strings.TrimSpace(cfg.ExtraStr("base_url", pipedDefaultBase)), "/")
	if base == "" {
		return pipedDefaultBase
	}
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		base = "https://" + base
	}
	return base
}

func (p *piped) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api pipedSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("piped: parse error: %w", err)
	}
	if msg := engine.FirstNonEmpty(engine.CleanSpace(api.Error), engine.CleanSpace(api.Message)); msg != "" {
		return nil, fmt.Errorf("piped: %s", msg)
	}

	out := &engine.Results{}
	for _, item := range api.Items {
		// The videos filter still lets the odd channel or playlist through.
		if item.Type != "" && item.Type != "stream" {
			continue
		}
		title := engine.CleanSpace(item.Title)
		link := pipedURL(item.URL)
		if title == "" || link == "" {
			continue
		}

		out.Add(p.Info().Name, models.Result{
			URL:           link,
			Title:         title,
			Content:       pipedContent(item),
			ThumbnailSrc:  engine.CleanSpace(item.Thumbnail),
			PublishedDate: pipedDate(item.Uploaded),
			Metadata:      pipedMetadata(item),
		})
	}

	return out, nil
}

// pipedURL turns the API's own "/watch?v=ID" into the youtube watch page, and
// keeps an absolute link untouched.
func pipedURL(raw string) string {
	raw = engine.CleanSpace(raw)
	switch {
	case strings.HasPrefix(raw, "http://"), strings.HasPrefix(raw, "https://"):
		return raw
	case strings.HasPrefix(raw, pipedWatchPrefix):
		id := strings.TrimPrefix(raw, pipedWatchPrefix)
		if id == "" {
			return ""
		}
		return pipedWatchURL + id
	default:
		return ""
	}
}

// pipedContent renders "channel · 2:11:55 · 17273 views · 4 years ago · snippet".
func pipedContent(item pipedItem) string {
	parts := make([]string, 0, 5)
	if v := engine.CleanSpace(item.UploaderName); v != "" {
		parts = append(parts, v)
	}
	if v := pipedLength(item.Duration); v != "" {
		parts = append(parts, v)
	}
	if item.Views > 0 {
		parts = append(parts, strconv.FormatInt(item.Views, 10)+" views")
	}
	if v := engine.CleanSpace(item.UploadedDate); v != "" {
		parts = append(parts, v)
	}
	if v := pipedClip(engine.CleanSpace(item.ShortDescription), pipedContentLimit); v != "" {
		parts = append(parts, v)
	}
	return pipedClip(strings.Join(parts, " · "), pipedContentLimit)
}

// pipedMetadata keeps the structured fields a video card can show.
func pipedMetadata(item pipedItem) map[string]string {
	meta := map[string]string{}
	if v := engine.CleanSpace(item.UploaderName); v != "" {
		meta["channel"] = v
	}
	if v := pipedLength(item.Duration); v != "" {
		meta["length"] = v
	}
	if item.Views > 0 {
		meta["views"] = strconv.FormatInt(item.Views, 10)
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// pipedDate converts the millisecond timestamp into a date.
func pipedDate(uploaded int64) *time.Time {
	if uploaded <= 0 {
		return nil
	}
	utc := time.UnixMilli(uploaded).UTC()
	return &utc
}

// pipedLength renders a duration as "m:ss" or "h:mm:ss".
func pipedLength(seconds int) string {
	if seconds <= 0 {
		return ""
	}
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, (seconds%3600)/60, seconds%60)
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

// pipedClip bounds a snippet to a whole number of runes, cutting at a word
// boundary when one is close.
func pipedClip(text string, limit int) string {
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
