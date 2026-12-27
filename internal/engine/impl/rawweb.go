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

// rawweb searches rawweb.org, an index of hand written feeds and small sites
// ("the raw web") whose API needs no key and answers JSON:
//
//	GET https://api.rawweb.org/api/search?keyword=golang&page=1&lang=*
//	{"total": 2205, "data": [{"score": 34.12, "title": "<em>Golang</em>",
//	                          "content": "…", "link": "https://target/",
//	                          "publish_time": 1681948800, "feed_id": 14421}]}
//
// Measured with curl on 2026-12-27 (status 200, 3949 bytes, 10 rows of 2205
// matches):
//
//   - the query parameter is "keyword", not "q": /api/search?q=… answers 200
//     with an empty result list, so the wrong name fails silently;
//   - "lang" is required: the wildcard is sent as lang=* (encoded %2A) and is
//     answered exactly like the literal star;
//   - "page" is 1-based — page=2 answers a different 10 rows;
//   - title and content carry the highlight markup the site's own front end
//     renders ("<em>golang</em>") plus HTML entities ("&#34;"), so both are run
//     through the HTML parser instead of being shown verbatim.
type rawweb struct{ *engine.Base }

const (
	// rawwebSearchURL is the JSON endpoint; "base_url" in settings overrides it.
	rawwebSearchURL = "https://api.rawweb.org/api/search"
	// rawwebSnippetRunes is the display budget for a snippet, ellipsis included.
	rawwebSnippetRunes = 300
)

func init() {
	engine.Register("rawweb", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newRawwebEngine(cfg), nil
	})
}

// newRawwebEngine builds the engine with its default metadata. The test calls it
// directly so it asserts the same Info the registry serves.
func newRawwebEngine(cfg config.EngineConfig) *rawweb {
	return &rawweb{Base: engine.NewBase(cfg, engine.Info{
		Name:       "rawweb",
		Key:        "rawweb",
		Shortcut:   "rw",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

// rawwebAnswer is the envelope. total is decoded for the tests; data is what the
// parser shows.
type rawwebAnswer struct {
	Total int         `json:"total"`
	Data  []rawwebHit `json:"data"`
}

// rawwebHit is one hit. Score and feed_id are not used for display but stay
// documented, so a change in the answer shape is noticed rather than guessed.
type rawwebHit struct {
	Score       float64 `json:"score"`
	Title       string  `json:"title"`
	Content     string  `json:"content"`
	Link        string  `json:"link"`
	PublishTime int64   `json:"publish_time"`
	FeedID      int     `json:"feed_id"`
}

func (r *rawweb) baseURL() string {
	return strings.TrimSuffix(r.Config().ExtraStr("base_url", rawwebSearchURL), "/")
}

func (r *rawweb) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := r.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("keyword", q.Query)
	args.Set("page", strconv.Itoa(page))
	args.Set("lang", "*")

	req := netx.NewRequest(http.MethodGet, r.baseURL()+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (r *rawweb) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer rawwebAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("rawweb: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, hit := range answer.Data {
		link := engine.CleanSpace(hit.Link)
		title := rawwebText(hit.Title)
		if title == "" || !strings.HasPrefix(link, "http") {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: rawwebClip(rawwebText(hit.Content), rawwebSnippetRunes),
		}
		// publish_time is the feed entry's own timestamp; a zero means the feed
		// carried none.
		if hit.PublishTime > 0 {
			published := time.Unix(hit.PublishTime, 0).UTC()
			res.PublishedDate = &published
		}
		out.Add(r.Info().Name, res)
	}

	return out, nil
}

// rawwebText strips the highlight markup and decodes the entities of one field.
// The value is parsed as HTML instead of being pattern matched, so nested tags
// and numeric entities are both handled.
func rawwebText(s string) string {
	if s == "" {
		return ""
	}
	doc := engine.ParseHTML([]byte("<p>" + s + "</p>"))
	if doc == nil {
		return engine.CleanSpace(s)
	}
	return engine.FindText(doc, "//p")
}

// rawwebClip trims a snippet to max runes, ellipsis included.
func rawwebClip(s string, max int) string {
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
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
