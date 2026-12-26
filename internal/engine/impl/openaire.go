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

// openaire searches OpenAIRE, the European aggregator of open access
// publications: it knows about repository deposits, funder reports and
// APC-free journal articles that the DOI registries list only as metadata.
//
// The endpoint is the legacy search API. It is an XML service, so the engine
// asks for format=json — which is not a native JSON API but a mechanical
// transcription of the XML: every leaf becomes {"$": text, "@classid": ...},
// single values arrive as objects and repeated values as arrays, and site links
// live three levels down under children.instance. The whole payload is decoded
// through types that accept both shapes.
//
// The service is slow (measured: 4-19 s warm, 50-60 s cold), so the engine
// carries its own generous timeout. A deployment that wants fast answers should
// either raise timeout for this engine in settings.yml or leave it disabled.
type openaire struct{ *engine.Base }

const (
	// openaireEndpoint is the publication search API.
	openaireEndpoint = "https://api.openaire.eu/search/publications"
	// openairePerPage is the page size.
	openairePerPage = 20
	// openaireMaxPage caps paging.
	openaireMaxPage = 10
	// openaireSnippet caps the description shown under the title.
	openaireSnippet = 300
	// openaireTimeout is this engine's own budget. The shared 4 s default would
	// abort nearly every request: the API answers in 4-60 s depending on the
	// query.
	openaireTimeout = 15 * time.Second
	// openaireUserAgent names the client. OpenAIRE throttles anonymous traffic,
	// so the engine identifies itself instead of borrowing a browser identity.
	openaireUserAgent = "metasucherengine/1.0 (metasearch)"
)

func init() {
	engine.Register("openaire", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &openaire{Base: engine.NewBase(cfg, engine.Info{
			Name:       "openaire",
			Key:        "openaire",
			Shortcut:   "oair",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     true,
			MaxPage:    openaireMaxPage,
			Timeout:    openaireTimeout,
			Weight:     1.0,
		})}, nil
	})
}

// openaireAnswer is the envelope. Only results.result is read: the header
// repeats the query, and browseResults holds facet buckets.
type openaireAnswer struct {
	Response struct {
		Results struct {
			Result openaireEntries `json:"result"`
		} `json:"results"`
	} `json:"response"`
}

// openaireEntries decodes the result list, which is a bare object when the
// search matched exactly one publication.
type openaireEntries []openaireEntry

func (e *openaireEntries) UnmarshalJSON(raw []byte) error {
	list, err := openaireOneOrMany[openaireEntry](raw)
	*e = list
	return err
}

// openaireOneOrMany decodes a field the transcription returns as an object for a
// single value and as an array for several. Which of the two shapes arrives
// depends on the record, not on the field: in one answer instance.webresource is
// an object and in the next it is an array.
func openaireOneOrMany[T any](raw []byte) ([]T, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		return nil, nil
	}
	if text[0] == '[' {
		var list []T
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	var one T
	if err := json.Unmarshal(raw, &one); err != nil {
		return nil, err
	}
	return []T{one}, nil
}

// openaireEntry is one publication: a provenance header and the metadata tree.
type openaireEntry struct {
	Metadata struct {
		Entity struct {
			Result openaireResult `json:"oaf:result"`
		} `json:"oaf:entity"`
	} `json:"metadata"`
}

// openaireResult is the metadata of one publication. Every field is a leaf
// (value + classification) or a list of leaves, and the site addresses live
// under children.instance.
type openaireResult struct {
	Titles       openaireLeaves `json:"title"`
	Creators     openaireLeaves `json:"creator"`
	Descriptions openaireLeaves `json:"description"`
	Publishers   openaireLeaves `json:"publisher"`
	Journals     openaireLeaves `json:"journal"`
	Accepted     openaireLeaves `json:"dateofacceptance"`
	Relevant     openaireLeaves `json:"relevantdate"`
	PIDs         openaireLeaves `json:"pid"`
	URLs         openaireLeaves `json:"url"`
	Language     openaireLeaf   `json:"language"`
	ResultType   openaireLeaf   `json:"resulttype"`
	Access       openaireLeaf   `json:"bestaccessright"`
	Children     struct {
		Instance openaireInstances `json:"instance"`
	} `json:"children"`
}

// openaireLeaf is one value node of the transcription: the text sits under "$",
// the machine-readable code under "@classid" and the human label under
// "@classname".
type openaireLeaf struct {
	Value   openaireScalar `json:"$"`
	ClassID string         `json:"@classid"`
	Class   string         `json:"@classname"`
}

// openaireScalar decodes "$", which holds strings, numbers and booleans
// depending on the field (dates are strings, flags are booleans).
type openaireScalar string

func (s *openaireScalar) UnmarshalJSON(raw []byte) error {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		*s = ""
		return nil
	}
	if text[0] == '"' {
		var str string
		if err := json.Unmarshal(raw, &str); err != nil {
			return err
		}
		*s = openaireScalar(str)
		return nil
	}
	*s = openaireScalar(text)
	return nil
}

// openaireLeaves decodes a field that the API returns as an object for a single
// value and as an array for several.
type openaireLeaves []openaireLeaf

func (l *openaireLeaves) UnmarshalJSON(raw []byte) error {
	list, err := openaireOneOrMany[openaireLeaf](raw)
	*l = list
	return err
}

// openaireInstance is one deposited copy of the publication: where it can be
// read and which repository holds it.
type openaireInstance struct {
	URL          openaireLeaves       `json:"url"`
	WebResources openaireWebResources `json:"webresource"`
}

// openaireWebResource is the web address block of a copy.
type openaireWebResource struct {
	URL openaireLeaves `json:"url"`
}

// openaireWebResources decodes webresource, an object for one address and an
// array for several.
type openaireWebResources []openaireWebResource

func (w *openaireWebResources) UnmarshalJSON(raw []byte) error {
	list, err := openaireOneOrMany[openaireWebResource](raw)
	*w = list
	return err
}

// openaireInstances decodes children.instance, which is an object for one copy
// and an array for several.
type openaireInstances []openaireInstance

func (i *openaireInstances) UnmarshalJSON(raw []byte) error {
	list, err := openaireOneOrMany[openaireInstance](raw)
	*i = list
	return err
}

func (o *openaire) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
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

	args := url.Values{}
	args.Set("keywords", text)
	args.Set("format", "json")
	args.Set("size", strconv.Itoa(openairePerPage))
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, openaireEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("User-Agent", openaireUserAgent)
	return req, nil
}

func (o *openaire) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var payload openaireAnswer
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("openaire: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, entry := range payload.Response.Results.Result {
		result := entry.Metadata.Entity.Result

		title := engine.CleanSpace(openaireTitle(result))
		if title == "" {
			continue
		}
		link := openaireURL(result)
		if link == "" {
			continue
		}

		content := openaireClip(openaireText(result.Descriptions), openaireSnippet)
		if content == "" {
			content = openaireCitation(result)
		}

		res := models.Result{URL: link, Title: title, Content: content}
		if date := openaireDate(result); date != nil {
			res.PublishedDate = date
		}
		res.Metadata = openaireMeta(result)
		out.Add(o.Info().Name, res)
	}

	return out, nil
}

// openaireTitle prefers the leaf classified as the main title; subtitles and
// alternative titles are only a fallback.
func openaireTitle(result openaireResult) string {
	fallback := ""
	for _, title := range result.Titles {
		text := engine.CleanSpace(string(title.Value))
		if text == "" {
			continue
		}
		if strings.Contains(strings.ToLower(title.ClassID), "main") {
			return text
		}
		if fallback == "" {
			fallback = text
		}
	}
	return fallback
}

// openaireURL prefers a deposited copy — the point of an open access index —
// then the DOI resolver, then the OpenAIRE record itself.
func openaireURL(result openaireResult) string {
	for _, instance := range result.Children.Instance {
		leaves := instance.URL
		for _, resource := range instance.WebResources {
			leaves = append(leaves, resource.URL...)
		}
		for _, leaf := range leaves {
			if link := strings.TrimSpace(string(leaf.Value)); strings.HasPrefix(link, "http") {
				return link
			}
		}
	}
	for _, leaf := range result.URLs {
		if link := strings.TrimSpace(string(leaf.Value)); strings.HasPrefix(link, "http") {
			return link
		}
	}
	if doi := openaireDOI(result); doi != "" {
		return "https://doi.org/" + doi
	}
	return ""
}

// openaireDOI returns the DOI OpenAIRE recorded as a persistent identifier.
func openaireDOI(result openaireResult) string {
	for _, pid := range result.PIDs {
		if !strings.EqualFold(strings.TrimSpace(pid.ClassID), "doi") {
			continue
		}
		doi := strings.TrimSpace(string(pid.Value))
		doi = strings.TrimPrefix(doi, "https://doi.org/")
		if doi != "" {
			return doi
		}
	}
	return ""
}

// openaireText joins the values of a repeated field, dropping the empty ones.
func openaireText(leaves openaireLeaves) string {
	var parts []string
	for _, leaf := range leaves {
		if text := engine.CleanSpace(string(leaf.Value)); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, " ")
}

// openaireCitation renders "Creators · Journal (type) · Year" for records
// without a description.
func openaireCitation(result openaireResult) string {
	parts := make([]string, 0, 3)
	if authors := openaireAuthorLine(result); authors != "" {
		parts = append(parts, authors)
	}
	venue := engine.CleanSpace(openaireText(result.Journals))
	if label := openaireType(result); label != "" {
		if venue != "" {
			venue += " (" + label + ")"
		} else {
			venue = label
		}
	}
	if venue != "" {
		parts = append(parts, venue)
	}
	if date := openaireDate(result); date != nil {
		parts = append(parts, strconv.Itoa(date.Year()))
	}
	return strings.Join(parts, " · ")
}

func openaireAuthorLine(result openaireResult) string {
	names := make([]string, 0, len(result.Creators))
	for _, creator := range result.Creators {
		if name := engine.CleanSpace(string(creator.Value)); name != "" {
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

// openaireDate prefers the acceptance date and falls back to the issued date
// OpenAIRE records next to it.
func openaireDate(result openaireResult) *time.Time {
	for _, leaves := range []openaireLeaves{result.Accepted, openaireIssued(result.Relevant)} {
		if date := engine.ParseDate(openaireText(leaves)); date != nil {
			return date
		}
	}
	return nil
}

// openaireIssued keeps the relevantdate leaves classified as the issue date.
func openaireIssued(leaves openaireLeaves) openaireLeaves {
	issued := make(openaireLeaves, 0, len(leaves))
	for _, leaf := range leaves {
		if strings.EqualFold(strings.TrimSpace(leaf.ClassID), "issued") {
			issued = append(issued, leaf)
		}
	}
	if len(issued) == 0 {
		return leaves
	}
	return issued
}

// openaireType is the refinement OpenAIRE adds to the default type ("dataset",
// "software", ...). The publications endpoint answers "publication" for almost
// everything, which is worth neither a metadata key nor a place in the
// citation, so that value is reported as no type at all.
func openaireType(result openaireResult) string {
	if label := engine.CleanSpace(result.ResultType.Class); label != "" {
		if strings.EqualFold(label, "publication") {
			return ""
		}
		return label
	}
	code := engine.CleanSpace(result.ResultType.ClassID)
	if code == "" || strings.EqualFold(code, "publication") {
		return ""
	}
	return code
}

// openaireAccess is the access right label. "unspecified" is the absence of an
// answer and is not shown.
func openaireAccess(result openaireResult) string {
	label := engine.CleanSpace(result.Access.Class)
	if label == "" || strings.EqualFold(label, "unspecified") {
		if code := engine.CleanSpace(result.Access.ClassID); code != "" && !strings.EqualFold(code, "unknown") {
			return code
		}
		return ""
	}
	return label
}

// openaireLanguage is the language label, falling back to the ISO code.
func openaireLanguage(result openaireResult) string {
	if label := engine.CleanSpace(result.Language.Class); label != "" {
		return label
	}
	return engine.CleanSpace(result.Language.ClassID)
}

func openaireMeta(result openaireResult) map[string]string {
	meta := map[string]string{}
	if doi := openaireDOI(result); doi != "" {
		meta["doi"] = doi
	}
	if typ := openaireType(result); typ != "" {
		meta["type"] = typ
	}
	if journal := engine.CleanSpace(openaireText(result.Journals)); journal != "" {
		meta["journal"] = journal
	}
	if publisher := engine.CleanSpace(openaireText(result.Publishers)); publisher != "" {
		meta["publisher"] = publisher
	}
	if language := openaireLanguage(result); language != "" {
		meta["language"] = language
	}
	if access := openaireAccess(result); access != "" {
		meta["access"] = access
	}
	if date := openaireDate(result); date != nil {
		meta["year"] = strconv.Itoa(date.Year())
	}
	if authors := openaireAuthorLine(result); authors != "" {
		meta["author"] = authors
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// openaireClip truncates on rune boundaries so multi-byte text is never split.
func openaireClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
