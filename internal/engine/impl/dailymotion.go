package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// dailymotion searches the Dailymotion video catalogue through its public
// JSON API. The endpoint needs no key and answers with the video page, the
// duration, the upload date, the owner and two thumbnail sizes in one
// document, so the videos tab can render a poster card without a second
// request.
//
// Paging is native: the API takes page/limit and reports total and has_more,
// so page N is just another request. The fields parameter is mandatory in
// practice - without it the API returns a minimal record - and asking for only
// what the parser reads keeps the answer small.
type dailymotion struct{ *engine.Base }

const (
	// dailymotionEndpoint is the video search API.
	dailymotionEndpoint = "https://api.dailymotion.com/videos"
	// dailymotionPageSize is the number of hits requested per page.
	dailymotionPageSize = 20
	// dailymotionFields lists the record members the parser reads.
	dailymotionFields = "id,title,url,duration,thumbnail_360_url,thumbnail_720_url,description,created_time,owner.screenname"
)

func init() {
	engine.Register("dailymotion", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newDailymotionEngine(cfg), nil
	})
}

// newDailymotionEngine builds the engine with its default metadata; the test
// calls it directly so it asserts against the same Info the registry sees.
func newDailymotionEngine(cfg config.EngineConfig) *dailymotion {
	return &dailymotion{Base: engine.NewBase(cfg, engine.Info{
		Name:       "dailymotion",
		Key:        "dailymotion",
		Shortcut:   "dm",
		Categories: engine.JoinCategories(models.CategoryVideos),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

// dailymotionAPI is the subset of the search response the engine reads.
type dailymotionAPI struct {
	Page    int  `json:"page"`
	Limit   int  `json:"limit"`
	Total   int  `json:"total"`
	HasMore bool `json:"has_more"`
	List    []struct {
		ID           string `json:"id"`
		Title        string `json:"title"`
		URL          string `json:"url"`
		Duration     int    `json:"duration"`
		Thumbnail360 string `json:"thumbnail_360_url"`
		Thumbnail720 string `json:"thumbnail_720_url"`
		Description  string `json:"description"`
		CreatedTime  int64  `json:"created_time"`
		// Owner is requested as "owner.screenname", which the API returns as a
		// flat member of that exact name.
		Owner string `json:"owner.screenname"`
	} `json:"list"`
	// Error is returned with a 4xx status for bad parameters, and with 200 for
	// a few quota conditions.
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

func (d *dailymotion) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := 1
	if d.Info().Paging && q.PageNo > 1 {
		page = q.PageNo
	}

	args := url.Values{}
	args.Set("search", q.Query)
	args.Set("limit", fmt.Sprint(dailymotionPageSize))
	args.Set("page", fmt.Sprint(page))
	args.Set("fields", dailymotionFields)

	req := netx.NewRequest(http.MethodGet, dailymotionEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (d *dailymotion) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api dailymotionAPI
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("dailymotion: parse error: %w", err)
	}
	if api.Error != nil && api.Error.Message != "" {
		return nil, fmt.Errorf("dailymotion: %s (code %d)", api.Error.Message, api.Error.Code)
	}
	out := &engine.Results{}

	for _, video := range api.List {
		title := engine.CleanSpace(video.Title)
		link := dailymotionURL(video.URL)
		if title == "" || link == "" {
			continue
		}

		thumbnail := dailymotionURL(engine.FirstNonEmpty(video.Thumbnail360, video.Thumbnail720))
		poster := dailymotionURL(engine.FirstNonEmpty(video.Thumbnail720, video.Thumbnail360))

		res := models.Result{
			URL:           link,
			Title:         title,
			Content:       dailymotionContent(video.Owner, video.Duration, video.Description),
			ThumbnailSrc:  thumbnail,
			ImgSrc:        poster,
			PublishedDate: dailymotionDate(video.CreatedTime),
			Metadata:      dailymotionMetadata(video.Owner, video.Duration),
		}
		out.Add(d.Info().Name, res)
	}

	return out, nil
}

// dailymotionURL normalises an absolute URL and drops anything unusable.
func dailymotionURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return ""
	}
	return engine.UnwrapSearchURL(raw)
}

// dailymotionDate converts the unix created_time into a publication date.
func dailymotionDate(created int64) *time.Time {
	if created <= 0 {
		return nil
	}
	utc := time.Unix(created, 0).UTC()
	return &utc
}

// dailymotionContent renders "owner · 7:38 · description".
func dailymotionContent(owner string, duration int, description string) string {
	parts := make([]string, 0, 3)
	if v := engine.CleanSpace(owner); v != "" {
		parts = append(parts, v)
	}
	if v := dailymotionLength(duration); v != "" {
		parts = append(parts, v)
	}
	if v := dailymotionSnippet(dailymotionText(description)); v != "" {
		parts = append(parts, v)
	}
	return strings.Join(parts, " · ")
}

// dailymotionSnippet bounds a description so a hashtag-stuffed blurb cannot fill the
// result list. The text is already whitespace-normalised here, so a space is
// the only break character; a cut is moved back to one when one is close.
func dailymotionSnippet(text string) string {
	const limit = 300
	runes := []rune(text)
	if len(runes) <= limit {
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

// dailymotionMetadata keeps the structured fields the UI can show later.
func dailymotionMetadata(owner string, duration int) map[string]string {
	meta := map[string]string{}
	if v := engine.CleanSpace(owner); v != "" {
		meta["channel"] = v
	}
	if v := dailymotionLength(duration); v != "" {
		meta["length"] = v
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// dailymotionLength renders a duration as "m:ss" or "h:mm:ss".
func dailymotionLength(seconds int) string {
	if seconds <= 0 {
		return ""
	}
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, (seconds%3600)/60, seconds%60)
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

// dailymotionBlocks matches the tags Dailymotion uses as line separators. The
// HTML parser drops them without leaving whitespace behind, so they are turned
// into a space first - otherwise the words on either side run together.
var dailymotionBlocks = regexp.MustCompile(`(?i)<br\s*/?>|</p\s*>|</div\s*>`)

// dailymotionText turns a description into plain text. Dailymotion returns
// them HTML-encoded ("<br />", "&amp;"), so they go through the HTML parser
// and the whitespace normaliser instead of being shown raw.
func dailymotionText(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	raw = dailymotionBlocks.ReplaceAllString(raw, " ")
	return engine.Text(engine.ParseHTML([]byte("<div>" + raw + "</div>")))
}
