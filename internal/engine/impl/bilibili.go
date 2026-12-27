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

// bilibili searches the video catalogue of Bilibili, the Chinese video
// platform, through the same search endpoint its own search page calls:
// /x/web-interface/search/type?search_type=video. No key, one request, 20
// videos per page:
//
//	{"code": 0, "message": "OK", "data": {"page": 1, "pagesize": 20,
//	  "numResults": 1000, "numPages": 50, "result": [{"type": "video",
//	   "author": "桐谷和泉丶Kirizu", "bvid": "BV1954y1p7s6",
//	   "title": "带你快速了解<em class=\"keyword\">Json</em>的用法",
//	   "description": "...", "pic": "//i0.hdslb.com/bfs/archive/9a9987.jpg",
//	   "play": 181051, "pubdate": 1612093568, "duration": "18:4",
//	   "arcurl": "http://www.bilibili.com/video/av843957836"}]}}
//
// Three quirks shape the parser. Bilibili marks the matched words in `title`
// with <em class="keyword"> tags, so the title goes through the HTML parser
// before it reaches a result row. `pic` is protocol relative and `arcurl` is
// still plain http, so both are normalised to https. And `duration` is a
// pre-rendered "minutes:seconds" string, not a number.
//
// The endpoint is behind a browser fingerprint check: it answers 412 (and then
// a body of `{"code": -412, "message": "request was banned"}`) unless the
// request looks like the search page calling itself - a Chrome User-Agent, the
// client hints that belong to it, and Origin/Referer of search.bilibili.com.
// That is why the engine pins all of them instead of leaving the User-Agent to
// the rotator: a mixed fingerprint is what gets banned. Verified on 2026-12-27
// with three consecutive answers (20 videos for "json", 33 kB) and one for
// "golang" (31 kB).
type bilibili struct{ *engine.Base }

const (
	// bilibiliSearchURL is the search API of the platform.
	bilibiliSearchURL = "https://api.bilibili.com/x/web-interface/search/type"
	// bilibiliVideoURL renders the video page from a bvid.
	bilibiliVideoURL = "https://www.bilibili.com/video/"
	// bilibiliReferer is the page whose request the API expects.
	bilibiliReferer = "https://search.bilibili.com/all"
	// bilibiliContentLimit caps the description and the whole snippet.
	bilibiliContentLimit = 300
	// bilibiliTimeout outlives the 4 s default: the answer is ~33 kB, but the
	// host is on another continent.
	bilibiliTimeout = 8 * time.Second

	// bilibiliUserAgent is pinned together with the client hints below; a
	// Chrome UA announcing itself without them is what the fingerprint check
	// rejects.
	bilibiliUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

func init() {
	engine.Register("bilibili", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &bilibili{Base: engine.NewBase(cfg, engine.Info{
			Name:       "bilibili",
			Key:        "bilibili",
			Shortcut:   "bil",
			Categories: engine.JoinCategories(models.CategoryVideos),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
			Timeout:    bilibiliTimeout,
		})}, nil
	})
}

// bilibiliAnswer is the envelope. A refused request carries code != 0 with a
// message ("request was banned", "risk control") and no data.
type bilibiliAnswer struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Page       int             `json:"page"`
		PageSize   int             `json:"pagesize"`
		NumResults int             `json:"numResults"`
		NumPages   int             `json:"numPages"`
		Result     []bilibiliVideo `json:"result"`
	} `json:"data"`
}

// bilibiliVideo is one hit. The payload also carries mid, tag, review,
// favorites, like, danmaku and the live-room fields (all zero here); only what
// a result row shows is decoded.
type bilibiliVideo struct {
	Type        string `json:"type"`
	Author      string `json:"author"`
	AID         int64  `json:"aid"`
	BVID        string `json:"bvid"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Pic         string `json:"pic"`
	Play        int64  `json:"play"`
	PubDate     int64  `json:"pubdate"`
	Duration    string `json:"duration"`
	ArcURL      string `json:"arcurl"`
}

func (b *bilibili) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := b.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("search_type", "video")
	args.Set("keyword", q.Query)
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, bilibiliSearchURL+"?"+args.Encode())
	// The fingerprint check wants a coherent browser: UA, client hints and the
	// search page as origin all have to agree.
	req.SetHeader("User-Agent", bilibiliUserAgent)
	req.SetHeader("Accept", "application/json, text/plain, */*")
	req.SetHeader("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.SetHeader("Referer", bilibiliReferer+"?keyword="+url.QueryEscape(q.Query))
	req.SetHeader("Origin", "https://search.bilibili.com")
	req.SetHeader("sec-ch-ua", `"Chromium";v="131", "Not_A Brand";v="24"`)
	req.SetHeader("sec-ch-ua-mobile", "?0")
	req.SetHeader("sec-ch-ua-platform", `"Windows"`)
	req.SetHeader("sec-fetch-dest", "empty")
	req.SetHeader("sec-fetch-mode", "cors")
	req.SetHeader("sec-fetch-site", "same-site")
	return req, nil
}

func (b *bilibili) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api bilibiliAnswer
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("bilibili: parse error: %w", err)
	}
	if api.Code != 0 {
		return nil, fmt.Errorf("bilibili: %s (code %d)", engine.FirstNonEmpty(engine.CleanSpace(api.Message), "request refused"), api.Code)
	}

	out := &engine.Results{}
	for _, video := range api.Data.Result {
		title := bilibiliText(video.Title)
		link := bilibiliLink(video)
		if title == "" || link == "" {
			continue
		}

		out.Add(b.Info().Name, models.Result{
			URL:           link,
			Title:         title,
			Content:       bilibiliContent(video),
			ThumbnailSrc:  bilibiliURL(video.Pic),
			PublishedDate: bilibiliDate(video.PubDate),
			Metadata:      bilibiliMetadata(video),
		})
	}

	return out, nil
}

// bilibiliLink prefers the bvid, which is the canonical id and always https.
// The API still ships av-numbers in arcurl, so that is the fallback.
func bilibiliLink(video bilibiliVideo) string {
	if bvid := engine.CleanSpace(video.BVID); bvid != "" {
		return bilibiliVideoURL + bvid
	}
	if arc := engine.CleanSpace(video.ArcURL); strings.HasPrefix(arc, "http://") || strings.HasPrefix(arc, "https://") {
		return strings.Replace(arc, "http://", "https://", 1)
	}
	return ""
}

// bilibiliURL upgrades a protocol relative ("//i0.hdslb.com/...") or plain http
// URL to https and drops anything unusable.
func bilibiliURL(raw string) string {
	raw = engine.CleanSpace(raw)
	switch {
	case strings.HasPrefix(raw, "//"):
		return "https:" + raw
	case strings.HasPrefix(raw, "http://"):
		return "https://" + strings.TrimPrefix(raw, "http://")
	case strings.HasPrefix(raw, "https://"):
		return raw
	default:
		return ""
	}
}

// bilibiliText turns the highlighted title into plain text: the API wraps the
// matched words in <em class="keyword"> tags and HTML-escapes the rest.
func bilibiliText(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	return engine.Text(engine.ParseHTML([]byte("<div>" + raw + "</div>")))
}

// bilibiliContent renders "author · 18:4 · 181051 plays · snippet".
func bilibiliContent(video bilibiliVideo) string {
	parts := make([]string, 0, 4)
	if v := engine.CleanSpace(video.Author); v != "" {
		parts = append(parts, v)
	}
	if v := engine.CleanSpace(video.Duration); v != "" {
		parts = append(parts, v)
	}
	if video.Play > 0 {
		parts = append(parts, strconv.FormatInt(video.Play, 10)+" plays")
	}
	if v := bilibiliClip(engine.CleanSpace(video.Description), bilibiliContentLimit); v != "" {
		parts = append(parts, v)
	}
	return bilibiliClip(strings.Join(parts, " · "), bilibiliContentLimit)
}

// bilibiliMetadata keeps the structured fields a video card can show.
func bilibiliMetadata(video bilibiliVideo) map[string]string {
	meta := map[string]string{}
	if v := engine.CleanSpace(video.Author); v != "" {
		meta["channel"] = v
	}
	if v := engine.CleanSpace(video.Duration); v != "" {
		meta["length"] = v
	}
	if video.Play > 0 {
		meta["views"] = strconv.FormatInt(video.Play, 10)
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// bilibiliDate converts the unix publication timestamp into a date.
func bilibiliDate(pubdate int64) *time.Time {
	if pubdate <= 0 {
		return nil
	}
	utc := time.Unix(pubdate, 0).UTC()
	return &utc
}

// bilibiliClip bounds a description to a whole number of runes, cutting at a
// word boundary when one is close.
func bilibiliClip(text string, limit int) string {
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
