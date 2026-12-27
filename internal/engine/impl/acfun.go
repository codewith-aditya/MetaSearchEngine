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

// acfun searches the video catalogue of AcFun, one of the two big Chinese
// video platforms next to Bilibili. The web search page calls a small JSON
// endpoint with no key and no signed parameters, and 30 videos come back per
// answer:
//
//	GET /rest/pc-direct/search/video?keyword=json&pageNo=1&pageSize=20
//	{"result": 0, "totalNum": 75, "pageNum": 3, "pageSize": 30,
//	 "videoList": [{"videoId": "18225006", "contentId": 21373388,
//	   "title": "Ajax+JSON从入门到精通…", "emTitle": "Ajax+<em>JSON</em>从…",
//	   "decr": "Ajax是指一种…<br/>…",
//	   "coverUrl": "https://tx-free-imgs.acfun.cn/o_1er669jui331q7a16b417l9uts0.jpeg",
//	   "userName": "尚学堂官方", "viewCount": 798, "playDuration": "18:10",
//	   "ctime": 1609749580041, "danmuCount": 0}]}
//
// Four quirks shape the parser. `videoId` is *not* the page id: the canonical
// page is built from `contentId` (the same number as `id`), /v/ac18225006
// answers 404 while /v/ac21373388 answers 200, and the search page itself links
// the contentId - so the link uses contentId only. The keyword highlight lives
// in `emTitle` (<em> tags), while `title` is plain, so `title` wins and
// `emTitle` is only the fallback - both go through the HTML parser, because a
// title can also carry `&amp;`. `decr` is HTML too (`<br/>`, entities).
// `ctime` is in milliseconds, not seconds.
//
// `pageNo` is answered but not honoured: page 2 came back byte for byte
// identical to page 1 (same 30 ids, 25 882 bytes) even with the session
// cookies of the search page and regardless of `pageSize=20` - the endpoint
// always serves its own page size of 30. The engine therefore serves page 1
// and says so through Info.Paging instead of handing out duplicates.
//
// Verified on 2026-12-27: 200 for "json" (30 videos, 25 882 bytes, 1.6 s,
// totalNum 75) and 200 for a nonsense query, which answers {"result": 0,
// "totalNum": 0} without a videoList (165 bytes).
type acfun struct{ *engine.Base }

const (
	// acfunSearchURL is the search endpoint the web front end calls.
	acfunSearchURL = "https://www.acfun.cn/rest/pc-direct/search/video"
	// acfunVideoURL renders the video page from a contentId.
	acfunVideoURL = "https://www.acfun.cn/v/ac"
	// acfunSearchPage is the page that calls the endpoint; it is the Referer
	// the endpoint is used to.
	acfunSearchPage = "https://www.acfun.cn/search"
	// acfunPageSize is what the endpoint is asked for. It answers 30 anyway.
	acfunPageSize = 20
	// acfunSnippet caps the description.
	acfunSnippet = 300
	// acfunTimeout outlives the 4 s default: the host is on another continent
	// and the answer is bilingual soup of 26 kB.
	acfunTimeout = 8 * time.Second

	// acfunUserAgent is pinned together with the Referer: the endpoint rejects
	// requests that arrive without a browser identity.
	acfunUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

func init() {
	engine.Register("acfun", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &acfun{Base: engine.NewBase(cfg, engine.Info{
			Name:       "acfun",
			Key:        "acfun",
			Shortcut:   "acf",
			Categories: engine.JoinCategories(models.CategoryVideos),
			Paging:     false,
			MaxPage:    1,
			Weight:     1.0,
			Timeout:    acfunTimeout,
		})}, nil
	})
}

// acfunAnswer is the envelope. `result` is 0 on success; an empty search
// answers 0 with no videoList at all, not an error.
type acfunAnswer struct {
	Result    int          `json:"result"`
	TotalNum  int          `json:"totalNum"`
	PageNum   int          `json:"pageNum"`
	PageSize  int          `json:"pageSize"`
	VideoList []acfunVideo `json:"videoList"`
}

// acfunVideo is one hit. The payload also carries groupId, contentId, userId,
// channelId, userImg, danmuCount, commentCount and the pre-rendered
// "798次播放" strings; only what a result row shows is decoded.
type acfunVideo struct {
	// VideoID is the arcvideo id, which the site does not use in URLs.
	VideoID string `json:"videoId"`
	// ContentID is the video page id (`ac<contentId>`).
	ContentID    int64  `json:"contentId"`
	Title        string `json:"title"`
	EmTitle      string `json:"emTitle"`
	Decr         string `json:"decr"`
	CoverURL     string `json:"coverUrl"`
	UserName     string `json:"userName"`
	ViewCount    int64  `json:"viewCount"`
	PlayDuration string `json:"playDuration"`
	CTime        int64  `json:"ctime"`
}

func (a *acfun) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// pageNo is answered but not honoured (see the type comment), so any page
	// past the first would be a duplicate of it.
	if q.PageNo > 1 {
		return nil, nil
	}

	args := url.Values{}
	args.Set("keyword", q.Query)
	args.Set("pageNo", "1")
	args.Set("pageSize", strconv.Itoa(acfunPageSize))

	req := netx.NewRequest(http.MethodGet, acfunSearchURL+"?"+args.Encode())
	req.SetHeader("User-Agent", acfunUserAgent)
	req.SetHeader("Accept", "application/json, text/plain, */*")
	req.SetHeader("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.SetHeader("Referer", acfunSearchPage+"?keyword="+url.QueryEscape(q.Query))
	return req, nil
}

func (a *acfun) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer acfunAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("acfun: parse error: %w", err)
	}
	if answer.Result != 0 {
		return nil, fmt.Errorf("acfun: request refused (result %d)", answer.Result)
	}

	out := &engine.Results{}
	for _, video := range answer.VideoList {
		title := acfunText(engine.FirstNonEmpty(video.Title, video.EmTitle))
		link := acfunLink(video.ContentID)
		if title == "" || link == "" {
			continue
		}

		out.Add(a.Info().Name, models.Result{
			URL:           link,
			Title:         title,
			Content:       acfunContent(video),
			ThumbnailSrc:  acfunURL(video.CoverURL),
			PublishedDate: acfunDate(video.CTime),
			Metadata:      acfunMetadata(video),
		})
	}

	return out, nil
}

// acfunLink renders the canonical page from the contentId.
func acfunLink(contentID int64) string {
	if contentID <= 0 {
		return ""
	}
	return acfunVideoURL + strconv.FormatInt(contentID, 10)
}

// acfunURL keeps only absolute or protocol relative covers and upgrades them
// to https.
func acfunURL(raw string) string {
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

// acfunText strips the keyword highlight and decodes entities. The API escapes
// its titles and descriptions as HTML, including the "<br/>" line breaks in
// `decr`.
func acfunText(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	return engine.Text(engine.ParseHTML([]byte("<div>" + raw + "</div>")))
}

// acfunContent renders "尚学堂官方 · 18:10 · 798 plays · snippet".
func acfunContent(video acfunVideo) string {
	parts := make([]string, 0, 4)
	if v := engine.CleanSpace(video.UserName); v != "" {
		parts = append(parts, v)
	}
	if v := engine.CleanSpace(video.PlayDuration); v != "" {
		parts = append(parts, v)
	}
	if video.ViewCount > 0 {
		parts = append(parts, strconv.FormatInt(video.ViewCount, 10)+" plays")
	}
	if v := acfunText(video.Decr); v != "" {
		parts = append(parts, acfunClip(v, acfunSnippet))
	}
	return acfunClip(strings.Join(parts, " · "), acfunSnippet)
}

// acfunMetadata keeps the structured fields a video card can show.
func acfunMetadata(video acfunVideo) map[string]string {
	meta := map[string]string{}
	if v := engine.CleanSpace(video.UserName); v != "" {
		meta["channel"] = v
	}
	if v := engine.CleanSpace(video.PlayDuration); v != "" {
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

// acfunDate converts the millisecond publication timestamp into a date.
func acfunDate(ctime int64) *time.Time {
	if ctime <= 0 {
		return nil
	}
	utc := time.UnixMilli(ctime).UTC()
	return &utc
}

// acfunClip bounds a description to a whole number of runes, cutting at a
// word boundary when one is close.
func acfunClip(text string, limit int) string {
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
