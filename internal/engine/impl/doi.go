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

// doi resolves a Digital Object Identifier to the one document it names. It is
// an identifier resolver, not a search engine: anything that is not DOI shaped
// makes Request return (nil, nil), so a normal query never reaches the network.
//
// Two registries are used, because one does not cover everything:
//
//   - Crossref (api.crossref.org/works/<doi>) answers with full metadata —
//     title, authors, container title, publication date and, for many
//     publishers, a JATS abstract — and is asked for ordinary DOIs.
//   - The handle system (doi.org/api/handles/<doi>) is the registry every DOI
//     is registered in, but it only resolves the URL. It is asked for DOIs
//     whose prefix belongs to a registration agency Crossref does not serve
//     (DataCite: Zenodo, figshare, arXiv, ...), where a Crossref lookup is a
//     404, and whenever the settings entry sets resolver: handle.
//
// The resolver option accepts auto (default), crossref or handle.
type doi struct{ *engine.Base }

const (
	doiCrossrefEndpoint = "https://api.crossref.org/works/"
	doiHandleEndpoint   = "https://doi.org/api/handles/"
	// doiSnippet caps the abstract or citation line under the title.
	doiSnippet = 300
)

func init() {
	engine.Register("doi", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &doi{Base: engine.NewBase(cfg, engine.Info{
			Name:       "doi",
			Key:        "doi",
			Shortcut:   "doi",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     false,
			MaxPage:    1,
			Weight:     1.0,
		})}, nil
	})
}

// doiPattern recognises a bare DOI: the "10." registrant code, four to nine
// digits, a slash and a suffix built from the characters DOIs may use. It is
// the expression Crossref recommends, anchored so that prose cannot match.
var doiPattern = regexp.MustCompile(`^10\.[0-9]{4,9}/[-._;()/:A-Za-z0-9]+$`)

// doiEmbeddedPattern finds a DOI inside a longer query, which is how a pasted
// citation ("Nanometre-scale thermometry 10.1038/nature12373") arrives.
var doiEmbeddedPattern = regexp.MustCompile(`10\.[0-9]{4,9}/[-._;()/:A-Za-z0-9]+`)

// doiPrefixes are the wrappers people and other tools put around a DOI.
var doiPrefixes = []string{"doi:", "info:doi/", "urn:doi:", "urn:x-doi:"}

// doiDataCitePrefixes lists the registrant codes whose DOIs Crossref does not
// index (verified: Crossref answers 404 for all of them, the handle system
// answers with a URL). The list is a routing hint, not a registry: a DOI that
// is wrongly sent to the handle system still resolves, it just loses the
// bibliographic metadata.
var doiDataCitePrefixes = map[string]bool{
	"10.5281":  true, // Zenodo
	"10.5061":  true, // Dryad
	"10.6084":  true, // figshare
	"10.17605": true, // OSF
	"10.48550": true, // arXiv
	"10.5067":  true, // NASA EOSDIS
	"10.1594":  true, // PANGAEA
	"10.5438":  true, // DataCite
	"10.7910":  true, // Harvard Dataverse
	"10.24432": true, // UCI machine learning repository
}

// doiEnvelope is the union of the two answers the engine can receive: the
// Crossref work wrapper ({"status": ..., "message": {...}}) and the handle
// resolver answer ({"responseCode": 1, "values": [...]}). Both use "message",
// but one is an object and the other a string on errors, so it stays raw until
// the shape is known.
type doiEnvelope struct {
	Status       string           `json:"status"`
	Message      json.RawMessage  `json:"message"`
	ResponseCode *int             `json:"responseCode"`
	Handle       string           `json:"handle"`
	Values       []doiHandleValue `json:"values"`
}

// doiHandleValue is one value stored against a handle. data.value is an object
// for some types (HS_ADMIN), which is why it is decoded on demand.
type doiHandleValue struct {
	Index int    `json:"index"`
	Type  string `json:"type"`
	Data  struct {
		Format string          `json:"format"`
		Value  json.RawMessage `json:"value"`
	} `json:"data"`
}

// doiCrossrefWork is the subset of a Crossref work the engine reads.
type doiCrossrefWork struct {
	DOI             string       `json:"DOI"`
	URL             string       `json:"URL"`
	Title           []string     `json:"title"`
	ContainerTitle  []string     `json:"container-title"`
	Abstract        string       `json:"abstract"`
	Type            string       `json:"type"`
	Publisher       string       `json:"publisher"`
	Author          []doiAuthor  `json:"author"`
	Issued          doiDateParts `json:"issued"`
	Published       doiDateParts `json:"published"`
	PublishedPrint  doiDateParts `json:"published-print"`
	PublishedOnline doiDateParts `json:"published-online"`
	Resource        struct {
		Primary struct {
			URL string `json:"URL"`
		} `json:"primary"`
	} `json:"resource"`
}

// doiAuthor is one Crossref author; organisations only fill Name.
type doiAuthor struct {
	Given  string `json:"given"`
	Family string `json:"family"`
	Name   string `json:"name"`
}

// doiDateParts models {"date-parts": [[2020, 9, 16]]}; unknown parts are sent
// as null and decode to the zero value.
type doiDateParts struct {
	DateParts [][]int `json:"date-parts"`
}

func (d *doi) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	value, ok := doiExtract(q.Query)
	if !ok {
		// Not an identifier: the engine stays out of the way.
		return nil, nil
	}
	if q.PageNo > 1 {
		// One identifier, one document: there is no second page.
		return nil, nil
	}

	endpoint := doiCrossrefEndpoint + doiEscape(value)
	switch {
	case d.resolverName() == "handle":
		endpoint = doiHandleEndpoint + doiEscape(value)
	case d.resolverName() == "crossref":
		// Keep Crossref, the default.
	case doiIsDataCite(value):
		endpoint = doiHandleEndpoint + doiEscape(value)
	}

	req := netx.NewRequest(http.MethodGet, endpoint)
	req.SetHeader("Accept", "application/json")
	// Crossref's polite pool is opt-in and only applies to its own endpoint.
	if mailto := engine.CleanSpace(d.Config().ExtraStr("mailto", "")); mailto != "" && strings.HasPrefix(endpoint, doiCrossrefEndpoint) {
		req.URL += "?mailto=" + url.QueryEscape(mailto)
	}
	return req, nil
}

func (d *doi) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var payload doiEnvelope
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("doi: parse error: %w", err)
	}

	queried := ""
	if q != nil {
		queried, _ = doiExtract(q.Query)
	}

	switch {
	case payload.ResponseCode != nil:
		return d.handleResults(payload, queried)
	case len(payload.Message) > 0:
		return d.crossrefResults(payload, queried)
	}
	return nil, fmt.Errorf("doi: unrecognised payload")
}

// crossrefResults turns the single Crossref work into one result.
func (d *doi) crossrefResults(payload doiEnvelope, queried string) (*engine.Results, error) {
	var work doiCrossrefWork
	if err := json.Unmarshal(payload.Message, &work); err != nil {
		return nil, fmt.Errorf("doi: crossref parse error: %w", err)
	}

	value := engine.FirstNonEmpty(engine.CleanSpace(work.DOI), queried)
	title := doiPlain(doiFirst(work.Title))
	if title == "" && value != "" {
		title = "DOI " + value
	}
	link := doiCrossrefURL(work, value)
	if title == "" || link == "" {
		return &engine.Results{}, nil
	}

	content := doiAbstract(work.Abstract)
	if content == "" {
		content = doiCitation(work)
	}
	if content == "" && value != "" {
		content = "DOI " + value
	}

	res := models.Result{
		URL:     link,
		Title:   title,
		Content: doiClip(content, doiSnippet),
	}
	if date := doiCrossrefDate(work); date != nil {
		res.PublishedDate = date
	}
	res.Metadata = doiCrossrefMeta(work, value, "crossref")

	return doiSingle(d, res), nil
}

// handleResults turns the handle resolver answer into one result. The handle
// system stores no bibliographic metadata, so the DOI itself is the title and
// the snippet says which registry answered.
func (d *doi) handleResults(payload doiEnvelope, queried string) (*engine.Results, error) {
	if payload.ResponseCode == nil || *payload.ResponseCode != 1 {
		return nil, fmt.Errorf("doi: handle resolver answered code %s", doiCode(payload.ResponseCode))
	}

	value := engine.FirstNonEmpty(engine.CleanSpace(payload.Handle), queried)
	link := ""
	for _, item := range payload.Values {
		if !strings.EqualFold(item.Type, "URL") {
			continue
		}
		var candidate string
		if err := json.Unmarshal(item.Data.Value, &candidate); err != nil {
			continue
		}
		if link = doiAbsolute(candidate); link != "" {
			break
		}
	}
	if link == "" && value != "" {
		link = "https://doi.org/" + value
	}
	if link == "" {
		return &engine.Results{}, nil
	}

	res := models.Result{
		URL:     link,
		Title:   "DOI " + engine.FirstNonEmpty(value, link),
		Content: "Resolved by the DOI handle system",
		Metadata: map[string]string{
			"resolver": "handle",
		},
	}
	if value != "" {
		res.Metadata["doi"] = value
	}

	return doiSingle(d, res), nil
}

// doiSingle wraps a single result into the engine answer.
func doiSingle(d *doi, res models.Result) *engine.Results {
	out := &engine.Results{}
	out.Add(d.Info().Name, res)
	return out
}

// doiExtract normalises a query into a bare DOI. The accepted forms are the DOI
// itself, a resolver URL (doi.org, dx.doi.org), the usual "doi:" / "info:doi/"
// prefixes, and a DOI embedded in a longer text. Everything else is not DOI
// shaped and the engine declines it.
func doiExtract(text string) (string, bool) {
	value := engine.CleanSpace(text)
	if value == "" {
		return "", false
	}

	if u, err := url.Parse(value); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		// A resolver URL is accepted; any other URL is a query about a page,
		// not the identifier behind it.
		host := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
		if host != "doi.org" && host != "dx.doi.org" {
			return "", false
		}
		value = strings.TrimPrefix(u.Path, "/")
	} else {
		for _, prefix := range doiPrefixes {
			if len(value) >= len(prefix) && strings.EqualFold(value[:len(prefix)], prefix) {
				value = strings.TrimSpace(value[len(prefix):])
				break
			}
		}
	}

	value = strings.TrimSpace(value)
	if doiPattern.MatchString(value) {
		return value, true
	}

	// A DOI inside a longer text: take the first match and drop the sentence
	// punctuation that follows it.
	if match := doiEmbeddedPattern.FindString(value); match != "" {
		if trimmed := strings.TrimRight(match, ".,;:"); doiPattern.MatchString(trimmed) {
			return trimmed, true
		}
	}
	return "", false
}

// doiEscape escapes a DOI for use as a URL path. The characters a DOI is built
// from — including the slash between registrant code and suffix and the
// parentheses of SICI style suffixes such as 10.1016/S0140-6736(20)30183-5 —
// stay literal, because the registries expect them that way; only bytes that
// are not legal in a path are percent-encoded. url.PathEscape is not usable
// here: it turns those parentheses into %28/%29.
func doiEscape(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for i := 0; i < len(value); i++ {
		c := value[i]
		if doiPathByte(c) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte("0123456789ABCDEF"[c>>4])
		b.WriteByte("0123456789ABCDEF"[c&0x0f])
	}
	return b.String()
}

// doiPathByte reports whether c may appear literally in a URL path: the
// unreserved characters plus the sub-delimiters and separators of RFC 3986.
func doiPathByte(c byte) bool {
	switch {
	case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		return true
	}
	return strings.IndexByte("-._~!$&'()*+,;=:@/", c) >= 0
}

// resolverName reads the resolver option, defaulting to auto.
func (d *doi) resolverName() string {
	switch name := strings.ToLower(engine.CleanSpace(d.Config().ExtraStr("resolver", ""))); name {
	case "crossref", "handle":
		return name
	}
	return "auto"
}

// doiIsDataCite reports whether the DOI is registered outside Crossref.
func doiIsDataCite(value string) bool {
	slash := strings.Index(value, "/")
	if slash < 0 {
		return false
	}
	return doiDataCitePrefixes[value[:slash]]
}

// doiCrossrefURL prefers the publisher landing page Crossref records under
// resource.primary, then the DOI link it publishes, then the resolver URL the
// identifier itself implies.
func doiCrossrefURL(work doiCrossrefWork, value string) string {
	if link := doiAbsolute(work.Resource.Primary.URL); link != "" {
		return link
	}
	if link := doiAbsolute(work.URL); link != "" {
		return link
	}
	if value != "" {
		return "https://doi.org/" + value
	}
	return ""
}

// doiAbsolute returns raw only when it is an absolute http(s) URL.
func doiAbsolute(raw string) string {
	link := strings.TrimSpace(raw)
	if !strings.HasPrefix(link, "http://") && !strings.HasPrefix(link, "https://") {
		return ""
	}
	u, err := url.Parse(link)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.String()
}

// doiMarkupRE matches the JATS and HTML tags Crossref embeds in abstracts
// ("<jats:title>", "<jats:p>", "<jats:sup>1</jats:sup>").
var doiMarkupRE = regexp.MustCompile(`<[^<>]*>`)

// doiPlain flattens a field into plain text: entities first, so escaped markup
// is stripped too, then the tags, then the whitespace.
func doiPlain(s string) string {
	if s == "" {
		return ""
	}
	return engine.CleanSpace(doiMarkupRE.ReplaceAllString(engine.Unescape(s), " "))
}

// doiAbstract flattens a Crossref abstract and drops the "Abstract" heading
// publishers put in front of it inside <jats:title>.
func doiAbstract(raw string) string {
	text := doiPlain(raw)
	const heading = "abstract"
	if len(text) >= len(heading) && strings.EqualFold(text[:len(heading)], heading) {
		text = strings.TrimLeft(text[len(heading):], " :.-—")
	}
	return text
}

// doiCitation renders "Authors · Container · Year" for works without an
// abstract.
func doiCitation(work doiCrossrefWork) string {
	parts := make([]string, 0, 3)
	if authors := doiAuthorLine(work); authors != "" {
		parts = append(parts, authors)
	}
	if venue := doiPlain(doiFirst(work.ContainerTitle)); venue != "" {
		parts = append(parts, venue)
	}
	if date := doiCrossrefDate(work); date != nil {
		parts = append(parts, strconv.Itoa(date.Year()))
	}
	return strings.Join(parts, " · ")
}

// doiAuthorLine names at most three authors and summarises the rest.
func doiAuthorLine(work doiCrossrefWork) string {
	names := make([]string, 0, len(work.Author))
	for _, author := range work.Author {
		name := doiPlain(engine.FirstNonEmpty(doiPerson(author), author.Name))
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

// doiPerson joins the given name and the family name in reading order.
func doiPerson(author doiAuthor) string {
	given := engine.CleanSpace(author.Given)
	family := engine.CleanSpace(author.Family)
	return strings.TrimSpace(given + " " + family)
}

// doiCrossrefDate returns the first usable date, in the order Crossref
// documents it.
func doiCrossrefDate(work doiCrossrefWork) *time.Time {
	for _, parts := range []doiDateParts{work.Issued, work.Published, work.PublishedPrint, work.PublishedOnline} {
		if date := doiDate(parts); date != nil {
			return date
		}
	}
	return nil
}

func doiDate(parts doiDateParts) *time.Time {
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

func doiCrossrefMeta(work doiCrossrefWork, value, resolver string) map[string]string {
	meta := map[string]string{"resolver": resolver}
	if id := engine.FirstNonEmpty(value, engine.CleanSpace(work.DOI)); id != "" {
		meta["doi"] = id
	}
	if typ := engine.CleanSpace(work.Type); typ != "" {
		meta["type"] = typ
	}
	if publisher := engine.CleanSpace(work.Publisher); publisher != "" {
		meta["publisher"] = publisher
	}
	if authors := doiAuthorLine(work); authors != "" {
		meta["author"] = authors
	}
	if date := doiCrossrefDate(work); date != nil {
		meta["year"] = strconv.Itoa(date.Year())
	}
	return meta
}

// doiFirst returns the first non-empty entry of a Crossref list field.
func doiFirst(values []string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// doiCode renders a response code for an error message.
func doiCode(code *int) string {
	if code == nil {
		return "missing"
	}
	return strconv.Itoa(*code)
}

// doiClip truncates on rune boundaries so multi-byte text is never split.
func doiClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
