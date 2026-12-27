package impl

import (
	"context"
	"encoding/json"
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

// mediawiki is a config-driven MediaWiki engine: one adapter serves every wiki
// that exposes the action API (Wiktionary, Wikibooks, Wikivoyage, Wikspecies,
// the Arch/NixOS/Minecraft wikis, private wikis, ...).
//
// Settings entry:
//
//   - name: wiktionary
//     engine: mediawiki
//     shortcut: wikt
//     categories: [general]
//     base_url: "https://en.wiktionary.org"
//     namespaces: "0"            # optional, default 0 (main namespace)
//     max_results: 10            # optional
//
// The parser is the same shape as the wikipedia/wikisource engines: generator=
// search plus extracts, page images and canonical URLs in one request.
type mediawiki struct{ *engine.Base }

// mediawikiUA identifies us: MediaWiki answers 429 to generic browser agents.
const mediawikiUA = "metasucherengine/0.1 (metasearch)"

// defaultMediawikiAPI is the usual API path of a MediaWiki install.
const defaultMediawikiAPI = "/w/api.php"

func init() {
	engine.Register("mediawiki", func(cfg config.EngineConfig) (engine.Engine, error) {
		if strings.TrimSpace(cfg.ExtraStr("base_url", "")) == "" {
			// Without a wiki this engine has nowhere to go; refuse at start-up
			// instead of failing every query.
			return nil, fmt.Errorf("mediawiki engine %q needs base_url", cfg.Name)
		}
		timeout := 8 * time.Second
		return &mediawiki{Base: engine.NewBase(cfg, engine.Info{
			Name:       cfg.Name,
			Key:        "mediawiki",
			Categories: engine.JoinCategories("general"),
			Paging:     true,
			MaxPage:    10,
			Timeout:    timeout,
			Weight:     1.0,
		})}, nil
	})
}

// mediawikiAPI is the subset of the response this engine reads.
type mediawikiAPI struct {
	Query struct {
		Pages []struct {
			Title     string `json:"title"`
			Index     int    `json:"index"`
			FullURL   string `json:"fullurl"`
			Extract   string `json:"extract"`
			PageID    int    `json:"pageid"`
			Thumbnail *struct {
				Source string `json:"source"`
			} `json:"thumbnail"`
		} `json:"pages"`
	} `json:"query"`
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
}

func (m *mediawiki) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	base := strings.TrimRight(strings.TrimSpace(m.Config().ExtraStr("base_url", "")), "/")
	if base == "" {
		return nil, engine.ErrNoAutocomplete
	}
	apiPath := m.Config().ExtraStr("api_path", defaultMediawikiAPI)
	if !strings.HasPrefix(apiPath, "/") {
		apiPath = "/" + apiPath
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	limit := m.Config().ExtraInt("max_results", 10)
	if limit <= 0 || limit > 50 {
		limit = 10
	}

	args := url.Values{}
	args.Set("action", "query")
	args.Set("format", "json")
	args.Set("formatversion", "2")
	args.Set("generator", "search")
	args.Set("gsrsearch", q.Query)
	args.Set("gsrlimit", fmt.Sprint(limit))
	args.Set("gsroffset", fmt.Sprint((page-1)*limit))
	if ns := strings.TrimSpace(m.Config().ExtraStr("namespaces", "0")); ns != "" {
		args.Set("gsrnamespace", ns)
	}
	args.Set("prop", "extracts|pageimages|info|description")
	args.Set("inprop", "url")
	args.Set("exintro", "1")
	args.Set("explaintext", "1")
	args.Set("exchars", "320")
	args.Set("piprop", "thumbnail")
	args.Set("pithumbsize", "300")
	args.Set("redirects", "1")

	req := netx.NewRequest(http.MethodGet, base+apiPath+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("User-Agent", mediawikiUA)
	return req, nil
}

func (m *mediawiki) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api mediawikiAPI
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("mediawiki: parse error: %w", err)
	}
	if api.Error != nil {
		return nil, fmt.Errorf("mediawiki: %s: %s", api.Error.Code, api.Error.Info)
	}

	pages := api.Query.Pages
	// generator=search does not guarantee order; sort by the search index.
	for i := 1; i < len(pages); i++ {
		for j := i; j > 0 && pages[j-1].Index > pages[j].Index; j-- {
			pages[j-1], pages[j] = pages[j], pages[j-1]
		}
	}

	out := &engine.Results{}
	for _, page := range pages {
		if page.Title == "" || page.FullURL == "" {
			continue
		}
		content := engine.CleanSpace(page.Extract)
		content = mediawikiClip(content, 300, "…")
		res := models.Result{
			URL:     page.FullURL,
			Title:   page.Title,
			Content: content,
		}
		if page.Thumbnail != nil && page.Thumbnail.Source != "" {
			res.ThumbnailSrc = page.Thumbnail.Source
			res.ImgSrc = page.Thumbnail.Source
		}
		out.Add(m.Info().Name, res)
	}
	return out, nil
}

// mediawikiClip shortens text to max runes, ellipsis included.
func mediawikiClip(text string, max int, suffix string) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return strings.TrimSpace(string(runes[:max-len([]rune(suffix))])) + suffix
}
