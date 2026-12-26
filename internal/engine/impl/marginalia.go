package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// marginalia searches Marginalia Search, an independent index that keeps the
// "small web" — personal sites, hobby pages, text-first documentation — and
// deliberately drops SEO content. Its public API needs no key:
//
//	GET https://api.marginalia.nu/public/search/<url-encoded query>?page=2
//	{"license": "CC-BY-NC-SA 4.0", "page": 2, "pages": 11, "query": "…",
//	 "results": [{"url": "…", "title": "…", "description": "…",
//	              "quality": 3.16, "format": "html", "resultsFromDomain": 3, "details": [[]]}]}
//
// Measured with curl on 2026-12-27:
//
//   - the query lives in the path, so it has to be escaped as one path segment;
//     "page" is the 1-based page number and one answer carries 20 hits, with
//     "pages" reporting the total (11 for "golang concurrency");
//   - no bot wall, but a hard per-IP budget that fails as a hang rather than as
//     429. A Chrome user agent and "metasucherengine/0.1 (metasearch)" both got 200 and
//     the same payload, and one answered request takes 0.73–1.0 s — but after
//     roughly ten requests within fifteen minutes the API stopped answering
//     entirely: TCP still connected in about 0.3 s, then zero bytes for 20 s and
//     30 s client timeouts in a row, for both user agents and both with and
//     without the documented "X-API-Key: public" header. It resumed about ten
//     minutes later with the identical payload. That is why the entry in
//     settings.yml is shipped disabled with a generous timeout: the engine is
//     correct, the upstream quota is what limits it, and netx can only report
//     the symptom ("timeout") since no status code is ever sent;
//   - https://search.marginalia.nu/search?query=… is the HTML front end and
//     302s to https://marginalia-search.com/…, which then answers 403 to a
//     descriptive user agent. The JSON API above avoids both problems, which is
//     why it is the endpoint used here. (settings.yml still carries a disabled
//     "marginalia" entry for the generic HTML engine with the same shortcut
//     "mg"; pointing that entry at this engine type is a config change, not a
//     second definition.)
type marginalia struct{ *engine.Base }

const (
	// marginaliaSearchURL is the public JSON endpoint; the query is appended as
	// a path segment. The API fixes the page size at 20 hits and reports the
	// total number of pages in the answer.
	marginaliaSearchURL = "https://api.marginalia.nu/public/search/"
)

func init() {
	engine.Register("marginalia", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newMarginaliaEngine(cfg), nil
	})
}

// newMarginaliaEngine builds the engine with its default metadata. The test
// calls it directly so it asserts the same Info the registry serves.
func newMarginaliaEngine(cfg config.EngineConfig) *marginalia {
	return &marginalia{Base: engine.NewBase(cfg, engine.Info{
		Name:       "marginalia",
		Key:        "marginalia",
		Shortcut:   "mg",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

// marginaliaAnswer is the envelope. page and pages are decoded for the tests and
// for a future paging guard; the result list is what the parser shows.
type marginaliaAnswer struct {
	Page    int             `json:"page"`
	Pages   int             `json:"pages"`
	Query   string          `json:"query"`
	Results []marginaliaHit `json:"results"`
}

// marginaliaHit is one result. The API returns more per hit (quality, format,
// resultsFromDomain, details); only the three fields the UI shows are decoded so
// that new ones do not break the parser.
type marginaliaHit struct {
	URL         string `json:"url"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

func (m *marginalia) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := m.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	// The query is a path segment, not a parameter: PathEscape renders the
	// space as %20 and a slash as %2F, so the whole query stays one segment
	// ("golang concurrency" → …/golang%20concurrency).
	endpoint := marginaliaSearchURL + url.PathEscape(q.Query)
	if page > 1 {
		endpoint += "?page=" + strconv.Itoa(page)
	}

	req := netx.NewRequest(http.MethodGet, endpoint)
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (m *marginalia) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer marginaliaAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("marginalia: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, hit := range answer.Results {
		link := engine.CleanSpace(hit.URL)
		title := engine.CleanSpace(hit.Title)
		if link == "" || title == "" {
			continue
		}

		out.Add(m.Info().Name, models.Result{
			URL:     link,
			Title:   title,
			Content: engine.CleanSpace(hit.Description),
		})
	}

	return out, nil
}
