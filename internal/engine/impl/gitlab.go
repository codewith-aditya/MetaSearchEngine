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

// gitlab searches public projects through the GitLab v4 REST API, most starred
// first. Anonymous access is enough for public projects; a self hosted
// instance can be selected with the settings option `base_url`.
type gitlab struct{ *engine.Base }

const (
	gitlabDefaultBase  = "https://gitlab.com"
	gitlabProjectsAPI  = "/api/v4/projects"
	gitlabPerPage      = 20
	gitlabSnippetRunes = 300
)

func init() {
	engine.Register("gitlab", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &gitlab{Base: engine.NewBase(cfg, engine.Info{
			Name:       "gitlab",
			Key:        "gitlab",
			Shortcut:   "gl",
			Categories: engine.JoinCategories("it", "repos"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// glProject is the subset of a GitLab project the engine reads. description is
// null for many projects, which decodes to "".
type glProject struct {
	Name              string `json:"name"`
	PathWithNamespace string `json:"path_with_namespace"`
	WebURL            string `json:"web_url"`
	Description       string `json:"description"`
	StarCount         int    `json:"star_count"`
	ForksCount        int    `json:"forks_count"`
	LastActivityAt    string `json:"last_activity_at"`
}

func (g *gitlab) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}

	base := strings.TrimRight(strings.TrimSpace(g.Config().ExtraStr("base_url", "")), "/")
	if base == "" {
		base = gitlabDefaultBase
	}

	args := url.Values{}
	args.Set("search", q.Query)
	args.Set("order_by", "star_count")
	args.Set("sort", "desc")
	args.Set("per_page", strconv.Itoa(gitlabPerPage))
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, base+gitlabProjectsAPI+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (g *gitlab) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var projects []glProject
	if err := json.Unmarshal(resp.Body, &projects); err != nil {
		return nil, fmt.Errorf("gitlab: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, project := range projects {
		link := strings.TrimSpace(project.WebURL)
		if link == "" {
			continue
		}
		title := engine.CleanSpace(project.Name)
		if title == "" {
			title = engine.CleanSpace(project.PathWithNamespace)
		}
		if title == "" {
			continue
		}
		link = engine.UnwrapSearchURL(link)
		if !strings.HasPrefix(link, "http") {
			continue
		}

		res := models.Result{
			URL:           link,
			Title:         title,
			Content:       glSnippet(project),
			PublishedDate: engine.ParseDate(project.LastActivityAt),
		}
		if meta := glMeta(project); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(g.Info().Name, res)
	}

	return out, nil
}

// glSnippet renders "<stars> · <forks> · <description>".
func glSnippet(project glProject) string {
	parts := []string{
		strconv.Itoa(project.StarCount) + " stars",
		strconv.Itoa(project.ForksCount) + " forks",
	}
	if description := glClip(engine.Unescape(project.Description), gitlabSnippetRunes); description != "" {
		parts = append(parts, description)
	}
	return strings.Join(parts, " · ")
}

// glClip truncates s to at most max runes, marking the cut.
func glClip(s string, max int) string {
	s = engine.CleanSpace(s)
	if max <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return strings.TrimSpace(string(runes[:max])) + "…"
}

// glMeta keeps the project identity and counters around for the UI.
func glMeta(project glProject) map[string]string {
	meta := map[string]string{
		"stars": strconv.Itoa(project.StarCount),
		"forks": strconv.Itoa(project.ForksCount),
	}
	if path := strings.TrimSpace(project.PathWithNamespace); path != "" {
		meta["path_with_namespace"] = path
	}
	return meta
}
