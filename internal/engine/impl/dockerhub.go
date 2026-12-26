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

// dockerHub searches the Docker Hub image catalogue through the JSON API the
// website itself calls. A hit is a repository — "owner/name", or a bare name
// for the official images — plus the numbers Docker Hub ranks on (pull count,
// star count) and the official badge. The search payload carries no timestamp,
// so PublishedDate stays nil rather than being guessed from the query time.
type dockerHub struct{ *engine.Base }

const (
	// dockerHubSearchURL is the repository search endpoint.
	dockerHubSearchURL = "https://hub.docker.com/v2/search/repositories/"
	// dockerHubRepoURL renders an "owner/name" repository page.
	dockerHubRepoURL = "https://hub.docker.com/r/"
	// dockerHubOfficialURL renders an official image page. Official images
	// live under /_/ and not under /r/: hub.docker.com/r/postgres answers 404
	// while hub.docker.com/_/postgres answers 200.
	dockerHubOfficialURL = "https://hub.docker.com/_/"
	// dockerHubPerPage is the number of repositories asked for per page.
	dockerHubPerPage = 20
	// dockerHubDefaultUserAgent identifies this client. Hub's edge sits behind
	// Cloudflare and throttles unidentified traffic, so the request is named.
	dockerHubDefaultUserAgent = "metasucherengine/1.0 (metasearch engine; +https://github.com/metasucherengine/metasucherengine)"
)

func init() {
	engine.Register("dockerhub", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &dockerHub{Base: engine.NewBase(cfg, engine.Info{
			Name:       "dockerhub",
			Key:        "dockerhub",
			Shortcut:   "dh",
			Categories: engine.JoinCategories("it", "repos"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// dockerHubSearch is the envelope: count/next/previous plus results[].
type dockerHubSearch struct {
	Results []dockerHubRepo `json:"results"`
	Count   int             `json:"count"`
	Next    string          `json:"next"`
}

// dockerHubRepo is one image hit. The API also publishes repo_owner and
// is_automated; the page URL only needs the name and the official badge.
type dockerHubRepo struct {
	RepoName         string `json:"repo_name"`
	ShortDescription string `json:"short_description"`
	StarCount        int    `json:"star_count"`
	PullCount        int64  `json:"pull_count"`
	IsOfficial       bool   `json:"is_official"`
}

// dockerHubUserAgent returns the identifying User-Agent. The settings entry
// may override it with a `user_agent` extra.
func dockerHubUserAgent(cfg config.EngineConfig) string {
	if ua := strings.TrimSpace(cfg.ExtraStr("user_agent", "")); ua != "" {
		return ua
	}
	return dockerHubDefaultUserAgent
}

func (d *dockerHub) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := d.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("query", q.Query)
	args.Set("page_size", strconv.Itoa(dockerHubPerPage))
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, dockerHubSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("User-Agent", dockerHubUserAgent(d.Config()))
	return req, nil
}

func (d *dockerHub) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api dockerHubSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("dockerhub: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, item := range api.Results {
		name := engine.CleanSpace(item.RepoName)
		if name == "" {
			continue
		}
		res := models.Result{
			URL:     dockerHubPageURL(item),
			Title:   name,
			Content: dockerHubContent(item),
		}
		if meta := dockerHubMeta(item); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(d.Info().Name, res)
	}

	return out, nil
}

// dockerHubPageURL renders the human page of a repository. Official images
// have a bare name and live under /_/; everything else is "owner/name" under
// /r/. A bare name that is not badged official still belongs to the library
// namespace, so /r/library/<name> is the page that resolves.
func dockerHubPageURL(item dockerHubRepo) string {
	name := engine.CleanSpace(item.RepoName)
	namespaced := strings.Contains(name, "/")
	if item.IsOfficial && !namespaced {
		return dockerHubOfficialURL + name
	}
	if !namespaced {
		name = "library/" + name
	}
	return dockerHubRepoURL + name
}

// dockerHubContent builds the snippet: the short description, the official
// badge and the two counters, in the order a user scans them.
func dockerHubContent(item dockerHubRepo) string {
	parts := make([]string, 0, 4)
	if description := engine.CleanSpace(item.ShortDescription); description != "" {
		parts = append(parts, description)
	}
	if item.IsOfficial {
		parts = append(parts, "Official image")
	}
	if item.StarCount > 0 {
		parts = append(parts, strconv.Itoa(item.StarCount)+" stars")
	}
	if item.PullCount > 0 {
		parts = append(parts, strconv.FormatInt(item.PullCount, 10)+" pulls")
	}
	if len(parts) == 0 {
		// Untouched repositories have neither description nor counters; the
		// snippet stays non-empty so the hit is still renderable.
		return "Docker Hub image"
	}
	return strings.Join(parts, " · ")
}

// dockerHubMeta keeps the counters the snippet spells out plus the badge, in
// the metadata block the JSON API exposes.
func dockerHubMeta(item dockerHubRepo) map[string]string {
	meta := map[string]string{}
	if item.StarCount > 0 {
		meta["stars"] = strconv.Itoa(item.StarCount)
	}
	if item.PullCount > 0 {
		meta["pulls"] = strconv.FormatInt(item.PullCount, 10)
	}
	if item.IsOfficial {
		meta["official"] = "true"
	}
	return meta
}
