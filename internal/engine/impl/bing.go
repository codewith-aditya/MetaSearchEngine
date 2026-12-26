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

// bing is the Bing WEB engine. Result links are wrapped in bing.com/ck/a
// redirects which carry the target as base64url in the u parameter.
type bing struct{ *engine.Base }

func init() {
	engine.Register("bing", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &bing{Base: engine.NewBase(cfg, engine.Info{
			Name:       "bing",
			Key:        "bing",
			Shortcut:   "bi",
			Categories: engine.JoinCategories("general"),
			Paging:     true,
			MaxPage:    10,
			Language:   true,
			SafeSearch: true,
			Weight:     1.0,
		})}, nil
	})
}

var bingSafe = map[int]string{0: "off", 1: "moderate", 2: "strict"}

func (b *bing) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("adlt", engine.SafeSearchParam(q.SafeSearch, bingSafe))
	locale := queryLocale(q)
	// Bing's recommended locale signal is the market code ("de-DE"); the
	// language and country parameters are kept as a fallback for the locales
	// the market table does not cover.
	if market := traitRegion("bing", locale); market != "" {
		args.Set("mkt", market)
	}
	if lang := googleLang(q.Language); lang != "" {
		args.Set("setlang", lang)
	}
	if region := googleRegion(q.Locale); region != "" {
		args.Set("cc", strings.ToLower(region))
	}
	if page > 1 {
		args.Set("first", fmt.Sprint((page-1)*10+1))
	}

	req := netx.NewRequest(http.MethodGet, "https://www.bing.com/search?"+args.Encode())
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	return req, nil
}

func (b *bing) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("bing: parse error, empty document")
	}
	out := &engine.Results{}

	for _, item := range engine.Find(doc, `//ol[@id="b_results"]/li[contains(@class, "b_algo")]`) {
		link := engine.FindOne(item, `.//h2/a`)
		if link == nil {
			continue
		}
		href := engine.Attr(link, "href")
		title := engine.Text(link)
		if href == "" || title == "" {
			continue
		}
		href = engine.UnwrapBingURL(href)

		content := engine.FindText(item, `.//p[contains(@class, "b_lineclamp")]`)
		if content == "" {
			content = engine.FindText(item, `.//p`)
		}

		out.Add(b.Info().Name, models.Result{
			URL:     engine.AbsURL("https://www.bing.com", href),
			Title:   title,
			Content: content,
		})
	}

	for _, s := range engine.Find(doc, `//div[contains(@class, "b_suggestionText")]`) {
		if text := engine.Text(s); text != "" {
			out.Suggestions = append(out.Suggestions, text)
		}
	}

	return out, nil
}
