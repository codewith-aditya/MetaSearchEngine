package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// sourcegraph searches Sourcegraph's public code host index for repositories.
//
// The stream endpoint is a Server-Sent Events feed, not JSON: one "event:
// matches" block carries a JSON array of matches, and the engine reads exactly
// that block type. Everything the feed sends around it (filters, progress, done)
// describes the search rather than a result.
//
// The query carries type:repo. Anonymous content search is not available: with
// no credentials, "context:global lang:go json.Unmarshal" and "json parser"
// both answer 200 with "matchCount":0 for every query, while the same feed with
// type:repo answers matches (verified 2026-12-27, twice, minutes apart). The
// engine therefore asks for the one thing the public feed still answers — the
// repositories whose name carries the query — instead of shipping a page of
// empty match lists.
//
// There is no page parameter (display caps the result count), so the engine is
// single page.
type sourcegraph struct{ *engine.Base }

const (
	// sourcegraphStreamURL is the public event stream.
	sourcegraphStreamURL = "https://sourcegraph.com/.api/search/stream"
	// sourcegraphRepoURL renders a repository page.
	sourcegraphRepoURL = "https://sourcegraph.com/r/"
	// sourcegraphDisplay caps the number of matches the feed returns.
	sourcegraphDisplay = 20
	// sourcegraphSnippetRunes is the display budget, ellipsis included.
	sourcegraphSnippetRunes = 300
)

func init() {
	engine.Register("sourcegraph", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newSourcegraphEngine(cfg), nil
	})
}

// newSourcegraphEngine builds the engine with its default metadata. The test
// calls it directly, so it asserts the same Info the registry serves.
func newSourcegraphEngine(cfg config.EngineConfig) *sourcegraph {
	return &sourcegraph{Base: engine.NewBase(cfg, engine.Info{
		Name:       "sourcegraph",
		Key:        "sourcegraph",
		Shortcut:   "sg",
		Categories: engine.JoinCategories("it", "repos"),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

// sourcegraphMatch is one entry of a matches block. Code matches carry a path
// and line ranges; the engine only reads repository matches, so those fields
// are not decoded.
type sourcegraphMatch struct {
	Type         string   `json:"type"`
	Repository   string   `json:"repository"`
	Description  string   `json:"description"`
	RepoStars    int      `json:"repoStars"`
	Topics       []string `json:"topics"`
	ExternalType string   `json:"externalServiceType"`
}

func (s *sourcegraph) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// The feed has no page parameter: display caps the answer.
	if page := q.PageNo; page > 1 {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", sourcegraphQuery(q.Query))
	args.Set("v", "V3")
	args.Set("t", "keyword")
	args.Set("display", fmt.Sprintf("%d", sourcegraphDisplay))

	req := netx.NewRequest(http.MethodGet, sourcegraphStreamURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/event-stream")
	return req, nil
}

// sourcegraphQuery pins the search to repositories. A caller that already asked
// for a result type keeps its choice.
func sourcegraphQuery(query string) string {
	query = engine.CleanSpace(query)
	if strings.Contains(query, "type:") {
		return query
	}
	if query == "" {
		return "type:repo"
	}
	return query + " type:repo"
}

func (s *sourcegraph) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	out := &engine.Results{}
	seen := map[string]bool{}

	for _, match := range sourcegraphMatches(resp.Text()) {
		if match.Type != "" && match.Type != "repo" {
			// A content match would need a file URL; only repositories are
			// asked for, so anything else is skipped rather than mislinked.
			continue
		}
		repository := engine.CleanSpace(match.Repository)
		if repository == "" || seen[repository] {
			continue
		}
		seen[repository] = true

		res := models.Result{
			URL:      sourcegraphRepoURL + repository,
			Title:    repository,
			Content:  sourcegraphClip(sourcegraphContent(match), sourcegraphSnippetRunes),
			Metadata: sourcegraphMeta(match),
		}
		out.Add(s.Info().Name, res)
	}

	return out, nil
}

// sourcegraphMatches pulls the payload of every "event: matches" block out of
// the stream. The feed frames events with a blank line and prefixes payloads
// with "data: ".
func sourcegraphMatches(body string) []sourcegraphMatch {
	var matches []sourcegraphMatch
	for _, block := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n\n") {
		event := ""
		var data []string
		for _, line := range strings.Split(block, "\n") {
			switch {
			case strings.HasPrefix(line, "event:"):
				event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			case strings.HasPrefix(line, "data:"):
				data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			}
		}
		if event != "matches" || len(data) == 0 {
			continue
		}
		var batch []sourcegraphMatch
		if err := json.Unmarshal([]byte(strings.Join(data, "\n")), &batch); err != nil {
			// One malformed block must not discard the blocks around it.
			continue
		}
		matches = append(matches, batch...)
	}
	return matches
}

// sourcegraphContent builds the snippet: the repository description, the star
// count and its topics, skipping whatever the match lacks.
func sourcegraphContent(match sourcegraphMatch) string {
	parts := make([]string, 0, 3)
	if description := firstLineOf(match.Description); description != "" {
		parts = append(parts, description)
	}
	if match.RepoStars > 0 {
		parts = append(parts, fmt.Sprintf("%d stars", match.RepoStars))
	}
	if topics := engine.CleanSpace(strings.Join(match.Topics, ", ")); topics != "" {
		parts = append(parts, topics)
	}
	if len(parts) == 0 {
		// A repository without a description still has a host.
		if host := engine.CleanSpace(match.ExternalType); host != "" {
			return "repository on " + host
		}
		return "Sourcegraph repository"
	}
	return strings.Join(parts, " · ")
}

// firstLineOf keeps the first non-empty line of a description: Sourcegraph
// descriptions are often Markdown with a badge line first.
func firstLineOf(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if line = engine.CleanSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// sourcegraphMeta keeps the numbers the snippet cannot hold.
func sourcegraphMeta(match sourcegraphMatch) map[string]string {
	meta := map[string]string{"repository": match.Repository}
	if match.RepoStars > 0 {
		meta["stars"] = fmt.Sprintf("%d", match.RepoStars)
	}
	if match.ExternalType != "" {
		meta["external_service"] = match.ExternalType
	}
	if len(match.Topics) > 0 {
		meta["topics"] = strings.Join(match.Topics, ", ")
	}
	return meta
}

// sourcegraphClip caps a snippet at max runes, ellipsis included.
func sourcegraphClip(s string, max int) string {
	s = engine.CleanSpace(s)
	if s == "" || max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	// The ellipsis counts against the budget, so a snippet never exceeds max runes.
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
