package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// qwant is Qwant's WEB engine. The web tab is rendered client side from a JSON
// API, so the engine talks to that API directly:
//
//	GET https://api.qwant.com/v3/search/web?q=…&t=web&count=10&offset=0…
//
// The hits live under data.result.items (older answers put them directly under
// data.items, both are accepted). Each item carries title, url and desc, plus
// optional media (thumbnail), source and date. Sponsored entries arrive as
// ordinary items with type "ads" and are dropped.
type qwant struct{ *engine.Base }

func init() {
	engine.Register("qwant", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &qwant{Base: engine.NewBase(cfg, engine.Info{
			Name:       "qwant",
			Key:        "qwant",
			Shortcut:   "qw",
			Categories: engine.JoinCategories("general"),
			Paging:     true,
			MaxPage:    10,
			TimeRange:  true,
			Language:   true,
			SafeSearch: true,
			Weight:     1.0,
		})}, nil
	})
}

// qwantSearchURL is the web tab of the Qwant API.
const qwantSearchURL = "https://api.qwant.com/v3/search/web"

// qwantPageSize is the number of items one API call returns; offset advances
// in these steps.
const qwantPageSize = 10

// qwantFreshness maps the generic time range to Qwant's freshness values.
var qwantFreshness = map[string]string{
	"day":   "day",
	"week":  "week",
	"month": "month",
	"year":  "year",
}

// qwantDefaultRegion supplies the country part of locale=lang_COUNTRY for the
// languages whose region is not simply the upper-cased language code.
var qwantDefaultRegion = map[string]string{
	"en": "US",
	"ja": "JP",
	"zh": "CN",
	"ko": "KR",
	"pt": "PT",
	"cs": "CZ",
	"el": "GR",
	"sv": "SE",
	"da": "DK",
	"he": "IL",
}

// qwantLocale builds the locale parameter ("en_US"). Qwant keys its whole
// answer off it, so a bare language code still needs a region.
func qwantLocale(q *models.SearchQuery) string {
	if loc := strings.TrimSpace(q.Locale); loc != "" && !strings.EqualFold(loc, "auto") {
		return strings.ReplaceAll(loc, "-", "_")
	}
	lang := googleLang(q.Language)
	if region, ok := qwantDefaultRegion[lang]; ok {
		return lang + "_" + region
	}
	return lang + "_" + strings.ToUpper(lang)
}

func (qw *qwant) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if maxPage := qw.Info().MaxPage; maxPage > 0 && page > maxPage {
		return nil, nil
	}

	// Qwant takes the safesearch level as 0 (off), 1 (moderate), 2 (strict),
	// which is exactly the orchestrator's scale.
	safe := q.SafeSearch
	if safe < 0 {
		safe = 0
	}
	if safe > 2 {
		safe = 2
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("t", "web")
	args.Set("count", fmt.Sprint(qwantPageSize))
	args.Set("offset", fmt.Sprint((page-1)*qwantPageSize))
	args.Set("locale", qwantLocale(q))
	args.Set("device", "desktop")
	args.Set("safesearch", fmt.Sprint(safe))
	if freshness := engine.TimeRangeParam(q.TimeRange, qwantFreshness); freshness != "" {
		args.Set("freshness", freshness)
	}

	req := netx.NewRequest(http.MethodGet, qwantSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json, text/plain, */*")
	req.SetHeader("Origin", "https://www.qwant.com")
	req.SetHeader("Referer", "https://www.qwant.com/")
	return req, nil
}

// qwantItem is one entry of data.result.items.
type qwantItem struct {
	Type         qwantString `json:"type"`
	Title        qwantString `json:"title"`
	URL          qwantString `json:"url"`
	Desc         qwantString `json:"desc"`
	Source       qwantString `json:"source"`
	Media        qwantString `json:"media"`
	ThumbnailURL qwantString `json:"thumbnailUrl"`
	Date         qwantString `json:"date"`
}

// qwantString decodes a value the envelope documents as a string but does not
// always send as one: Qwant's payload drifts (media turns up as an object,
// date as null) and a type change in a single field must not cost the whole
// answer. A string is used as is, an object yields its url/src/value member,
// and anything else decodes to "".
type qwantString string

func (s *qwantString) UnmarshalJSON(data []byte) error {
	*s = ""
	var plain string
	if err := json.Unmarshal(data, &plain); err == nil {
		*s = qwantString(plain)
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err == nil {
		for _, key := range []string{"url", "src", "value", "text", "name"} {
			if v, ok := obj[key].(string); ok && v != "" {
				*s = qwantString(v)
				return nil
			}
		}
	}
	return nil
}

// qwantResponse is the envelope the API answers with. Only the parts the engine
// reads are modelled; status/error_code are kept so a rejection can be told
// apart from an empty result set.
type qwantResponse struct {
	Status string `json:"status"`
	Data   struct {
		ErrorCode int `json:"error_code"`
		Result    struct {
			Items []qwantItem `json:"items"`
		} `json:"result"`
		// Older answers carry the items directly under data.
		Items []qwantItem `json:"items"`
	} `json:"data"`
	Items []qwantItem `json:"items"`
}

// items returns the hit list wherever the envelope put it.
func (api qwantResponse) items() []qwantItem {
	switch {
	case len(api.Data.Result.Items) > 0:
		return api.Data.Result.Items
	case len(api.Data.Items) > 0:
		return api.Data.Items
	default:
		return api.Items
	}
}

func (qw *qwant) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api qwantResponse
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("qwant: parse error: %w", err)
	}

	items := api.items()
	if strings.EqualFold(api.Status, "error") && len(items) == 0 {
		return nil, fmt.Errorf("qwant: api error %d", api.Data.ErrorCode)
	}

	name := qw.Info().Name
	out := &engine.Results{}

	for _, item := range items {
		kind := strings.ToLower(string(item.Type))
		if kind == "ads" || kind == "ad" {
			continue
		}
		title := engine.CleanSpace(string(item.Title))
		link := qwantUnwrapURL(strings.TrimSpace(string(item.URL)))
		if title == "" || !strings.HasPrefix(link, "http") || qwantIsInternal(link) {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: engine.CleanSpace(string(item.Desc)),
		}
		if media := engine.FirstNonEmpty(string(item.Media), string(item.ThumbnailURL)); strings.HasPrefix(media, "http") {
			res.ImgSrc = media
			res.ThumbnailSrc = media
		}
		if source := engine.CleanSpace(string(item.Source)); source != "" {
			res.Metadata = map[string]string{"source": source}
		}
		if date := engine.CleanSpace(string(item.Date)); date != "" {
			res.PublishedDate = engine.ParseDate(date)
		}
		out.Add(name, res)
	}

	return out, nil
}

// qwantUnwrapURL strips the redirect wrappers the shared helpers know about.
func qwantUnwrapURL(raw string) string {
	return engine.UnwrapGoogleURL(engine.UnwrapBingURL(engine.UnwrapDDGURL(raw)))
}

// qwantIsInternal reports whether link is a Qwant page (a "see all" module, an
// ad redirect) rather than a hit.
func qwantIsInternal(link string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
	return host == "qwant.com" || strings.HasSuffix(host, ".qwant.com")
}
