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

// rubyGems searches rubygems.org through its public search API. The answer is a
// bare JSON array (no envelope) of gems, each carrying the gem page, the
// homepage the author declared, the current version and the download counter.
// The payload carries no timestamp, so PublishedDate stays nil rather than
// being guessed from the query time.
type rubyGems struct{ *engine.Base }

const (
	// rubyGemsSearchURL is the gem search endpoint.
	rubyGemsSearchURL = "https://rubygems.org/api/v1/search.json"
	// rubyGemsPageURL renders a gem page; used when a hit carries no
	// project_uri.
	rubyGemsPageURL = "https://rubygems.org/gems/"
	// rubyGemsDefaultUserAgent identifies this client. rubygems.org asks API
	// clients to describe themselves so their traffic can be recognised.
	rubyGemsDefaultUserAgent = "metasucherengine/1.0 (metasearch engine; +https://github.com/metasucherengine/metasucherengine)"
)

func init() {
	engine.Register("rubygems", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &rubyGems{Base: engine.NewBase(cfg, engine.Info{
			Name:       "rubygems",
			Key:        "rubygems",
			Shortcut:   "rg",
			Categories: engine.JoinCategories("it", "repos"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// rubyGem is one gem hit. The API returns more (licenses, sha, gem_uri,
// version_downloads, the *_uri family); decoding only what the result shows
// keeps the parser readable when new fields appear.
type rubyGem struct {
	Name        string `json:"name"`
	Info        string `json:"info"`
	Version     string `json:"version"`
	Downloads   int64  `json:"downloads"`
	HomepageURI string `json:"homepage_uri"`
	ProjectURI  string `json:"project_uri"`
	Authors     string `json:"authors"`
}

// rubyGemsUserAgent returns the identifying User-Agent. The settings entry may
// override it with a `user_agent` extra.
func rubyGemsUserAgent(cfg config.EngineConfig) string {
	if ua := strings.TrimSpace(cfg.ExtraStr("user_agent", "")); ua != "" {
		return ua
	}
	return rubyGemsDefaultUserAgent
}

func (r *rubyGems) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := r.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	// The endpoint serves a fixed page of 30 gems; there is no size parameter
	// to set, only the 1-based page number.
	args := url.Values{}
	args.Set("query", q.Query)
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, rubyGemsSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("User-Agent", rubyGemsUserAgent(r.Config()))
	return req, nil
}

func (r *rubyGems) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api []rubyGem
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("rubygems: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, item := range api {
		name := engine.CleanSpace(item.Name)
		if name == "" {
			continue
		}
		// project_uri is the gem page on rubygems.org. A hit without one still
		// resolves because the URL is derivable from the name.
		link := engine.UnwrapSearchURL(engine.CleanSpace(item.ProjectURI))
		if !strings.HasPrefix(link, "http") {
			link = rubyGemsPageURL + name
		}

		res := models.Result{
			URL:     link,
			Title:   name,
			Content: rubyGemsContent(item),
		}
		if meta := rubyGemsMeta(item); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(r.Info().Name, res)
	}

	return out, nil
}

// rubyGemsContent builds the snippet: the gem summary followed by the version
// and the download count the API reports as bare numbers.
func rubyGemsContent(item rubyGem) string {
	parts := make([]string, 0, 3)
	if info := engine.CleanSpace(item.Info); info != "" {
		parts = append(parts, info)
	}
	if version := engine.CleanSpace(item.Version); version != "" {
		parts = append(parts, "v"+version)
	}
	if item.Downloads > 0 {
		parts = append(parts, strconv.FormatInt(item.Downloads, 10)+" downloads")
	}
	return strings.Join(parts, " · ")
}

// rubyGemsMeta keeps the registry numbers and the author's homepage, which the
// snippet does not spell out.
func rubyGemsMeta(item rubyGem) map[string]string {
	meta := map[string]string{}
	if version := engine.CleanSpace(item.Version); version != "" {
		meta["version"] = version
	}
	if item.Downloads > 0 {
		meta["downloads"] = strconv.FormatInt(item.Downloads, 10)
	}
	if homepage := engine.CleanSpace(item.HomepageURI); strings.HasPrefix(homepage, "http") {
		meta["homepage"] = homepage
	}
	if authors := engine.CleanSpace(item.Authors); authors != "" {
		meta["author"] = authors
	}
	return meta
}
