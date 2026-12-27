package impl

import (
	"context"
	"crypto/rand"
	"encoding/base64"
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

// chinaso is ChinaSo's news search, the state backed Chinese aggregator whose
// index reaches the party press and the provincial papers.
//
// The page is a JSON API, not HTML:
//
//	GET /v5/general/v1/web/search?q=<q>&pn=<page>&ps=10
//	→ {"status":0,"msg":"success","data":{"total":13,"data":[
//	      {"title":"<em>Golang</em>…","url":"https://www.chinaso.com/link?url=…",
//	       "snippet":"…","source":"…","timestamp":"1790654400"}, …]}}
//
// `status` is 0 on success; an empty answer is `{"status":0,"msg":"empty
// result","data":{}}`, which is a valid "no hits" and not an error. `title` and
// `snippet` carry `<em>` highlight markers that are stripped before use, and
// `timestamp` is unix seconds as a *string*.
//
// `url` is ChinaSo's own `/link?url=…` redirect and the target is not in the
// payload (upstream SearXNG documents the same limitation, searxng#4694), so the
// wrapper is filed as the result URL: resolving it would need a second request,
// which an engine does not make. The engine also sends a random `uid` cookie,
// the same thing the site's own front end does on first visit.
//
// Measured with curl on 2026-12-27 against
// https://www.chinaso.com/v5/general/v1/web/search?q=golang&pn=1&ps=10 :
//
//   - 200 with 18,961 bytes: `total` 13, ten documents on the page;
//   - `pn` is the page number (pn=2 renders a different, shorter page);
//   - `stime=24h&etime=now` filters by date: the unfiltered answer carries
//     documents from 2025-09 to 2026-09, the filtered one is empty for this
//     query (day/week/month/year map to 24h/1w/1m/1y).
type chinaso struct{ *engine.Base }

const (
	// chinasoSearchURL is the API host; "base_url" overrides it.
	chinasoSearchURL = "https://www.chinaso.com"
	// chinasoPerPage is the page size sent as ps and the paging documentation.
	chinasoPerPage = 10
	// chinasoSnippetRunes is the display budget, ellipsis included.
	chinasoSnippetRunes = 300
	// chinasoCookieName is the cookie the API expects on every call.
	chinasoCookieName = "uid"
)

// chinasoTimeRange maps the generic time range onto the API's stime values.
var chinasoTimeRange = map[string]string{
	models.TimeRangeDay:   "24h",
	models.TimeRangeWeek:  "1w",
	models.TimeRangeMonth: "1m",
	models.TimeRangeYear:  "1y",
}

func init() {
	engine.Register("chinaso", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newChinasoEngine(cfg), nil
	})
}

// newChinasoEngine builds the engine with its default metadata.
func newChinasoEngine(cfg config.EngineConfig) *chinaso {
	return &chinaso{Base: engine.NewBase(cfg, engine.Info{
		Name:       "chinaso",
		Key:        "chinaso",
		Shortcut:   "chinaso",
		Categories: engine.JoinCategories(models.CategoryNews),
		Paging:     true,
		MaxPage:    10,
		TimeRange:  true,
		Weight:     1.0,
	})}
}

func (c *chinaso) baseURL() string {
	return strings.TrimSuffix(c.Config().ExtraStr("base_url", chinasoSearchURL), "/")
}

// chinasoDocument is one hit of the API answer.
type chinasoDocument struct {
	Title     string           `json:"title"`
	URL       string           `json:"url"`
	Snippet   string           `json:"snippet"`
	Source    string           `json:"source"`
	Timestamp chinasoTimestamp `json:"timestamp"`
}

// chinasoTimestamp is the publication time of a document: the API sends unix
// seconds as a JSON number, and a value that cannot be read must not fail the
// whole answer.
type chinasoTimestamp int64

func (t *chinasoTimestamp) UnmarshalJSON(raw []byte) error {
	value := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	seconds, err := strconv.ParseInt(value, 10, 64)
	if err != nil || seconds < 0 {
		*t = 0
		return nil
	}
	*t = chinasoTimestamp(seconds)
	return nil
}

// chinasoAnswer is the envelope of the API answer.
type chinasoAnswer struct {
	Status int    `json:"status"`
	Msg    string `json:"msg"`
	Data   struct {
		Total int               `json:"total"`
		Docs  []chinasoDocument `json:"data"`
	} `json:"data"`
}

// chinasoUID builds the random `uid` cookie value the site sets on first visit:
// sixteen random bytes, base64 and not URL safe.
func chinasoUID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(raw[:])
}

func (c *chinaso) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := c.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}
	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", query)
	// pn is the page number, not an offset.
	args.Set("pn", strconv.Itoa(page))
	args.Set("ps", strconv.Itoa(chinasoPerPage))
	if stime := chinasoTimeRange[q.TimeRange]; stime != "" {
		args.Set("stime", stime)
		args.Set("etime", "now")
	}

	req := netx.NewRequest(http.MethodGet, c.baseURL()+"/v5/general/v1/web/search?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	if uid := chinasoUID(); uid != "" {
		req.AddCookie(chinasoCookieName, uid)
	}
	return req, nil
}

func (c *chinaso) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer chinasoAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("chinaso: invalid JSON: %w", err)
	}
	if answer.Status != 0 {
		return nil, fmt.Errorf("chinaso: %s (status %d)", strings.TrimSpace(answer.Msg), answer.Status)
	}

	out := &engine.Results{}
	seen := make(map[string]bool)
	for _, doc := range answer.Data.Docs {
		title := chinasoPlain(doc.Title)
		href := engine.AbsURL(c.baseURL(), doc.URL)
		if title == "" || href == "" || !strings.HasPrefix(href, "http") {
			continue
		}
		if seen[href] {
			continue
		}
		seen[href] = true

		res := models.Result{
			URL:     href,
			Title:   title,
			Content: chinasoClip(chinasoPlain(doc.Snippet), chinasoSnippetRunes),
		}
		if doc.Timestamp > 0 {
			published := time.Unix(int64(doc.Timestamp), 0).UTC()
			res.PublishedDate = &published
		}
		if source := strings.TrimSpace(doc.Source); source != "" {
			res.Metadata = map[string]string{"source": source}
		}

		out.Add(c.Info().Name, res)
	}

	return out, nil
}

// chinasoPlain flattens a marked up API string: the payload uses `<em>` around
// the query terms and HTML entities in the text, which a result must not carry.
func chinasoPlain(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	depth := 0
	for _, r := range s {
		switch {
		case r == '<':
			depth++
		case r == '>' && depth > 0:
			depth--
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return engine.CleanSpace(engine.Unescape(b.String()))
}

// chinasoClip truncates s to at most max runes, marking the cut.
func chinasoClip(s string, max int) string {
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
