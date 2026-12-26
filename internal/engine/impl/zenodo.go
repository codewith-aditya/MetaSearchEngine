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

// zenodo searches Zenodo, CERN's open repository: datasets, software releases,
// preprints, lessons and images, each with a DOI, an author list and a
// publication date. It answers the science category with material the
// publication indexes cannot see — research data and archived code — and it is
// API-key free.
//
// The search endpoint is an Elasticsearch view wrapped in one envelope: hits
// live under hits.hits[], the relevance total under hits.total, and a record
// carries its metadata under metadata.*. The site URL is links.self_html, so a
// hit resolves to the record page rather than to an API address.
type zenodo struct{ *engine.Base }

const (
	// zenodoSearchURL is the record search API.
	zenodoSearchURL = "https://zenodo.org/api/records"
	// zenodoRecordURL builds the record page when the answer carries no
	// self_html link.
	zenodoRecordURL = "https://zenodo.org/records/"
	// zenodoPerPage is the number of records requested per page.
	zenodoPerPage = 10
	// zenodoDefaultMaxPage caps the page number.
	zenodoDefaultMaxPage = 10
	// zenodoSnippetChars is the display budget, ellipsis included.
	zenodoSnippetChars = 300
	// zenodoCreatorLimit is how many authors the snippet names before it
	// switches to "and N more".
	zenodoCreatorLimit = 3
	// zenodoUA identifies the client. Zenodo asks anonymous API users for a
	// descriptive agent; generic ones are rate limited harder.
	zenodoUA = "metasucherengine/0.1 (metasearch)"
)

func init() {
	engine.Register("zenodo", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newZenodoEngine(cfg), nil
	})
}

// newZenodoEngine builds the engine with its default metadata. The test calls
// it directly so it asserts the same Info the registry serves.
func newZenodoEngine(cfg config.EngineConfig) *zenodo {
	return &zenodo{Base: engine.NewBase(cfg, engine.Info{
		Name:       "zenodo",
		Key:        "zenodo",
		Shortcut:   "zen",
		Categories: engine.JoinCategories(models.CategoryScience),
		Paging:     true,
		MaxPage:    zenodoDefaultMaxPage,
		Weight:     1.0,
	})}
}

// zenodoAnswer is the envelope of a search. The rest of the payload
// (aggregations, facets, the record's file list) is not shown and not decoded.
type zenodoAnswer struct {
	Hits struct {
		Total int            `json:"total"`
		Hits  []zenodoRecord `json:"hits"`
	} `json:"hits"`
}

// zenodoRecord is one hit: the metadata block plus the links that turn a record
// id into a page on zenodo.org.
type zenodoRecord struct {
	ID       int64       `json:"id"`
	Metadata zenodoMeta  `json:"metadata"`
	Links    zenodoLinks `json:"links"`
}

// zenodoLinks carries the site address of a record; the API answers with two
// dozen links and only self_html is a page a reader wants.
type zenodoLinks struct {
	SelfHTML string `json:"self_html"`
}

// zenodoMeta is the metadata block the result shows: title, description,
// creators, resource type and publication date. The rest of the block
// (license, communities, related identifiers, version) is not shown and not
// decoded.
type zenodoMeta struct {
	Title           string          `json:"title"`
	Description     string          `json:"description"`
	PublicationDate string          `json:"publication_date"`
	ResourceType    zenodoResType   `json:"resource_type"`
	Creators        []zenodoCreator `json:"creators"`
}

// zenodoResType classifies the record ("Software", "Dataset", "Preprint", ...).
type zenodoResType struct {
	Title string `json:"title"`
	Type  string `json:"type"`
}

// zenodoCreator is one author name, as the depositor entered it.
type zenodoCreator struct {
	Name string `json:"name"`
}

func (z *zenodo) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := z.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("size", strconv.Itoa(zenodoPerPage))
	// bestmatch is the relevance ranking the website uses; asking for it
	// explicitly keeps the order stable if the backend default changes.
	args.Set("sort", "bestmatch")
	if page > 1 {
		args.Set("page", strconv.Itoa(page))
	}

	req := netx.NewRequest(http.MethodGet, zenodoSearchURL+"?"+args.Encode())
	req.SetHeader("User-Agent", zenodoUA)
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (z *zenodo) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer zenodoAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("zenodo: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, record := range answer.Hits.Hits {
		title := engine.CleanSpace(record.Metadata.Title)
		link := zenodoCleanURL(record.Links.SelfHTML)
		if link == "" && record.ID > 0 {
			link = zenodoRecordURL + strconv.FormatInt(record.ID, 10)
		}
		if title == "" || link == "" {
			continue
		}
		out.Add(z.Info().Name, models.Result{
			URL:           link,
			Title:         title,
			Content:       zenodoSnippet(record.Metadata),
			PublishedDate: engine.ParseDate(record.Metadata.PublicationDate),
		})
	}

	return out, nil
}

// zenodoCleanURL keeps only absolute http(s) links; it exists so a hit with a
// missing or relative self_html falls through to the id-built record URL
// instead of emitting a broken address.
func zenodoCleanURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw
	}
	return ""
}

// zenodoSnippet builds the line under a hit: the authors, the resource type and
// the beginning of the description. The description arrives as HTML, so it is
// rendered to text before it is clipped.
func zenodoSnippet(meta zenodoMeta) string {
	prefix := make([]string, 0, 2)
	if names := zenodoCreators(meta.Creators); names != "" {
		prefix = append(prefix, names)
	}
	if kind := engine.CleanSpace(meta.ResourceType.Title); kind != "" {
		prefix = append(prefix, kind)
	}
	description := zenodoText(meta.Description)

	parts := make([]string, 0, len(prefix)+1)
	parts = append(parts, prefix...)
	if description != "" {
		parts = append(parts, description)
	}
	if len(parts) == 0 {
		return "Zenodo record"
	}
	return zenodoClip(strings.Join(parts, " · "), zenodoSnippetChars)
}

// zenodoCreators renders the author list: up to zenodoCreatorLimit names, then
// "and N more" so a fifty-author dataset still fits one line.
func zenodoCreators(creators []zenodoCreator) string {
	names := make([]string, 0, len(creators))
	for _, creator := range creators {
		if name := engine.CleanSpace(creator.Name); name != "" {
			names = append(names, name)
		}
	}
	switch {
	case len(names) == 0:
		return ""
	case len(names) <= zenodoCreatorLimit:
		return strings.Join(names, ", ")
	default:
		return strings.Join(names[:zenodoCreatorLimit], ", ") + fmt.Sprintf(" and %d more", len(names)-zenodoCreatorLimit)
	}
}

// zenodoBlockBreaks separates the block elements of a description before the
// markup is flattened: x/net/html concatenates the text nodes, so without a
// separator "<h2>What's Changed</h2><p>Full Changelog" would read
// "ChangedFull" under a hit.
var zenodoBlockBreaks = strings.NewReplacer(
	"</p>", " ", "</h1>", " ", "</h2>", " ", "</h3>", " ", "</h4>", " ",
	"</li>", " ", "</div>", " ", "</tr>", " ",
	"<br>", " ", "<br/>", " ", "<br />", " ",
)

// zenodoText renders a description to plain text. Depositors paste HTML, some
// of it with entities and line breaks; when the field has no markup it is only
// whitespace-normalised.
func zenodoText(description string) string {
	description = strings.TrimSpace(description)
	if description == "" {
		return ""
	}
	if !strings.Contains(description, "<") {
		return engine.CleanSpace(engine.Unescape(description))
	}
	return engine.Text(engine.ParseHTML([]byte(zenodoBlockBreaks.Replace(description))))
}

// zenodoClip trims s to at most max runes, marking the cut with an ellipsis.
// The ellipsis is counted, so the result never exceeds max. Counting runes
// keeps the cut on a character boundary for the non-Latin metadata Zenodo
// carries.
func zenodoClip(s string, max int) string {
	s = strings.TrimSpace(s)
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
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
