package impl

import (
	"context"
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

// yahoo is Yahoo's WEB engine. The result page is plain server rendered HTML
// built from div.algo blocks:
//
//	div.algo > div.compTitle > a[href] > h3            (title, link)
//	div.algo > div.compText > p                       (snippet, may open with
//	                                                   span.fc-smoke = date)
//
// Every organic link is wrapped in a Yahoo redirect whose target sits in the
// /RU=<percent-encoded-url>/RK=… path segment of rd.search.yahoo.com (older
// pages use r.search.yahoo.com, same shape); yahooUnwrapURL decodes it.
type yahoo struct{ *engine.Base }

func init() {
	engine.Register("yahoo", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &yahoo{Base: engine.NewBase(cfg, engine.Info{
			Name:       "yahoo",
			Key:        "yahoo",
			Shortcut:   "yh",
			Categories: engine.JoinCategories("general"),
			Paging:     true,
			MaxPage:    10,
			TimeRange:  false,
			Language:   false,
			SafeSearch: false,
			Weight:     1.0,
		})}, nil
	})
}

const (
	// yahooSearchURL is the classic (non-JavaScript) result page.
	yahooSearchURL = "https://search.yahoo.com/search"
	// yahooPageSize is fixed by the endpoint: a page always renders seven
	// organic hits and Yahoo's own pagination links use pz=7 with
	// b = 1, 8, 15, … . Asking for a bigger pz is ignored.
	yahooPageSize = 7
)

// yahooResultXPath selects the result containers. The class token match keeps
// the nested div.thmb.algo-favicon icon wrapper and the div.ads ad blocks out.
const yahooResultXPath = `//div[contains(concat(" ", normalize-space(@class), " "), " algo ")]`

// yahooInternalHost only ever serves Yahoo's own modules (video, images, …),
// never an organic hit.
const yahooInternalHost = "search.yahoo.com"

func (y *yahoo) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if maxPage := y.Info().MaxPage; maxPage > 0 && page > maxPage {
		return nil, nil
	}

	args := url.Values{}
	args.Set("p", q.Query)
	args.Set("ei", "UTF-8")
	if page > 1 {
		// b is the 1-based rank of the first hit of the page.
		args.Set("b", fmt.Sprint((page-1)*yahooPageSize+1))
		args.Set("pz", fmt.Sprint(yahooPageSize))
	}

	req := netx.NewRequest(http.MethodGet, yahooSearchURL+"?"+args.Encode())
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	return req, nil
}

func (y *yahoo) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("yahoo: parse error, empty document")
	}

	name := y.Info().Name
	out := &engine.Results{}

	for _, item := range engine.Find(doc, yahooResultXPath) {
		// Ad modules keep their own class names today, but a sponsored block
		// that grows an algo class must not slip through.
		if class := " " + strings.ToLower(engine.Attr(item, "class")) + " "; strings.Contains(class, " ads ") || strings.Contains(class, " adtop ") {
			continue
		}

		link := engine.FindOne(item, `.//a[.//h3]`)
		if link == nil {
			link = engine.FindOne(item, `.//h3/a`)
		}
		if link == nil {
			continue
		}
		title := engine.FindText(item, `.//h3`)
		href := engine.AbsURL(yahooSearchURL, yahooUnwrapURL(engine.Attr(link, "href")))
		if title == "" || !strings.HasPrefix(href, "http") || yahooIsInternal(href) {
			continue
		}

		content := engine.FindText(item, `.//div[contains(@class, "compText")]//p`)
		if content == "" {
			content = engine.FindText(item, `.//p`)
		}

		var published *time.Time
		if label := engine.FindText(item, `.//span[contains(@class, "fc-smoke")]`); label != "" {
			published = engine.ParseDate(strings.TrimRight(label, " \u00b7:|-–—"))
			content = strings.TrimSpace(strings.TrimPrefix(content, label))
		}

		out.Add(name, models.Result{
			URL:           href,
			Title:         title,
			Content:       content,
			PublishedDate: published,
		})
	}

	return out, nil
}

// yahooUnwrapURL turns a Yahoo redirect into the target URL. The target is the
// /RU= segment, percent-encoded, and ends at the next routing marker
// (/RK=, /RS=, /RV=, /RE=, /RO=). Anything else is passed through the shared
// redirect unwrappers and returned as is.
func yahooUnwrapURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	marker := strings.Index(raw, "/RU=")
	if marker < 0 {
		return engine.UnwrapGoogleURL(engine.UnwrapBingURL(engine.UnwrapDDGURL(raw)))
	}
	// Only host-relative redirects are rewritten; a /RU= segment on a foreign
	// host belongs to that site, not to us.
	if u, err := url.Parse(raw); err == nil {
		if host := strings.ToLower(u.Host); host != "" && !strings.HasSuffix(host, "yahoo.com") {
			return raw
		}
	}

	rest := raw[marker+len("/RU="):]
	if end := yahooRedirectEnd(rest); end >= 0 {
		rest = rest[:end]
	}
	target, err := url.QueryUnescape(rest)
	if err != nil || !strings.HasPrefix(target, "http") {
		return raw
	}
	return target
}

// yahooRedirectEnd returns the index where the /RU= value stops.
func yahooRedirectEnd(s string) int {
	end := -1
	for _, marker := range []string{"/RK=", "/RS=", "/RV=", "/RE=", "/RO="} {
		if i := strings.Index(s, marker); i >= 0 && (end < 0 || i < end) {
			end = i
		}
	}
	return end
}

// yahooIsInternal reports whether link points at a Yahoo module page rather
// than at a result site.
func yahooIsInternal(link string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, yahooInternalHost)
}
