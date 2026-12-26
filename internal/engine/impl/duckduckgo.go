package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// duckduckgo is the no-JavaScript DuckDuckGo engine. The html endpoint accepts
// a plain form POST and returns a fully server rendered result page.
//
// Paging is deliberately disabled: DDG requires a vqd token that is bound to
// the user agent, and requesting follow-up pages without it gets the client
// blocked. One page per query is what the endpoint reliably serves.
type duckduckgo struct{ *engine.Base }

func init() {
	engine.Register("duckduckgo", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &duckduckgo{Base: engine.NewBase(cfg, engine.Info{
			Name:       "duckduckgo",
			Key:        "duckduckgo",
			Shortcut:   "ddg",
			Categories: engine.JoinCategories("general"),
			Paging:     false,
			TimeRange:  true,
			Language:   true,
			SafeSearch: true,
			Weight:     1.0,
		})}, nil
	})
}

var ddgTimeRange = map[string]string{"day": "d", "week": "w", "month": "m", "year": "y"}

// ddgRegion builds the kl parameter ("us-en").
func ddgRegion(q *models.SearchQuery) string {
	// DDG's kl parameter is a market like "de-de" or the generic "wt-wt".
	if kl := traitRegion("duckduckgo", queryLocale(q)); kl != "" {
		return kl
	}
	lang := googleLang(q.Language)
	region := strings.ToLower(googleRegion(q.Locale))
	if region == "" {
		return lang + "-" + lang
	}
	return region + "-" + lang
}

func (d *duckduckgo) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	form := url.Values{}
	form.Set("q", q.Query)
	form.Set("kl", ddgRegion(q))
	if q.SafeSearch > 0 {
		form.Set("kp", fmt.Sprint(q.SafeSearch))
	}
	if df := engine.TimeRangeParam(q.TimeRange, ddgTimeRange); df != "" {
		form.Set("df", df)
	}

	req := netx.NewRequest(http.MethodPost, "https://html.duckduckgo.com/html/")
	req.Form = form
	// DDG takes the content language from the ad cookie ("de_DE").
	if ad := traitLanguage("duckduckgo", queryLocale(q)); ad != "" {
		req.AddCookie("ad", ad)
	}
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	req.SetHeader("Origin", "https://html.duckduckgo.com")
	req.SetHeader("Referer", "https://html.duckduckgo.com/")
	return req, nil
}

func (d *duckduckgo) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	body := resp.Text()
	lower := strings.ToLower(body)
	if strings.Contains(lower, "anomaly") || strings.Contains(lower, "unusual traffic") {
		return nil, fmt.Errorf("duckduckgo: CAPTCHA")
	}

	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("duckduckgo: parse error, empty document")
	}
	out := &engine.Results{}

	for _, item := range engine.Find(doc, `//div[contains(@class, "result") and not(contains(@class, "result--ad")) and .//a[contains(@class, "result__a")]]`) {
		link := engine.FindOne(item, `.//a[contains(@class, "result__a")]`)
		if link == nil {
			continue
		}
		href := engine.UnwrapDDGURL(engine.Attr(link, "href"))
		title := engine.Text(link)
		if href == "" || title == "" || strings.HasPrefix(href, "https://duckduckgo.com/y.js") {
			continue
		}
		content := engine.FindText(item, `.//a[contains(@class, "result__snippet")]`)
		if content == "" {
			content = engine.FindText(item, `.//div[contains(@class, "result__snippet")]`)
		}

		out.Add(d.Info().Name, models.Result{
			URL:     engine.AbsURL("https://html.duckduckgo.com", href),
			Title:   title,
			Content: content,
		})
	}

	for _, s := range engine.Find(doc, `//div[contains(@class, "results")]//a[contains(@class, "suggestion")]`) {
		out.Suggestions = append(out.Suggestions, engine.Text(s))
	}

	return out, nil
}
