package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// pypi searches PyPI through its server rendered search page. One hit is one
// a.package-snippet inside the results list, and the fields live in fixed
// places inside it:
//
//	span.package-snippet__name         the project name
//	p.package-snippet__description     the summary
//	span.package-snippet__created
//	    > time[@datetime]              the release timestamp
//
// The snippet carries no version number, so the result URL is the project page
// built from the name. Paging is advertised as false: the page parameter exists
// but the ranking of page 2+ is not what a metasearch hit list wants.
//
// PyPI sits behind a Fastly JavaScript challenge: a client it does not trust
// gets HTTP 200 with a "Client Challenge" interstitial instead of results. That
// case is reported as an error, never as "the query had no hits".
type pypi struct{ *engine.Base }

const (
	// pypiSearchURL is the HTML search endpoint.
	pypiSearchURL = "https://pypi.org/search/"
	// pypiProjectURL prefixes every project page.
	pypiProjectURL = "https://pypi.org/project/"
	// pypiSnippetXPath selects the package cards; contains() keeps it working
	// if additional classes land on the anchor.
	pypiSnippetXPath = `//a[contains(@class, "package-snippet")]`
)

func init() {
	engine.Register("pypi", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &pypi{Base: engine.NewBase(cfg, engine.Info{
			Name:       "pypi",
			Key:        "pypi",
			Shortcut:   "pypi",
			Categories: engine.JoinCategories("it", "repos"),
			Paging:     false,
			Weight:     1.0,
		})}, nil
	})
}

func (p *pypi) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// Paging is off, so the page number is ignored and page 1 is always asked
	// for; returning a later page's hits as "page 1" would break the ordering.
	args := url.Values{}
	args.Set("q", q.Query)

	req := netx.NewRequest(http.MethodGet, pypiSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (p *pypi) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("pypi: parse error, empty document")
	}

	snippets := engine.Find(doc, pypiSnippetXPath)
	if len(snippets) == 0 && pypiChallenged(resp.Text()) {
		return nil, fmt.Errorf("pypi: client challenge, JavaScript required")
	}

	out := &engine.Results{}
	for _, snippet := range snippets {
		name := engine.FindText(snippet, `.//span[contains(@class, "package-snippet__name")]`)
		if name == "" {
			// The heading holds the same text; keep the hit if the inner span
			// is renamed.
			name = engine.FindText(snippet, `.//h3`)
		}
		if name == "" {
			continue
		}

		// href is "/project/<name>/"; fall back to the name when it is missing
		// or points somewhere unexpected.
		link := strings.TrimSpace(engine.AbsURL("https://pypi.org", engine.Attr(snippet, "href")))
		if !strings.HasPrefix(link, pypiProjectURL) {
			link = pypiProjectURL + name + "/"
		}

		res := models.Result{
			URL:     link,
			Title:   name,
			Content: engine.FindText(snippet, `.//p[contains(@class, "package-snippet__description")]`),
		}
		if released := engine.Attr(engine.FindOne(snippet, `.//span[contains(@class, "package-snippet__created")]//time`), "datetime"); released != "" {
			res.PublishedDate = engine.ParseDate(released)
		}
		out.Add(p.Info().Name, res)
	}

	return out, nil
}

// pypiChallenged reports whether a body is Fastly's "Client Challenge"
// interstitial rather than a result page.
func pypiChallenged(body string) bool {
	lower := strings.ToLower(body)
	return strings.Contains(lower, "client challenge") || strings.Contains(lower, "_fs-ch-")
}
