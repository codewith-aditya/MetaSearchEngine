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

// osf searches OSF, the Open Science Framework: the project repositories behind
// registrations, preregistrations and preprints, each with a stable short id.
// A project page carries the files, the analysis code and the description of a
// study long before — or instead of — a paper, which is why it belongs next to
// the publication indexes rather than to the web results.
//
// The API is JSON:API and keyless. Filtering happens in the query string:
// filter[title] is a substring match on the node title, page[size] the window
// and page the page number. Only titles are filtered, so this is a title search
// by design; OSF's full-text search needs a separate Elasticsearch endpoint.
//
// The answer nests everything: data[] holds the nodes, attributes the metadata
// and links.html the project page. Most projects carry no description at all,
// which is the reason the snippet falls back to the node category and the
// creation date instead of showing an empty line.
type osf struct{ *engine.Base }

const (
	// osfSearchURL is the node listing endpoint. The filter is appended by
	// Request because its brackets have to be percent-encoded.
	osfSearchURL = "https://api.osf.io/v2/nodes/"
	// osfSiteURL resolves a node that answers without a html link.
	osfSiteURL = "https://osf.io/"
	// osfPerPage is the page size. Nodes are small compared to a publication
	// record, but the answer includes every relationship link of each node.
	osfPerPage = 10
	// osfMaxPage caps paging.
	osfMaxPage = 10
	// osfSnippetChars is the display budget of the snippet, ellipsis included.
	osfSnippetChars = 300
	// osfTimeout is this engine's own budget: the API answers in 4 s idle and
	// slower while it rebuilds its search index.
	osfTimeout = 10 * time.Second
)

func init() {
	engine.Register("osf", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &osf{Base: engine.NewBase(cfg, engine.Info{
			Name:       "osf",
			Key:        "osf",
			Shortcut:   "osf",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     true,
			MaxPage:    osfMaxPage,
			Timeout:    osfTimeout,
			Weight:     1.0,
		})}, nil
	})
}

// osfAnswer is the JSON:API document: data[] holds the nodes, links.meta the
// paging counters.
type osfAnswer struct {
	Data  []osfNode `json:"data"`
	Links struct {
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	} `json:"links"`
}

type osfNode struct {
	ID         string `json:"id"`
	Attributes struct {
		Title        string `json:"title"`
		Description  string `json:"description"`
		Category     string `json:"category"`
		DateCreated  string `json:"date_created"`
		DateModified string `json:"date_modified"`
	} `json:"attributes"`
	Links struct {
		HTML string `json:"html"`
	} `json:"links"`
}

func (o *osf) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > o.Info().MaxPage {
		return nil, nil
	}

	// The bracket syntax is what the API documents; url.Values encodes the
	// brackets as %5B/%5D, which the endpoint accepts as well.
	args := url.Values{}
	args.Set("filter[title]", text)
	args.Set("page[size]", strconv.Itoa(osfPerPage))
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, osfSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/vnd.api+json")
	return req, nil
}

func (o *osf) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer osfAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("osf: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, node := range answer.Data {
		title := engine.CleanSpace(node.Attributes.Title)
		link := osfURL(node)
		if title == "" || link == "" {
			continue
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: osfContent(node),
		}
		if created := osfDate(node.Attributes.DateCreated); created != nil {
			res.PublishedDate = created
		}
		out.Add(o.Info().Name, res)
	}

	return out, nil
}

// osfURL reads links.html, which the API fills with the project page. A node
// without one still resolves because OSF addresses every node by its short id.
func osfURL(node osfNode) string {
	if link := engine.CleanSpace(node.Links.HTML); strings.HasPrefix(link, "http") {
		return link
	}
	if id := engine.CleanSpace(node.ID); id != "" {
		return osfSiteURL + id + "/"
	}
	return ""
}

// osfContent prefers the project description. Two thirds of the nodes leave it
// empty, so the fallback names the node type and the creation date: a result
// with a blank line under it reads like a broken parser.
func osfContent(node osfNode) string {
	if description := engine.CleanSpace(node.Attributes.Description); description != "" {
		return osfClip(description, osfSnippetChars)
	}

	kind := engine.CleanSpace(node.Attributes.Category)
	if kind == "" {
		kind = "project"
	}
	parts := []string{"OSF " + kind}
	if created := osfDate(node.Attributes.DateCreated); created != nil {
		parts = append(parts, "added "+created.Format("2006-01-02"))
	}
	return strings.Join(parts, " · ")
}

// osfDate parses the timestamps the API returns, which are second precision
// with a microsecond fraction and no zone ("2026-05-04T06:06:06.068786").
// engine.ParseDate covers the whole-second layouts, so the fraction is cut here.
func osfDate(value string) *time.Time {
	value = engine.CleanSpace(value)
	if value == "" {
		return nil
	}
	if date := engine.ParseDate(value); date != nil {
		return date
	}
	if dot := strings.IndexByte(value, '.'); dot > 0 {
		return engine.ParseDate(value[:dot])
	}
	return nil
}

// osfClip truncates on rune boundaries so multi-byte text is never split.
func osfClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
