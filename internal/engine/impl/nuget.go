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

// nuGet searches the NuGet gallery through the Azure search service the
// nuget.org website itself queries. A hit is a package id with its description,
// the current version, the download counter, the authors and the project's own
// homepage; the package page is built from the id and the version, because the
// payload only publishes API urls (@id, registration). The payload carries no
// timestamp, so PublishedDate stays nil rather than being guessed from the
// query time.
type nuGet struct{ *engine.Base }

const (
	// nuGetSearchURL is the package search endpoint.
	nuGetSearchURL = "https://azuresearch-usnc.nuget.org/query"
	// nuGetPageURL renders a package version page on the gallery.
	nuGetPageURL = "https://www.nuget.org/packages/"
	// nuGetPerPage is the number of packages the search service is asked for.
	nuGetPerPage = 20
	// nuGetDefaultUserAgent identifies this client to the search service,
	// which shares its quota across nuget.org clients.
	nuGetDefaultUserAgent = "metasucherengine/1.0 (metasearch engine; +https://github.com/metasucherengine/metasucherengine)"
)

func init() {
	engine.Register("nuget", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &nuGet{Base: engine.NewBase(cfg, engine.Info{
			Name:       "nuget",
			Key:        "nuget",
			Shortcut:   "ng",
			Categories: engine.JoinCategories("it", "repos"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// nuGetSearch is the envelope: totalHits plus data[]. The @context block is
// ignored; it only names the OData vocabulary.
type nuGetSearch struct {
	Data      []nuGetPackage `json:"data"`
	TotalHits int            `json:"totalHits"`
}

// nuGetPackage is one hit. The service returns far more (owners, tags, icon
// urls, the whole versions[] history, vulnerabilities); decoding only what the
// result shows keeps the parser readable when new fields appear. The display
// title the service publishes ("Json.NET" for Newtonsoft.Json) is deliberately
// ignored: a hit is named by its package id.
type nuGetPackage struct {
	ID             string   `json:"id"`
	Version        string   `json:"version"`
	Description    string   `json:"description"`
	Summary        string   `json:"summary"`
	ProjectURL     string   `json:"projectUrl"`
	TotalDownloads int64    `json:"totalDownloads"`
	Authors        []string `json:"authors"`
	Verified       bool     `json:"verified"`
}

// nuGetUserAgent returns the identifying User-Agent. The settings entry may
// override it with a `user_agent` extra.
func nuGetUserAgent(cfg config.EngineConfig) string {
	if ua := strings.TrimSpace(cfg.ExtraStr("user_agent", "")); ua != "" {
		return ua
	}
	return nuGetDefaultUserAgent
}

func (n *nuGet) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := n.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	// The service pages with an offset, not with an index: skip = (page-1)*size.
	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("skip", strconv.Itoa((page-1)*nuGetPerPage))
	args.Set("take", strconv.Itoa(nuGetPerPage))

	req := netx.NewRequest(http.MethodGet, nuGetSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("User-Agent", nuGetUserAgent(n.Config()))
	return req, nil
}

func (n *nuGet) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api nuGetSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("nuget: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, item := range api.Data {
		id := engine.CleanSpace(item.ID)
		if id == "" {
			continue
		}
		res := models.Result{
			URL:     nuGetPageURLFor(item),
			Title:   id,
			Content: nuGetContent(item),
		}
		if meta := nuGetMeta(item); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(n.Info().Name, res)
	}

	return out, nil
}

// nuGetPageURLFor builds the gallery page of the hit. api.nuget.org links are
// deliberately not used: @id and registration point at JSON documents, not at
// a page a reader can open.
func nuGetPageURLFor(item nuGetPackage) string {
	id := url.PathEscape(engine.CleanSpace(item.ID))
	version := engine.CleanSpace(item.Version)
	if version == "" {
		return nuGetPageURL + id
	}
	return nuGetPageURL + id + "/" + url.PathEscape(version)
}

// nuGetContent builds the snippet: the package description (summary is the
// fallback the gallery itself uses), the current version and the download
// count the service reports as a bare number.
func nuGetContent(item nuGetPackage) string {
	parts := make([]string, 0, 3)
	description := engine.FirstNonEmpty(engine.CleanSpace(item.Description), engine.CleanSpace(item.Summary))
	if description != "" {
		parts = append(parts, description)
	}
	if version := engine.CleanSpace(item.Version); version != "" {
		parts = append(parts, "v"+version)
	}
	if item.TotalDownloads > 0 {
		parts = append(parts, strconv.FormatInt(item.TotalDownloads, 10)+" downloads")
	}
	return strings.Join(parts, " · ")
}

// nuGetMeta keeps the registry numbers, the authors and the project homepage,
// none of which the snippet has room for.
func nuGetMeta(item nuGetPackage) map[string]string {
	meta := map[string]string{}
	if version := engine.CleanSpace(item.Version); version != "" {
		meta["version"] = version
	}
	if item.TotalDownloads > 0 {
		meta["downloads"] = strconv.FormatInt(item.TotalDownloads, 10)
	}
	if authors := engine.CleanSpace(strings.Join(item.Authors, ", ")); authors != "" {
		meta["author"] = authors
	}
	if project := engine.CleanSpace(item.ProjectURL); strings.HasPrefix(project, "http") {
		meta["project_url"] = project
	}
	if item.Verified {
		meta["verified"] = "true"
	}
	return meta
}
