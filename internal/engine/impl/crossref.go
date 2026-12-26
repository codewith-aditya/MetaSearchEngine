package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// crossref queries the Crossref REST API, which indexes DOI metadata for most
// scholarly publishers. The answer is JSON: message.items[] with titles, DOI,
// an optional JATS abstract and date-parts arrays such as [[2023, 8, 1]].
//
// Many publishers deposit no abstract, so the snippet falls back to a short
// citation line built from the authors, the container title and the year.
type crossref struct{ *engine.Base }

const (
	crossrefEndpoint = "https://api.crossref.org/works"
	crossrefRows     = 10
	// crossrefSnippet caps the abstract shown under the title.
	crossrefSnippet = 400
)

func init() {
	engine.Register("crossref", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &crossref{Base: engine.NewBase(cfg, engine.Info{
			Name:       "crossref",
			Key:        "crossref",
			Shortcut:   "cr",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// crossrefResponse is the subset of the payload the engine reads.
type crossrefResponse struct {
	Message struct {
		Items []crossrefItem `json:"items"`
	} `json:"message"`
}

type crossrefItem struct {
	Title          []string          `json:"title"`
	URL            string            `json:"URL"`
	DOI            string            `json:"DOI"`
	Abstract       string            `json:"abstract"`
	Type           string            `json:"type"`
	ContainerTitle []string          `json:"container-title"`
	Published      crossrefDateParts `json:"published"`
	Issued         crossrefDateParts `json:"issued"`
	Created        crossrefDateParts `json:"created"`
	Author         []crossrefAuthor  `json:"author"`
}

type crossrefAuthor struct {
	Given  string `json:"given"`
	Family string `json:"family"`
	// Name is used for organisation authors ("Crossref Metadata Consortium").
	Name string `json:"name"`
}

// crossrefDateParts models {"date-parts": [[2023, 8, 1]]}. Unknown parts are
// sent as null, which decodes to the zero value and is treated as missing.
type crossrefDateParts struct {
	DateParts [][]int `json:"date-parts"`
}

func (c *crossref) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > c.Info().MaxPage {
		return nil, nil
	}

	args := url.Values{}
	args.Set("query", text)
	args.Set("rows", strconv.Itoa(crossrefRows))
	args.Set("offset", strconv.Itoa((page-1)*crossrefRows))
	// Crossref's polite pool is opt-in: it is used only when the operator
	// configured a contact address.
	if mailto := c.Config().ExtraStr("mailto", ""); mailto != "" {
		args.Set("mailto", mailto)
	}

	req := netx.NewRequest(http.MethodGet, crossrefEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (c *crossref) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var payload crossrefResponse
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("crossref: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, item := range payload.Message.Items {
		title := crossrefPlain(crossrefFirst(item.Title))
		link := crossrefURL(item)
		if title == "" || link == "" {
			continue
		}

		content := crossrefAbstract(item.Abstract)
		if content == "" {
			content = crossrefCitation(item)
		}

		res := models.Result{
			URL:     link,
			Title:   title,
			Content: crossrefClip(content, crossrefSnippet),
		}
		if published := crossrefPublished(item); published != nil {
			res.PublishedDate = published
		}
		res.Metadata = crossrefMeta(item)
		out.Add(c.Info().Name, res)
	}

	return out, nil
}

// crossrefURL prefers the DOI resolver link Crossref publishes as URL, and
// falls back to building one from the DOI. Crossref never wraps its links in a
// redirector, so there is nothing to unwrap here.
func crossrefURL(item crossrefItem) string {
	if link := strings.TrimSpace(item.URL); link != "" {
		return link
	}
	doi := strings.TrimSpace(item.DOI)
	if doi == "" {
		return ""
	}
	if strings.HasPrefix(doi, "http") {
		return doi
	}
	return "https://doi.org/" + doi
}

// crossrefMarkupRE matches the JATS/HTML tags Crossref embeds in abstracts and
// titles ("<jats:p>", "</jats:title>", "<br/>").
var crossrefMarkupRE = regexp.MustCompile(`<[^<>]*>`)

// crossrefPlain turns a markup fragment into plain text.
func crossrefPlain(s string) string {
	if s == "" {
		return ""
	}
	return engine.CleanSpace(engine.Unescape(crossrefMarkupRE.ReplaceAllString(s, " ")))
}

// crossrefAbstract flattens a JATS abstract and drops the "Abstract" heading
// most publishers put in front of it.
func crossrefAbstract(raw string) string {
	text := crossrefPlain(raw)
	if text == "" {
		return ""
	}
	if len(text) >= len("abstract") && strings.EqualFold(text[:len("abstract")], "abstract") {
		text = strings.TrimLeft(text[len("abstract"):], " :.-—")
	}
	return text
}

// crossrefCitation renders "Authors · Container · Year" for records without an
// abstract.
func crossrefCitation(item crossrefItem) string {
	parts := make([]string, 0, 3)
	if authors := crossrefAuthorLine(item); authors != "" {
		parts = append(parts, authors)
	}
	if venue := crossrefPlain(crossrefFirst(item.ContainerTitle)); venue != "" {
		parts = append(parts, venue)
	}
	if published := crossrefPublished(item); published != nil {
		parts = append(parts, strconv.Itoa(published.Year()))
	}
	return strings.Join(parts, " · ")
}

func crossrefAuthorLine(item crossrefItem) string {
	names := make([]string, 0, len(item.Author))
	for _, author := range item.Author {
		name := engine.CleanSpace(engine.FirstNonEmpty(author.Family, author.Given, author.Name))
		if name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	if len(names) > 3 {
		return strings.Join(names[:3], ", ") + " et al."
	}
	return strings.Join(names, ", ")
}

// crossrefPublished returns the first usable date of the record, in the order
// Crossref documents it: published, issued, created.
func crossrefPublished(item crossrefItem) *time.Time {
	for _, parts := range []crossrefDateParts{item.Published, item.Issued, item.Created} {
		if date := crossrefDate(parts); date != nil {
			return date
		}
	}
	return nil
}

func crossrefDate(parts crossrefDateParts) *time.Time {
	for _, dp := range parts.DateParts {
		if len(dp) == 0 || dp[0] <= 0 {
			continue
		}
		month, day := time.January, 1
		if len(dp) > 1 && dp[1] >= 1 && dp[1] <= 12 {
			month = time.Month(dp[1])
		}
		if len(dp) > 2 && dp[2] >= 1 && dp[2] <= 31 {
			day = dp[2]
		}
		date := time.Date(dp[0], month, day, 0, 0, 0, 0, time.UTC)
		return &date
	}
	return nil
}

func crossrefMeta(item crossrefItem) map[string]string {
	meta := map[string]string{}
	if doi := engine.CleanSpace(item.DOI); doi != "" {
		meta["doi"] = doi
	}
	if typ := engine.CleanSpace(item.Type); typ != "" {
		meta["type"] = typ
	}
	if authors := crossrefAuthorLine(item); authors != "" {
		meta["author"] = authors
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// crossrefFirst returns the first non-empty entry of a Crossref list field.
func crossrefFirst(values []string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// crossrefClip truncates on rune boundaries so multi-byte text is never split.
func crossrefClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
