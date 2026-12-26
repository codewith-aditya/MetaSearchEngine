package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// Autocomplete support for the engines that expose a suggestion endpoint.
// Each method pair lives next to the engine it belongs to, in this file rather
// than in the engine files, so the search path and the suggestion path can be
// reviewed separately.
//
// All five endpoints answer the OpenSearch shape parsed by
// engine.ParseOpenSearchSuggestions.

// autocompleteUserAgent identifies us to the endpoints that reject browser
// user agents (MediaWiki answers 429 to those).
const autocompleteUserAgent = "metasucherengine/0.1 (metasearch; +https://github.com/metasucherengine/metasucherengine)"

// google ---------------------------------------------------------------------

func (g *google) AutocompleteRequest(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	if q == nil || strings.TrimSpace(q.Query) == "" {
		return nil, engine.ErrNoAutocomplete
	}
	args := url.Values{}
	args.Set("client", "firefox")
	args.Set("q", q.Query)
	args.Set("hl", googleLang(q.Language))

	req := netx.NewRequest(http.MethodGet, "https://suggestqueries.google.com/complete/search?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (g *google) AutocompleteResponse(ctx context.Context, resp *netx.Response, q *models.SearchQuery) ([]string, error) {
	return engine.ParseOpenSearchSuggestions(resp.Body)
}

// duckduckgo -----------------------------------------------------------------

func (d *duckduckgo) AutocompleteRequest(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	if q == nil || strings.TrimSpace(q.Query) == "" {
		return nil, engine.ErrNoAutocomplete
	}
	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("type", "list")
	args.Set("kl", ddgRegion(q))

	req := netx.NewRequest(http.MethodGet, "https://duckduckgo.com/ac/?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (d *duckduckgo) AutocompleteResponse(ctx context.Context, resp *netx.Response, q *models.SearchQuery) ([]string, error) {
	return engine.ParseOpenSearchSuggestions(resp.Body)
}

// brave ----------------------------------------------------------------------

func (b *brave) AutocompleteRequest(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	if q == nil || strings.TrimSpace(q.Query) == "" {
		return nil, engine.ErrNoAutocomplete
	}
	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("count", "8")
	if region := strings.ToLower(googleRegion(q.Locale)); region != "" {
		args.Set("country", region)
	}

	req := netx.NewRequest(http.MethodGet, "https://search.brave.com/api/suggest?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (b *brave) AutocompleteResponse(ctx context.Context, resp *netx.Response, q *models.SearchQuery) ([]string, error) {
	return engine.ParseOpenSearchSuggestions(resp.Body)
}

// bing -----------------------------------------------------------------------

func (b *bing) AutocompleteRequest(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	if q == nil || strings.TrimSpace(q.Query) == "" {
		return nil, engine.ErrNoAutocomplete
	}
	args := url.Values{}
	args.Set("query", q.Query)
	if lang := googleLang(q.Language); lang != "" {
		args.Set("language", lang)
	}

	req := netx.NewRequest(http.MethodGet, "https://api.bing.com/osjson.aspx?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (b *bing) AutocompleteResponse(ctx context.Context, resp *netx.Response, q *models.SearchQuery) ([]string, error) {
	return engine.ParseOpenSearchSuggestions(resp.Body)
}

// wikipedia ------------------------------------------------------------------

func (w *wikipedia) AutocompleteRequest(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	if q == nil || strings.TrimSpace(q.Query) == "" {
		return nil, engine.ErrNoAutocomplete
	}

	host := wikiHost(q.Language)
	if pinned := w.Config().Language; strings.TrimSpace(pinned) != "" {
		host = strings.TrimSpace(pinned)
	} else if override := w.Config().ExtraStr("language", ""); override != "" {
		host = override
	}

	args := url.Values{}
	args.Set("action", "opensearch")
	args.Set("search", q.Query)
	args.Set("limit", "10")
	args.Set("namespace", "0")
	args.Set("format", "json")

	req := netx.NewRequest(http.MethodGet, fmt.Sprintf("https://%s.wikipedia.org/w/api.php?%s", host, args.Encode()))
	req.SetHeader("Accept", "application/json")
	// MediaWiki rate limits generic browser identities; identify ourselves.
	req.SetHeader("User-Agent", autocompleteUserAgent)
	return req, nil
}

func (w *wikipedia) AutocompleteResponse(ctx context.Context, resp *netx.Response, q *models.SearchQuery) ([]string, error) {
	return engine.ParseOpenSearchSuggestions(resp.Body)
}
