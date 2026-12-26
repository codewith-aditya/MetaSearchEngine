package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// duckduckgoImages is the DuckDuckGo IMAGE engine. Unlike the web engine it is
// a JSON endpoint (i.js) rather than a rendered document, so the parser reads
// the payload's own fields instead of XPath.
//
// LIMITATION — the i.js endpoint is a two-step protocol and this engine can
// only perform the second step. DuckDuckGo never serves image results without
// a vqd token, and that token has to be scraped from
// https://duckduckgo.com/?q=<query>&iax=images&ia=images first (either from a
// `vqd=<value>` occurrence in the page or from the page's "vqd" JSON field);
// the token is derived per query and cannot be reused for a different one. The
// engine contract allows exactly one HTTP call per engine, so Request only
// builds the i.js call and Response reports the missing/rejected token as an
// error instead of panicking or returning a silently empty result list. An
// operator who wants this engine to answer can put a current token in the
// engine's settings entry as `vqd:`; Request then sends it.
//
// Measured live while writing this file (2026-12-26, DuckDuckGo i.js):
//   - vqd present + Safari user agent: HTTP 200, application/json, 93 results,
//     fields ads/next/query/queryEncoded/query_expansions/response_type/
//     results/vqd.
//   - vqd absent, or a token minted for another query, or a Chrome/Firefox/curl
//     user agent, or repeated requests in a short window: HTTP 202 with
//     {"challenge": {...}, "response_type": "botnet_challenge"}. 202 is a 2xx
//     status, so netx hands the challenge body to Response.
type duckduckgoImages struct{ *engine.Base }

func init() {
	engine.Register("duckduckgo_images", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &duckduckgoImages{Base: engine.NewBase(cfg, engine.Info{
			Name:       "duckduckgo images",
			Key:        "duckduckgo_images",
			Shortcut:   "ddi",
			Categories: engine.JoinCategories("images"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// ddgImagesUA is the browser identity i.js still answers with a result set.
// netx rotates a pool of Chrome/Firefox/Edge identities; DuckDuckGo challenges
// those on this endpoint, so the engine sets its own User-Agent (which netx
// documents as the supported escape hatch).
const ddgImagesUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) " +
	"AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Safari/605.1.15"

// ddgImagesEndpoint is the image JSON endpoint.
const ddgImagesEndpoint = "https://duckduckgo.com/i.js"

// ddgImagesAPI is the subset of the i.js payload the engine reads.
type ddgImagesAPI struct {
	Query        string `json:"query"`
	Next         string `json:"next"`
	ResponseType string `json:"response_type"`
	// Challenge is present on the bot challenge (HTTP 202) answer.
	Challenge json.RawMessage `json:"challenge"`
	// VQD maps the query to its token; kept for diagnostics only.
	VQD json.RawMessage `json:"vqd"`
	// QueryExpansions are the "related searches" cards of the payload.
	QueryExpansions []struct {
		DisplayText string `json:"displayText"`
	} `json:"query_expansions"`
	Results []ddgImagesItem `json:"results"`
}

// ddgImagesItem is one image hit.
type ddgImagesItem struct {
	Title     string `json:"title"`
	URL       string `json:"url"`
	Image     string `json:"image"`
	Thumbnail string `json:"thumbnail"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

// vqd returns the token configured for this engine, if any.
func (d *duckduckgoImages) vqd() string {
	return strings.TrimSpace(d.Config().ExtraStr("vqd", ""))
}

// ddgImagesTokenError is the message reported when i.js refuses the call. It
// names the missing step so the operator can fix it without reading the source.
func ddgImagesTokenError(query string) error {
	return fmt.Errorf(
		"duckduckgo images: vqd token missing or rejected: i.js needs a token scraped from "+
			"https://duckduckgo.com/?q=%s&iax=images&ia=images first, which is a second HTTP request "+
			"the engine contract does not allow; set a current token in the engine's \"vqd\" setting",
		url.QueryEscape(query))
}

func (d *duckduckgoImages) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := 1
	if d.Info().Paging {
		if q.PageNo > 1 {
			page = q.PageNo
		}
	}

	// i.js is picky about the literal `f=,,,` form (it is what the endpoint's
	// own `next` link uses), so the query string is assembled by hand instead
	// of letting url.Values percent-encode the commas.
	var b strings.Builder
	b.WriteString(ddgImagesEndpoint)
	b.WriteString("?l=wt-wt&o=json&q=")
	b.WriteString(url.QueryEscape(q.Query))
	if token := d.vqd(); token != "" {
		b.WriteString("&vqd=")
		b.WriteString(url.QueryEscape(token))
	}
	b.WriteString("&f=,,,&p=")
	b.WriteString(strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, b.String())
	req.SetHeader("User-Agent", ddgImagesUA)
	req.SetHeader("Accept", "*/*")
	req.SetHeader("Referer", "https://duckduckgo.com/")
	// netx always adds a desktop navigation header block on top of the engine's
	// headers: Accept-Language en-US,en;q=0.8 plus Sec-Fetch-Dest/Mode/Site and
	// Upgrade-Insecure-Requests. i.js answers exactly that shape with a bot
	// challenge (measured: 202 botnet_challenge) and only serves JSON to the
	// plain XHR shape below. The contract can override a header but not delete
	// it, so those four netx headers are blanked — measured: the same request
	// with them sent empty returns 200 with the result set.
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	for _, header := range []string{"Sec-Fetch-Dest", "Sec-Fetch-Mode", "Sec-Fetch-Site", "Upgrade-Insecure-Requests"} {
		req.SetHeader(header, "")
	}
	return req, nil
}

func (d *duckduckgoImages) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	if len(resp.Body) == 0 {
		return nil, fmt.Errorf("duckduckgo images: empty response")
	}

	var api ddgImagesAPI
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("duckduckgo images: parse error, the endpoint answered with something other than i.js JSON: %w", err)
	}

	// The challenge arrives as HTTP 202, which netx treats as success.
	if len(api.Challenge) > 0 || api.ResponseType == "botnet_challenge" {
		return nil, ddgImagesTokenError(q.Query)
	}

	if len(api.Results) == 0 {
		if d.vqd() == "" {
			return nil, ddgImagesTokenError(q.Query)
		}
		// A valid token that simply matched nothing is not an error.
		out := &engine.Results{}
		for _, exp := range api.QueryExpansions {
			if text := engine.CleanSpace(exp.DisplayText); text != "" {
				out.Suggestions = append(out.Suggestions, text)
			}
		}
		return out, nil
	}

	out := &engine.Results{}
	for _, item := range api.Results {
		link := engine.UnwrapDDGURL(engine.CleanSpace(item.URL))
		title := engine.CleanSpace(engine.Unescape(item.Title))
		if !strings.HasPrefix(link, "http") || title == "" {
			continue
		}
		res := models.Result{
			URL:          link,
			Title:        title,
			ImgSrc:       engine.UnwrapDDGURL(engine.CleanSpace(item.Image)),
			ThumbnailSrc: engine.UnwrapDDGURL(engine.CleanSpace(item.Thumbnail)),
		}
		// i.js carries no snippet; the only per-image metadata is the original
		// resolution, which is shown where the UI prints a content line.
		if item.Width > 0 && item.Height > 0 {
			res.Content = fmt.Sprintf("%d x %d", item.Width, item.Height)
		}
		out.Add(d.Info().Name, res)
	}

	for _, exp := range api.QueryExpansions {
		if text := engine.CleanSpace(exp.DisplayText); text != "" {
			out.Suggestions = append(out.Suggestions, text)
		}
	}

	return out, nil
}
