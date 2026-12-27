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

// wellcome searches the image catalogue of Wellcome Collection: the medical
// history, anatomy and science illustration archive of the Wellcome Trust.
// Tens of thousands of engravings, photographs and drawings, most of them in
// the public domain.
//
// The API is anonymous. The /images endpoint is the one to use: /works returns
// bibliographic records without pictures, while /images answers with the
// digital surrogate itself:
//
//	{"results":[{"id":"a7wfv9vu","type":"Image",
//	  "source":{"id":"eaf5rrag","title":"Astronomy: the surface of the moon. Engraving.",
//	            "type":"Work"},
//	  "thumbnail":{"url":"https://iiif.wellcomecollection.org/image/V0024724/info.json",
//	    "credit":"Wellcome Collection",
//	    "license":{"label":"Public Domain Mark"}},
//	  "locations":[{"url":"https://iiif.wellcomecollection.org/image/V0024724/info.json",...}],
//	  "aspectRatio":0.8125}]}
//
// The location is a IIIF Image API service: info.json describes the image, and
// the bitmaps live next to it under /full/<size>/0/default.jpg. The engine
// builds those two derivatives from the service URL, which is the only thing
// the payload hands out.
type wellcome struct{ *engine.Base }

const (
	// wellcomeImagesEndpoint is the anonymous image search API.
	wellcomeImagesEndpoint = "https://api.wellcomecollection.org/catalogue/v2/images"
	// wellcomeWorkPage is the public page of one image; it is addressed by the
	// work it belongs to plus the image id.
	wellcomeWorkPage = "https://wellcomecollection.org/works/"
	// wellcomePageSize is the number of hits requested per page.
	wellcomePageSize = 20
	// wellcomeDefaultMaxPage caps paging: the catalogue ranks by relevance and
	// the tail is noise.
	wellcomeDefaultMaxPage = 5
	// wellcomeIIIFPath renders a bitmap from an IIIF service URL.
	wellcomeIIIFPath = "/full/%s/0/default.jpg"
	// wellcomePictureSize is the width asked for the displayed picture.
	wellcomePictureSize = "1200,"
	// wellcomeThumbnailSize is the width asked for the grid thumbnail.
	wellcomeThumbnailSize = "300,"
)

func init() {
	engine.Register("wellcome", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newWellcomeEngine(cfg), nil
	})
}

// newWellcomeEngine builds the engine with its default metadata; the test
// calls it directly so it asserts the same Info the registry serves.
func newWellcomeEngine(cfg config.EngineConfig) *wellcome {
	return &wellcome{Base: engine.NewBase(cfg, engine.Info{
		Name:       "wellcome",
		Key:        "wellcome",
		Shortcut:   "wcol",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     true,
		MaxPage:    wellcomeDefaultMaxPage,
		Weight:     1.0,
	})}
}

// wellcomeImageSearch is the envelope of an answer.
type wellcomeImageSearch struct {
	Results []wellcomeImage `json:"results"`
	Total   int             `json:"totalResults"`
}

// wellcomeImage is one digital surrogate. The work it illustrates is nested
// under source; the licence and credit hang off the thumbnail and each
// location.
type wellcomeImage struct {
	ID          string                    `json:"id"`
	Type        string                    `json:"type"`
	Source      wellcomeSource            `json:"source"`
	Thumbnail   wellcomeDigitalLocation   `json:"thumbnail"`
	Locations   []wellcomeDigitalLocation `json:"locations"`
	AspectRatio float64                   `json:"aspectRatio"`
}

// wellcomeSource is the catalogue record the image belongs to.
type wellcomeSource struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Type  string `json:"type"`
}

// wellcomeDigitalLocation is one IIIF service, with the attribution that goes
// with it.
type wellcomeDigitalLocation struct {
	URL     string `json:"url"`
	Credit  string `json:"credit"`
	License struct {
		Label string `json:"label"`
	} `json:"license"`
}

func (w *wellcome) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := w.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("query", q.Query)
	args.Set("pageSize", strconv.Itoa(wellcomePageSize))
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, wellcomeImagesEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (w *wellcome) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api wellcomeImageSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("wellcome: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, image := range api.Results {
		id := engine.CleanSpace(image.ID)
		work := engine.CleanSpace(image.Source.ID)
		title := engine.Unescape(engine.CleanSpace(image.Source.Title))
		// The image page is /works/<work>/images?id=<image>; without the work
		// there is no page to link to.
		if id == "" || work == "" {
			continue
		}
		if title == "" {
			title = "Wellcome Collection image " + id
		}

		service := engine.FirstNonEmpty(
			wellcomeIIIFBase(image.Thumbnail.URL),
			wellcomeIIIFBase(wellcomeFirstLocation(image.Locations)),
		)
		picture := wellcomeIIIFURL(service, wellcomePictureSize)
		thumbnail := wellcomeIIIFURL(service, wellcomeThumbnailSize)

		out.Add(w.Info().Name, models.Result{
			URL:          wellcomeWorkPage + url.PathEscape(work) + "/images?id=" + url.QueryEscape(id),
			Title:        title,
			Content:      wellcomeContent(image),
			ImgSrc:       picture,
			ThumbnailSrc: thumbnail,
			Metadata:     wellcomeMetadata(image),
		})
	}

	return out, nil
}

// wellcomeFirstLocation is the first digital location of the record.
func wellcomeFirstLocation(locations []wellcomeDigitalLocation) string {
	for _, location := range locations {
		if raw := strings.TrimSpace(location.URL); raw != "" {
			return raw
		}
	}
	return ""
}

// wellcomeIIIFBase turns an IIIF service URL into the base the bitmap paths
// hang off: https://host/image/<id>/info.json -> https://host/image/<id>.
func wellcomeIIIFBase(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "http://") {
		return ""
	}
	return strings.TrimSuffix(raw, "/info.json")
}

// wellcomeIIIFURL asks the service for one bitmap, e.g. size "300," for a
// 300 px wide JPEG.
func wellcomeIIIFURL(base, size string) string {
	if base == "" {
		return ""
	}
	return base + fmt.Sprintf(wellcomeIIIFPath, size)
}

// wellcomeContent is the attribution line: licence, credit and the shape of
// the scan.
func wellcomeContent(image wellcomeImage) string {
	parts := make([]string, 0, 3)
	if license := engine.CleanSpace(image.Thumbnail.License.Label); license != "" {
		parts = append(parts, license)
	}
	if credit := engine.CleanSpace(image.Thumbnail.Credit); credit != "" {
		parts = append(parts, credit)
	}
	if image.AspectRatio > 0 {
		parts = append(parts, fmt.Sprintf("%.2f:1", image.AspectRatio))
	}
	if len(parts) == 0 {
		return "Wellcome Collection"
	}
	return museumClip(strings.Join(parts, " · "), museumSnippetRunes)
}

// wellcomeMetadata keeps the structured fields the UI can show later.
func wellcomeMetadata(image wellcomeImage) map[string]string {
	meta := map[string]string{}
	if id := engine.CleanSpace(image.ID); id != "" {
		meta["image_id"] = id
	}
	if license := engine.CleanSpace(image.Thumbnail.License.Label); license != "" {
		meta["license"] = license
	}
	if workType := engine.CleanSpace(image.Source.Type); workType != "" {
		meta["source_type"] = workType
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}
