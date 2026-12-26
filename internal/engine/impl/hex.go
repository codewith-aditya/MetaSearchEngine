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

// hex searches the Hex package registry (Elixir and Erlang) through the JSON
// API the website itself uses. The answer is a bare array of packages, not an
// envelope: one entry carries the name, the description under meta, the human
// page under html_url, the newest versions and the download counters.
//
// Hex answers 400 to a request without a User-Agent (verified 2026-12-27), so
// Request always sends the identifying one below; a `user_agent` extra in the
// settings entry overrides it.
type hex struct{ *engine.Base }

const (
	// hexSearchURL is the package search endpoint.
	hexSearchURL = "https://hex.pm/api/packages"
	// hexPackageURL renders a package page, used when html_url is missing.
	hexPackageURL = "https://hex.pm/packages/"
	// hexPerPage is the page size the endpoint is asked for; without it the
	// API returns 100 packages.
	hexPerPage = 20
	// hexDefaultUserAgent identifies this client. Hex requires a User-Agent
	// and asks API clients to say who they are.
	hexDefaultUserAgent = "metasucherengine/1.0 (metasearch engine; +https://github.com/metasucherengine/metasucherengine)"
)

func init() {
	engine.Register("hex", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &hex{Base: engine.NewBase(cfg, engine.Info{
			Name:       "hex",
			Key:        "hex",
			Shortcut:   "hex",
			Categories: engine.JoinCategories("it", "repos"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// hexPackage is one hit. releases[] is the full release history (newest
// insertion first, not newest version first), which is why the version comes
// from latest_stable_version/latest_version instead of releases[0]. configs,
// retirements and docs_html_url are not decoded because no result field uses
// them.
type hexPackage struct {
	Name                string `json:"name"`
	HTMLURL             string `json:"html_url"`
	LatestVersion       string `json:"latest_version"`
	LatestStableVersion string `json:"latest_stable_version"`
	UpdatedAt           string `json:"updated_at"`
	Repository          string `json:"repository"`
	Downloads           struct {
		All int64 `json:"all"`
	} `json:"downloads"`
	Meta struct {
		Description string            `json:"description"`
		Licenses    []string          `json:"licenses"`
		Links       map[string]string `json:"links"`
	} `json:"meta"`
}

// hexUserAgent returns the identifying User-Agent Hex requires. The settings
// entry may override it with a `user_agent` extra.
func hexUserAgent(cfg config.EngineConfig) string {
	if ua := strings.TrimSpace(cfg.ExtraStr("user_agent", "")); ua != "" {
		return ua
	}
	return hexDefaultUserAgent
}

func (h *hex) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := h.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	// Hex is 1-based and sorts on a named field; downloads puts the packages a
	// reader is most likely to want first. "total_downloads" is the documented
	// alias and returns the same order (both verified 2026-12-27).
	args := url.Values{}
	args.Set("search", q.Query)
	args.Set("sort", "downloads")
	args.Set("page", strconv.Itoa(page))
	args.Set("per_page", strconv.Itoa(hexPerPage))

	req := netx.NewRequest(http.MethodGet, hexSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("User-Agent", hexUserAgent(h.Config()))
	return req, nil
}

func (h *hex) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var packages []hexPackage
	if err := json.Unmarshal(resp.Body, &packages); err != nil {
		return nil, fmt.Errorf("hex: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, pkg := range packages {
		name := engine.CleanSpace(pkg.Name)
		if name == "" {
			continue
		}
		// html_url is the human page; a hit without one still resolves because
		// the URL is derivable from the name.
		link := engine.UnwrapSearchURL(engine.CleanSpace(pkg.HTMLURL))
		if !strings.HasPrefix(link, "http") {
			link = hexPackageURL + name
		}

		res := models.Result{
			URL:           link,
			Title:         name,
			Content:       hexContent(pkg),
			PublishedDate: hexDate(pkg.UpdatedAt),
		}
		if meta := hexMeta(pkg); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(h.Info().Name, res)
	}

	return out, nil
}

// hexContent builds the snippet: the package description followed by the
// version it describes and the all-time download counter.
func hexContent(pkg hexPackage) string {
	parts := make([]string, 0, 3)
	if description := engine.CleanSpace(pkg.Meta.Description); description != "" {
		parts = append(parts, description)
	}
	if version := hexVersion(pkg); version != "" {
		parts = append(parts, "v"+version)
	}
	if pkg.Downloads.All > 0 {
		parts = append(parts, strconv.FormatInt(pkg.Downloads.All, 10)+" downloads")
	}
	return strings.Join(parts, " · ")
}

// hexVersion prefers the newest stable release: latest_version can be a
// pre-release (jason publishes 1.5.0-alpha.2 while 1.4.5 is stable).
func hexVersion(pkg hexPackage) string {
	if version := engine.CleanSpace(pkg.LatestStableVersion); version != "" {
		return version
	}
	return engine.CleanSpace(pkg.LatestVersion)
}

// hexMeta keeps the numbers and labels the snippet has no room for.
func hexMeta(pkg hexPackage) map[string]string {
	meta := map[string]string{}
	if version := hexVersion(pkg); version != "" {
		meta["version"] = version
	}
	if pkg.Downloads.All > 0 {
		meta["downloads"] = strconv.FormatInt(pkg.Downloads.All, 10)
	}
	if licenses := engine.CleanSpace(strings.Join(pkg.Meta.Licenses, ", ")); licenses != "" {
		meta["license"] = licenses
	}
	if repository := engine.CleanSpace(pkg.Repository); repository != "" {
		meta["repository"] = repository
	}
	// meta.links is free-form (GitHub, Source code, Documentation, ...); keep
	// the first source link when it is a real URL.
	for _, key := range []string{"GitHub", "Source code", "Repository", "GitLab"} {
		if link := engine.CleanSpace(pkg.Meta.Links[key]); strings.HasPrefix(link, "http") {
			meta["source"] = link
			break
		}
	}
	return meta
}

// hexDate parses the registry timestamps ("2026-05-05T14:34:54.953586Z"). The
// fractional seconds are why engine.ParseDate alone is not enough: its layouts
// stop at whole seconds.
func hexDate(value string) *time.Time {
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
