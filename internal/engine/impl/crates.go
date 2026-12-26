package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// crates searches the crates.io registry API. The endpoint answers JSON with a
// crates[] array; crates.io refuses requests whose User-Agent does not name the
// client, so the header set in Request is mandatory, not cosmetic.
type crates struct{ *engine.Base }

const (
	// cratesSearchURL is the registry search endpoint.
	cratesSearchURL = "https://crates.io/api/v1/crates"
	// cratesPageURL renders a crate page; the API publishes no such link.
	cratesPageURL = "https://crates.io/crates/"
	// cratesPerPage matches the page size SearXNG-style engines report.
	cratesPerPage = 20
	// cratesDefaultUserAgent identifies this client, per crates.io's crawler
	// policy (<product>/<version> (<comment> <url>)).
	cratesDefaultUserAgent = "metasucherengine/1.0 (metasearch engine; +https://github.com/metasucherengine/metasucherengine)"
)

func init() {
	engine.Register("crates", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &crates{Base: engine.NewBase(cfg, engine.Info{
			Name:       "crates",
			Key:        "crates",
			Shortcut:   "crt",
			Categories: engine.JoinCategories("it", "repos"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// cratesSearch is the envelope: crates[] on success, errors[] on a refused
// request (those normally arrive as HTTP 400 and are classified by netx).
type cratesSearch struct {
	Crates []cratesCrate `json:"crates"`
	Errors []struct {
		Detail string `json:"detail"`
	} `json:"errors"`
	Meta struct {
		Total    int    `json:"total"`
		NextPage string `json:"next_page"`
	} `json:"meta"`
}

// cratesCrate is one hit.
type cratesCrate struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	MaxVersion  string `json:"max_version"`
	Downloads   int    `json:"downloads"`
	UpdatedAt   string `json:"updated_at"`
}

// cratesUserAgent returns the identifying User-Agent crates.io requires. The
// settings entry may override it with a `user_agent` extra.
func cratesUserAgent(cfg config.EngineConfig) string {
	if ua := strings.TrimSpace(cfg.ExtraStr("user_agent", "")); ua != "" {
		return ua
	}
	return cratesDefaultUserAgent
}

func (c *crates) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := c.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("per_page", strconv.Itoa(cratesPerPage))
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, cratesSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("User-Agent", cratesUserAgent(c.Config()))
	return req, nil
}

func (c *crates) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api cratesSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("crates: parse error: %w", err)
	}
	// A refused query that still arrives as 200 carries errors[] instead of
	// crates[]; report it rather than pretending there were no hits.
	if len(api.Crates) == 0 && len(api.Errors) > 0 {
		return nil, fmt.Errorf("crates: %s", api.Errors[0].Detail)
	}

	out := &engine.Results{}
	for _, item := range api.Crates {
		name := engine.CleanSpace(item.Name)
		if name == "" {
			continue
		}
		res := models.Result{
			URL:           cratesPageURL + name,
			Title:         name,
			Content:       cratesContent(item),
			PublishedDate: cratesDate(item.UpdatedAt),
		}
		if meta := cratesMeta(item); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(c.Info().Name, res)
	}

	return out, nil
}

// cratesContent builds the snippet: the crate description followed by the
// version and download count the API reports as bare numbers.
func cratesContent(item cratesCrate) string {
	parts := make([]string, 0, 3)
	if description := engine.CleanSpace(item.Description); description != "" {
		parts = append(parts, description)
	}
	if version := engine.CleanSpace(item.MaxVersion); version != "" {
		parts = append(parts, "v"+version)
	}
	if item.Downloads > 0 {
		parts = append(parts, strconv.Itoa(item.Downloads)+" downloads")
	}
	return strings.Join(parts, " · ")
}

// cratesMeta keeps the registry numbers the snippet does not spell out.
func cratesMeta(item cratesCrate) map[string]string {
	meta := map[string]string{}
	if version := engine.CleanSpace(item.MaxVersion); version != "" {
		meta["version"] = version
	}
	if item.Downloads > 0 {
		meta["downloads"] = strconv.Itoa(item.Downloads)
	}
	return meta
}

// cratesDate parses the registry timestamps ("2026-11-24T20:27:18.547702Z").
// The fractional seconds are why engine.ParseDate alone is not enough: its
// layouts stop at whole seconds.
func cratesDate(value string) *time.Time {
	value = engine.CleanSpace(value)
	if value == "" {
		return nil
	}
	if date := engine.ParseDate(value); date != nil {
		return date
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		utc := t.UTC()
		return &utc
	}
	return nil
}
