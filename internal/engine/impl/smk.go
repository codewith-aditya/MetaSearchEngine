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

// smk searches the open collection of SMK, the National Gallery of Denmark:
// paintings, sculptures, prints and photographs, most of them photographed in
// high resolution and released for reuse. The API is anonymous.
//
// A hit is one items[] entry:
//
//	{"items":[{"object_number":"KMS8671","titles":[{"title":"Moon","type":"title"}],
//	  "frontend_url":"https://open.smk.dk/artwork/image/KMS8671",
//	  "image_thumbnail":"https://iip-thumb.smk.dk/iiif/jp2/f1881q263_kms8671.tif.../full/!1024,/0/default.jpg",
//	  "image_native":"https://api.smk.dk/api/v1/download/.../KMS8671.jpg",
//	  "image_width":3844,"image_height":4589,"public_domain":false,
//	  "production":[{"creator":"FOS"}],
//	  "production_date":[{"period":"2011"}],
//	  "object_names":[{"name":"Relief"}]}]}
//
// image_native is a download endpoint that answers with the full TIFF
// reconstruction (8 MB and up), so the engine shows image_thumbnail and asks
// the same IIIF thumbnail server for a 400 px copy for the grid. The filter
// has_image:true keeps the catalogue's unpublished records out.
type smk struct{ *engine.Base }

const (
	// smkSearchEndpoint is the anonymous search API.
	smkSearchEndpoint = "https://api.smk.dk/api/v1/art/search/"
	// smkArtworkURL renders the public page of one work, used when a record
	// carries no frontend_url.
	smkArtworkURL = "https://open.smk.dk/artwork/image/"
	// smkRows is the number of hits requested per page.
	smkRows = 20
	// smkDefaultMaxPage caps paging.
	smkDefaultMaxPage = 10
	// smkImageFilter keeps records that actually have a photograph.
	smkImageFilter = "[has_image:true]"
	// smkThumbnailFrom is the IIIF segment of the payload thumbnail.
	smkThumbnailFrom = "/full/!1024,/"
	// smkThumbnailTo is the IIIF segment of the grid thumbnail.
	smkThumbnailTo = "/full/!400,/"
)

func init() {
	engine.Register("smk", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newSmkEngine(cfg), nil
	})
}

// newSmkEngine builds the engine with its default metadata; the test calls it
// directly so it asserts the same Info the registry serves.
func newSmkEngine(cfg config.EngineConfig) *smk {
	return &smk{Base: engine.NewBase(cfg, engine.Info{
		Name:       "smk",
		Key:        "smk",
		Shortcut:   "smk",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     true,
		MaxPage:    smkDefaultMaxPage,
		Weight:     1.0,
	})}
}

// smkSearch is the envelope: items[] holds the works, found the hit count.
type smkSearch struct {
	Found int       `json:"found"`
	Rows  int       `json:"rows"`
	Items []smkItem `json:"items"`
}

// smkItem is one work. The API returns far more (dimensions, colours, rights,
// enrichment links); only what the result shows is decoded.
type smkItem struct {
	ObjectNumber   string `json:"object_number"`
	FrontendURL    string `json:"frontend_url"`
	ImageThumbnail string `json:"image_thumbnail"`
	ImageNative    string `json:"image_native"`
	ImageWidth     int    `json:"image_width"`
	ImageHeight    int    `json:"image_height"`
	PublicDomain   bool   `json:"public_domain"`
	Titles         []struct {
		Title string `json:"title"`
	} `json:"titles"`
	Production []struct {
		Creator string `json:"creator"`
	} `json:"production"`
	ProductionDate []struct {
		Period string `json:"period"`
	} `json:"production_date"`
	ObjectNames []struct {
		Name string `json:"name"`
	} `json:"object_names"`
}

func (s *smk) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := s.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("keys", q.Query)
	args.Set("offset", strconv.Itoa((page-1)*smkRows))
	args.Set("rows", strconv.Itoa(smkRows))
	args.Set("filters", smkImageFilter)

	req := netx.NewRequest(http.MethodGet, smkSearchEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (s *smk) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api smkSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("smk: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, item := range api.Items {
		number := engine.CleanSpace(item.ObjectNumber)
		if number == "" {
			continue
		}
		title := engine.Unescape(engine.CleanSpace(smkTitle(item)))
		if title == "" {
			title = number
		}
		picture := smkAbsoluteURL(item.ImageThumbnail)
		if picture == "" {
			picture = smkAbsoluteURL(item.ImageNative)
		}
		thumbnail := smkThumbnailURL(item.ImageThumbnail)

		out.Add(s.Info().Name, models.Result{
			URL:          smkPageURL(item, number),
			Title:        title,
			Content:      smkContent(item),
			ImgSrc:       picture,
			ThumbnailSrc: thumbnail,
			Metadata:     smkMetadata(item, number),
		})
	}

	return out, nil
}

// smkTitle is the first title entry, which is the work's own title.
func smkTitle(item smkItem) string {
	for _, title := range item.Titles {
		if value := strings.TrimSpace(title.Title); value != "" {
			return value
		}
	}
	return ""
}

// smkPageURL is the museum page of the work, derived from the object number
// when the payload carries no frontend_url.
func smkPageURL(item smkItem, number string) string {
	if page := smkAbsoluteURL(item.FrontendURL); page != "" {
		return page
	}
	return smkArtworkURL + url.PathEscape(number)
}

// smkAbsoluteURL drops anything that is not an absolute http(s) URL.
func smkAbsoluteURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "http://") {
		return ""
	}
	return raw
}

// smkThumbnailURL rewrites the 1024 px IIIF request the payload carries into a
// 400 px one; a URL with another shape is passed through unchanged.
func smkThumbnailURL(raw string) string {
	raw = smkAbsoluteURL(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, smkThumbnailFrom) {
		return raw
	}
	return strings.Replace(raw, smkThumbnailFrom, smkThumbnailTo, 1)
}

// smkContent renders the attribution line: maker, date, object name, size.
func smkContent(item smkItem) string {
	parts := make([]string, 0, 4)
	if maker := smkCreator(item); maker != "" {
		parts = append(parts, maker)
	}
	if period := smkPeriod(item); period != "" {
		parts = append(parts, period)
	}
	if name := smkObjectName(item); name != "" {
		parts = append(parts, name)
	}
	if item.ImageWidth > 0 && item.ImageHeight > 0 {
		parts = append(parts, fmt.Sprintf("%d×%d px", item.ImageWidth, item.ImageHeight))
	}
	if len(parts) == 0 {
		return "SMK – National Gallery of Denmark"
	}
	return museumClip(strings.Join(parts, " · "), museumSnippetRunes)
}

// smkCreator is the first credited artist.
func smkCreator(item smkItem) string {
	for _, production := range item.Production {
		if creator := engine.CleanSpace(production.Creator); creator != "" {
			return engine.Unescape(creator)
		}
	}
	return ""
}

// smkPeriod is the production period, e.g. "2011" or "1600-1700".
func smkPeriod(item smkItem) string {
	for _, date := range item.ProductionDate {
		if period := engine.CleanSpace(date.Period); period != "" {
			return period
		}
	}
	return ""
}

// smkObjectName is the classification, e.g. "Relief" or "Painting".
func smkObjectName(item smkItem) string {
	for _, object := range item.ObjectNames {
		if name := engine.CleanSpace(object.Name); name != "" {
			return name
		}
	}
	return ""
}

// smkMetadata keeps the structured fields the UI can show later.
func smkMetadata(item smkItem, number string) map[string]string {
	meta := map[string]string{"object_number": number}
	if maker := smkCreator(item); maker != "" {
		meta["creator"] = maker
	}
	if item.PublicDomain {
		meta["public_domain"] = "yes"
	}
	return meta
}
