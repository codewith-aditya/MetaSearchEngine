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

// datacite searches DataCite, the DOI agency for research output that is not a
// journal article: datasets, software releases, samples, posters and preprints.
// It is the counterweight to Crossref in the science category, and it is
// keyless.
//
// The REST API answers JSON: data[] carries a record with its DOI under id and
// its metadata under attributes (titles, creators, descriptions, publicationYear,
// publisher, container, types). Descriptions are free text and can run to a
// quarter of a megabyte, so the snippet is always clipped.
//
// The service is uneven — measured 2-14 s for one page, independent of the page
// size — so the engine carries a budget above the shared 4 s default instead of
// failing half its requests.
type datacite struct{ *engine.Base }

const (
	// dataciteEndpoint is the DOI search API.
	dataciteEndpoint = "https://api.datacite.org/dois"
	// datacitePerPage is the page size. Every record is large (descriptions are
	// full abstracts), so 20 is already a substantial download.
	datacitePerPage = 20
	// dataciteMaxPage caps paging.
	dataciteMaxPage = 10
	// dataciteSnippet caps the abstract shown under the title.
	dataciteSnippet = 300
	// dataciteUserAgent names the client. DataCite asks API clients to identify
	// themselves so that abusive traffic can be told apart from a metasearch
	// fan-out.
	dataciteUserAgent = "metasucherengine/1.0 (metasearch)"
	// dataciteTimeout is this engine's own budget: the shared 4 s default is
	// below the API's usual answer time.
	dataciteTimeout = 10 * time.Second
)

func init() {
	engine.Register("datacite", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &datacite{Base: engine.NewBase(cfg, engine.Info{
			Name:       "datacite",
			Key:        "datacite",
			Shortcut:   "dc",
			Categories: engine.JoinCategories(models.CategoryScience, models.CategoryScientificPublications),
			Paging:     true,
			MaxPage:    dataciteMaxPage,
			Timeout:    dataciteTimeout,
			Weight:     1.0,
		})}, nil
	})
}

// dataciteAnswer is the envelope: data[] holds the records, meta the paging
// counters, and links the neighbouring pages (not used).
type dataciteAnswer struct {
	Data []dataciteRecord `json:"data"`
	Meta struct {
		Total      int `json:"total"`
		TotalPages int `json:"totalPages"`
		Page       int `json:"page"`
	} `json:"meta"`
}

type dataciteRecord struct {
	// ID is the DOI, identical to attributes.doi.
	ID         string        `json:"id"`
	Attributes dataciteAttrs `json:"attributes"`
}

// dataciteAttrs is the metadata block the result shows. DataCite returns a lot
// more (rights, funding references, geo locations, related identifiers); none of
// it is displayed, so none of it is decoded.
type dataciteAttrs struct {
	DOI             string                `json:"doi"`
	URL             string                `json:"url"`
	Publisher       string                `json:"publisher"`
	PublicationYear int                   `json:"publicationYear"`
	Titles          []dataciteTitle       `json:"titles"`
	Creators        []dataciteCreator     `json:"creators"`
	Descriptions    []dataciteDescription `json:"descriptions"`
	Container       struct {
		Title     string `json:"title"`
		Publisher string `json:"publisher"`
	} `json:"container"`
	Types struct {
		ResourceTypeGeneral string `json:"resourceTypeGeneral"`
		ResourceType        string `json:"resourceType"`
	} `json:"types"`
}

// dataciteTitle is one title. The main title has no titleType; translated and
// alternative titles do, and they are only used when nothing better exists.
type dataciteTitle struct {
	Title     string `json:"title"`
	TitleType string `json:"titleType"`
}

type dataciteCreator struct {
	Name       string `json:"name"`
	FamilyName string `json:"familyName"`
	GivenName  string `json:"givenName"`
}

// dataciteDescription is free text classified by descriptionType ("Abstract",
// "Methods", "Other", ...).
type dataciteDescription struct {
	Description     string `json:"description"`
	DescriptionType string `json:"descriptionType"`
}

func (d *datacite) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > d.Info().MaxPage {
		return nil, nil
	}

	// The brackets are part of the parameter names, so they are encoded as the
	// API documents them: page[number] / page[size].
	args := url.Values{}
	args.Set("query", text)
	args.Set("page[number]", strconv.Itoa(page))
	args.Set("page[size]", strconv.Itoa(datacitePerPage))

	req := netx.NewRequest(http.MethodGet, dataciteEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("User-Agent", dataciteUserAgent)
	return req, nil
}

func (d *datacite) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var payload dataciteAnswer
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("datacite: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, record := range payload.Data {
		title := datacitePlain(dataciteTitleOf(record.Attributes))
		if title == "" {
			continue
		}
		link := dataciteURL(record)
		if link == "" {
			continue
		}

		content := dataciteClip(dataciteAbstract(record.Attributes), dataciteSnippet)
		if content == "" {
			content = dataciteCitation(record.Attributes)
		}

		res := models.Result{URL: link, Title: title, Content: content}
		if date := dataciteDate(record.Attributes); date != nil {
			res.PublishedDate = date
		}
		res.Metadata = dataciteMeta(record.Attributes)
		out.Add(d.Info().Name, res)
	}

	return out, nil
}

// dataciteTitleOf prefers the main title and falls back to the first title
// whatever its type.
func dataciteTitleOf(attrs dataciteAttrs) string {
	fallback := ""
	for _, title := range attrs.Titles {
		text := engine.CleanSpace(title.Title)
		if text == "" {
			continue
		}
		switch strings.ToLower(engine.CleanSpace(title.TitleType)) {
		case "", "maintitle", "other":
			return text
		}
		if fallback == "" {
			fallback = text
		}
	}
	return fallback
}

// dataciteURL prefers the landing page DataCite registered for the DOI and falls
// back to the DOI resolver. Neither is a redirect wrapper.
func dataciteURL(record dataciteRecord) string {
	if link := strings.TrimSpace(record.Attributes.URL); strings.HasPrefix(link, "http") {
		return link
	}
	doi := engine.FirstNonEmpty(record.Attributes.DOI, record.ID)
	if doi = strings.TrimSpace(doi); doi != "" {
		return "https://doi.org/" + strings.TrimPrefix(doi, "https://doi.org/")
	}
	return ""
}

// dataciteMarkupRE matches the JATS/HTML tags DataCite abstracts carry.
var dataciteMarkupRE = regexp.MustCompile(`<[^<>]*>`)

// datacitePlain turns a markup fragment into plain text.
func datacitePlain(s string) string {
	if s == "" {
		return ""
	}
	return engine.CleanSpace(engine.Unescape(dataciteMarkupRE.ReplaceAllString(s, " ")))
}

// dataciteAbstract returns the abstract, or the first description of any type
// when no description is classified as one.
func dataciteAbstract(attrs dataciteAttrs) string {
	fallback := ""
	for _, description := range attrs.Descriptions {
		text := datacitePlain(description.Description)
		if text == "" {
			continue
		}
		if strings.EqualFold(engine.CleanSpace(description.DescriptionType), "abstract") {
			return text
		}
		if fallback == "" {
			fallback = text
		}
	}
	return fallback
}

// dataciteCitation renders "Creators · Container/Primary · Year" for records
// without a description.
func dataciteCitation(attrs dataciteAttrs) string {
	parts := make([]string, 0, 3)
	if creators := dataciteCreatorLine(attrs); creators != "" {
		parts = append(parts, creators)
	}
	venue := datacitePlain(attrs.Container.Title)
	if venue == "" {
		venue = engine.CleanSpace(attrs.Publisher)
	}
	if venue != "" {
		parts = append(parts, venue)
	}
	if attrs.PublicationYear > 0 {
		parts = append(parts, strconv.Itoa(attrs.PublicationYear))
	}
	return strings.Join(parts, " · ")
}

func dataciteCreatorLine(attrs dataciteAttrs) string {
	names := make([]string, 0, len(attrs.Creators))
	for _, creator := range attrs.Creators {
		name := engine.CleanSpace(creator.Name)
		if name == "" {
			name = engine.CleanSpace(strings.TrimSpace(creator.GivenName + " " + creator.FamilyName))
		}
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

// dataciteDate turns the publication year into a date; DataCite dates are
// years, so the first of January is the only defensible day.
func dataciteDate(attrs dataciteAttrs) *time.Time {
	if attrs.PublicationYear <= 0 {
		return nil
	}
	date := time.Date(attrs.PublicationYear, time.January, 1, 0, 0, 0, 0, time.UTC)
	return &date
}

// dataciteType is the resource type label: DataCite classifies with
// resourceTypeGeneral ("Dataset", "Software") and refines it with
// resourceType ("Preprint", "Computational notebook").
func dataciteType(attrs dataciteAttrs) string {
	general := engine.CleanSpace(attrs.Types.ResourceTypeGeneral)
	refined := engine.CleanSpace(attrs.Types.ResourceType)
	switch {
	case general == "" || strings.EqualFold(general, refined):
		return refined
	case refined != "":
		return refined + " (" + general + ")"
	default:
		return general
	}
}

func dataciteMeta(attrs dataciteAttrs) map[string]string {
	meta := map[string]string{}
	if doi := engine.CleanSpace(attrs.DOI); doi != "" {
		meta["doi"] = doi
	}
	if typ := dataciteType(attrs); typ != "" {
		meta["type"] = typ
	}
	if publisher := engine.CleanSpace(attrs.Publisher); publisher != "" {
		meta["publisher"] = publisher
	}
	if container := datacitePlain(attrs.Container.Title); container != "" {
		meta["journal"] = container
	}
	if attrs.PublicationYear > 0 {
		meta["year"] = strconv.Itoa(attrs.PublicationYear)
	}
	if creators := dataciteCreatorLine(attrs); creators != "" {
		meta["author"] = creators
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// dataciteClip truncates on rune boundaries so multi-byte text is never split.
func dataciteClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
