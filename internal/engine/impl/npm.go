package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// npm searches the public npm registry through the search API the website
// itself uses. Nothing is scraped: the payload is JSON and a hit is one
// objects[] entry, with the package metadata under package.* and the relevance
// number next to it under score.final.
type npm struct{ *engine.Base }

const (
	// npmSearchURL is the registry search endpoint.
	npmSearchURL = "https://registry.npmjs.org/-/v1/search"
	// npmPerPage is the largest page size the registry serves.
	npmPerPage = 20
	// npmPageURL renders a package page, used when a hit carries no links.npm.
	npmPageURL = "https://www.npmjs.com/package/"
)

func init() {
	engine.Register("npm", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &npm{Base: engine.NewBase(cfg, engine.Info{
			Name:       "npm",
			Key:        "npm",
			Shortcut:   "npm",
			Categories: engine.JoinCategories("it", "repos"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// npmSearch is the envelope of a search answer. total is informational only:
// paging is driven by the page number, not by counting hits.
type npmSearch struct {
	Objects []npmObject `json:"objects"`
	Total   int         `json:"total"`
}

// npmObject is one hit. The registry returns more (downloads, dependents,
// flags, keywords); decoding only what the result shows keeps the parser
// readable when new fields appear.
type npmObject struct {
	Package npmPackage `json:"package"`
	Score   struct {
		Final float64 `json:"final"`
	} `json:"score"`
}

// npmPackage is the metadata block of a hit.
type npmPackage struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     string `json:"version"`
	Date        string `json:"date"`
	Links       struct {
		NPM string `json:"npm"`
	} `json:"links"`
}

func (n *npm) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := n.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	// The registry pages with an offset, not with an index: from = (page-1)*size.
	args := url.Values{}
	args.Set("text", q.Query)
	args.Set("size", strconv.Itoa(npmPerPage))
	args.Set("from", strconv.Itoa((page-1)*npmPerPage))

	req := netx.NewRequest(http.MethodGet, npmSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (n *npm) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api npmSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("npm: parse error: %w", err)
	}

	// The registry already answers in score order; sorting on score.final makes
	// that explicit and keeps the ranking stable if the backend ever changes.
	objects := api.Objects
	sort.SliceStable(objects, func(i, j int) bool {
		return objects[i].Score.Final > objects[j].Score.Final
	})

	out := &engine.Results{}
	for _, object := range objects {
		name := engine.CleanSpace(object.Package.Name)
		if name == "" {
			continue
		}
		// links.npm is the package page on npmjs.com; a hit without one still
		// resolves because the URL is derivable from the name.
		link := engine.UnwrapSearchURL(engine.CleanSpace(object.Package.Links.NPM))
		if !strings.HasPrefix(link, "http") {
			link = npmPageURL + name
		}

		out.Add(n.Info().Name, models.Result{
			URL:           link,
			Title:         name,
			Content:       npmContent(object.Package),
			PublishedDate: npmDate(object.Package.Date),
		})
	}

	return out, nil
}

// npmContent builds the snippet: the package description followed by the
// version it describes.
func npmContent(pkg npmPackage) string {
	description := engine.CleanSpace(pkg.Description)
	version := engine.CleanSpace(pkg.Version)
	switch {
	case version == "":
		return description
	case description == "":
		return "v" + version
	default:
		return description + " · v" + version
	}
}

// npmDate parses the registry timestamps ("2026-12-04T19:07:31.532Z"). The
// fractional seconds are why engine.ParseDate alone is not enough: its layouts
// stop at whole seconds.
func npmDate(value string) *time.Time {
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
