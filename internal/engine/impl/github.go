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

// github searches repositories through GitHub's REST search API. There is no
// markup to scrape: the endpoint answers JSON, so the parser only has to know
// the field names. The catch is the unauthenticated rate limit — ten search
// requests per minute per IP — which arrives as a 403 and is therefore
// classified by netx as ErrBlocked ("access denied") instead of being parsed.
type github struct{ *engine.Base }

func init() {
	engine.Register("github", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &github{Base: engine.NewBase(cfg, engine.Info{
			Name:       "github",
			Key:        "github",
			Shortcut:   "gh",
			Categories: engine.JoinCategories("it", "repos"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// githubSearchURL is the repository search endpoint.
const githubSearchURL = "https://api.github.com/search/repositories"

// githubRepos is the subset of a search response the engine reads. GitHub
// returns far more (owner, license, urls of every sub-resource); decoding only
// what is displayed keeps the parser honest when fields move.
type githubRepos struct {
	Message string       `json:"message"`
	Items   []githubRepo `json:"items"`
}

// githubRepo is one repository hit.
type githubRepo struct {
	FullName        string `json:"full_name"`
	HTMLURL         string `json:"html_url"`
	Description     string `json:"description"`
	StargazersCount int    `json:"stargazers_count"`
	Language        string `json:"language"`
	UpdatedAt       string `json:"updated_at"`
	Archived        bool   `json:"archived"`
}

func (g *github) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := g.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("sort", "stars")
	args.Set("order", "desc")
	args.Set("per_page", "10")
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, githubSearchURL+"?"+args.Encode())
	// The version header pins the response schema; the Accept header asks for
	// the JSON media type instead of the legacy one.
	req.SetHeader("Accept", "application/vnd.github+json")
	req.SetHeader("X-GitHub-Api-Version", "2022-11-28")
	return req, nil
}

func (g *github) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api githubRepos
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("github: parse error: %w", err)
	}
	// A rejected call that still arrives as 200 carries a message instead of
	// items; report it rather than pretending the query had no hits.
	if len(api.Items) == 0 && api.Message != "" {
		return nil, fmt.Errorf("github: %s", api.Message)
	}

	out := &engine.Results{}
	for _, repo := range api.Items {
		link := engine.UnwrapSearchURL(engine.CleanSpace(repo.HTMLURL))
		title := engine.CleanSpace(repo.FullName)
		if title == "" || !strings.HasPrefix(link, "http") {
			continue
		}
		out.Add(g.Info().Name, models.Result{
			URL:           link,
			Title:         title,
			Content:       githubContent(repo),
			PublishedDate: engine.ParseDate(repo.UpdatedAt),
		})
	}
	return out, nil
}

// githubContent builds the snippet: the repository description followed by the
// facts GitHub only publishes as numbers or enums.
func githubContent(repo githubRepo) string {
	meta := make([]string, 0, 3)
	if repo.Language != "" {
		meta = append(meta, repo.Language)
	}
	meta = append(meta, strconv.Itoa(repo.StargazersCount)+" stars")
	if repo.Archived {
		meta = append(meta, "archived")
	}
	facts := strings.Join(meta, " · ")

	description := engine.CleanSpace(repo.Description)
	if description == "" {
		return facts
	}
	return description + " · " + facts
}
