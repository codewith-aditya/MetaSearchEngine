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

// packagist searches the Composer package registry through packagist.org's
// JSON search API. A hit is a vendor/package name with its description, the
// packagist page, the source repository, the download counter and the
// favourite count. The payload carries no timestamp, so PublishedDate stays
// nil rather than being guessed from the query time.
type packagist struct{ *engine.Base }

const (
	// packagistSearchURL is the package search endpoint.
	packagistSearchURL = "https://packagist.org/search.json"
	// packagistPageURL renders a package page, used when a hit carries no url.
	packagistPageURL = "https://packagist.org/packages/"
	// packagistDefaultUserAgent identifies this client. Packagist asks API
	// clients to describe themselves so abusive traffic can be told apart.
	packagistDefaultUserAgent = "metasucherengine/1.0 (metasearch engine; +https://github.com/metasucherengine/metasucherengine)"
)

func init() {
	engine.Register("packagist", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &packagist{Base: engine.NewBase(cfg, engine.Info{
			Name:       "packagist",
			Key:        "packagist",
			Shortcut:   "pk",
			Categories: engine.JoinCategories("it", "repos"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// packagistSearch is the envelope: total and next are informational, paging is
// driven by the page number.
type packagistSearch struct {
	Results []packagistPackage `json:"results"`
	Total   int                `json:"total"`
	Next    string             `json:"next"`
}

// packagistPackage is one hit. The API also publishes an abandoned flag for
// retired packages; decoding only what the result shows keeps the parser
// readable when new fields appear.
type packagistPackage struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	URL         string `json:"url"`
	Repository  string `json:"repository"`
	Downloads   int64  `json:"downloads"`
	Favers      int    `json:"favers"`
}

// packagistUserAgent returns the identifying User-Agent. The settings entry
// may override it with a `user_agent` extra.
func packagistUserAgent(cfg config.EngineConfig) string {
	if ua := strings.TrimSpace(cfg.ExtraStr("user_agent", "")); ua != "" {
		return ua
	}
	return packagistDefaultUserAgent
}

func (p *packagist) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := p.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	// The endpoint serves 15 packages per page by default; only the 1-based
	// page number is sent, which is what the site's own search does.
	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, packagistSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("User-Agent", packagistUserAgent(p.Config()))
	return req, nil
}

func (p *packagist) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api packagistSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("packagist: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, item := range api.Results {
		name := engine.CleanSpace(item.Name)
		if name == "" {
			continue
		}
		// url is the package page on packagist.org. A hit without one still
		// resolves because the URL is derivable from the name.
		link := engine.UnwrapSearchURL(engine.CleanSpace(item.URL))
		if !strings.HasPrefix(link, "http") {
			link = packagistPageURL + name
		}

		res := models.Result{
			URL:     link,
			Title:   name,
			Content: packagistContent(item),
		}
		if meta := packagistMeta(item); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(p.Info().Name, res)
	}

	return out, nil
}

// packagistContent builds the snippet: the package description followed by the
// download and favourite counters the API reports as bare numbers.
func packagistContent(item packagistPackage) string {
	parts := make([]string, 0, 3)
	if description := engine.CleanSpace(item.Description); description != "" {
		parts = append(parts, description)
	}
	if item.Downloads > 0 {
		parts = append(parts, strconv.FormatInt(item.Downloads, 10)+" downloads")
	}
	if item.Favers > 0 {
		parts = append(parts, strconv.Itoa(item.Favers)+" favers")
	}
	return strings.Join(parts, " · ")
}

// packagistMeta keeps the counters the snippet spells out plus the source
// repository, which the snippet has no room for.
func packagistMeta(item packagistPackage) map[string]string {
	meta := map[string]string{}
	if item.Downloads > 0 {
		meta["downloads"] = strconv.FormatInt(item.Downloads, 10)
	}
	if item.Favers > 0 {
		meta["favers"] = strconv.Itoa(item.Favers)
	}
	if repository := engine.CleanSpace(item.Repository); strings.HasPrefix(repository, "http") {
		meta["repository"] = repository
	}
	return meta
}
