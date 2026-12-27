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

// vam searches the Victoria and Albert Museum's collections API: 1.2 million
// catalogue records, the photographed ones served through the museum's IIIF
// image server. The v2 API is anonymous and answers in JSON; no key, no
// registration.
//
// A hit is one records[] entry:
//
//	{"records":[{"systemNumber":"O106023","accessionNumber":"RPS.345-2024",
//	  "objectType":"Photographic Positive on glass","_primaryTitle":"Full Moon # 82",
//	  "_primaryDate":"ca. 1855","_primaryPlace":"",
//	  "_primaryMaker":{"name":"William, Crookes"},
//	  "_primaryImageId":"2007BM3146",
//	  "_images":{"_primary_thumbnail":"https://framemark.vam.ac.uk/collections/2007BM3146/full/!100,100/0/default.jpg",
//	             "_iiif_image_base_url":"https://framemark.vam.ac.uk/collections/2007BM3146/"}}]}
//
// _primary_thumbnail is a 100 px IIIF fit, too small to show large; the engine
// asks the same service for an 800 px fit instead and keeps the payload
// thumbnail for the grid.
type vam struct{ *engine.Base }

const (
	// vamSearchEndpoint is the anonymous object search.
	vamSearchEndpoint = "https://api.vam.ac.uk/v2/objects/search"
	// vamItemURL renders the public page of one object.
	vamItemURL = "https://collections.vam.ac.uk/item/"
	// vamPageSize is the number of hits requested per page.
	vamPageSize = 20
	// vamDefaultMaxPage caps paging.
	vamDefaultMaxPage = 10
	// vamPicturePath is the IIIF request for the displayed picture: fit inside
	// 800x800, never upscale.
	vamPicturePath = "full/!800,800/0/default.jpg"
)

func init() {
	engine.Register("vam", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newVamEngine(cfg), nil
	})
}

// newVamEngine builds the engine with its default metadata; the test calls it
// directly so it asserts the same Info the registry serves.
func newVamEngine(cfg config.EngineConfig) *vam {
	return &vam{Base: engine.NewBase(cfg, engine.Info{
		Name:       "vam",
		Key:        "vam",
		Shortcut:   "vam",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     true,
		MaxPage:    vamDefaultMaxPage,
		Weight:     1.0,
	})}
}

// vamSearch is the envelope: records[] holds the objects, info the counters.
type vamSearch struct {
	Info struct {
		RecordCount int `json:"record_count"`
		Pages       int `json:"pages"`
		Page        int `json:"page"`
	} `json:"info"`
	Records []vamObject `json:"records"`
}

// vamObject is one record. The API returns more (materials, techniques,
// dimensions, gallery location); only what the result shows is decoded.
type vamObject struct {
	SystemNumber    string `json:"systemNumber"`
	AccessionNumber string `json:"accessionNumber"`
	ObjectType      string `json:"objectType"`
	PrimaryTitle    string `json:"_primaryTitle"`
	PrimaryDate     string `json:"_primaryDate"`
	PrimaryPlace    string `json:"_primaryPlace"`
	PrimaryImageID  string `json:"_primaryImageId"`
	PrimaryMaker    struct {
		Name string `json:"name"`
	} `json:"_primaryMaker"`
	Images struct {
		PrimaryThumbnail string `json:"_primary_thumbnail"`
		IIIFBaseURL      string `json:"_iiif_image_base_url"`
	} `json:"_images"`
}

func (v *vam) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := v.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("page_size", strconv.Itoa(vamPageSize))
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, vamSearchEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (v *vam) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api vamSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("vam: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, object := range api.Records {
		system := engine.CleanSpace(object.SystemNumber)
		if system == "" {
			continue
		}
		title := engine.Unescape(engine.CleanSpace(object.PrimaryTitle))
		if title == "" {
			title = vamFallbackTitle(object)
		}
		if title == "" {
			continue
		}
		// This is an image engine: records whose photographs are not published
		// are dropped instead of shown as a title with a hole.
		thumbnail := vamAbsoluteURL(object.Images.PrimaryThumbnail)
		picture := vamPictureURL(object.Images.IIIFBaseURL)
		if picture == "" {
			picture = thumbnail
		}
		if thumbnail == "" && picture == "" {
			continue
		}

		out.Add(v.Info().Name, models.Result{
			URL:          vamItemURL + url.PathEscape(system) + "/",
			Title:        title,
			Content:      vamContent(object),
			ImgSrc:       picture,
			ThumbnailSrc: thumbnail,
			Metadata:     vamMetadata(object),
		})
	}

	return out, nil
}

// vamFallbackTitle labels an untitled record with what the museum does: the
// object type plus the accession number.
func vamFallbackTitle(object vamObject) string {
	objectType := engine.CleanSpace(object.ObjectType)
	accession := engine.CleanSpace(object.AccessionNumber)
	switch {
	case objectType != "" && accession != "":
		return objectType + " " + accession
	case accession != "":
		return accession
	default:
		return objectType
	}
}

// vamAbsoluteURL drops anything that is not an absolute http(s) URL.
func vamAbsoluteURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "http://") {
		return ""
	}
	return raw
}

// vamPictureURL builds the 800 px IIIF request from the service base URL.
func vamPictureURL(base string) string {
	base = vamAbsoluteURL(base)
	if base == "" {
		return ""
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return base + vamPicturePath
}

// vamContent renders the attribution line: maker, date, place, object type,
// accession number.
func vamContent(object vamObject) string {
	parts := make([]string, 0, 5)
	if maker := engine.Unescape(engine.CleanSpace(object.PrimaryMaker.Name)); maker != "" {
		parts = append(parts, maker)
	}
	if date := engine.CleanSpace(object.PrimaryDate); date != "" {
		parts = append(parts, date)
	}
	if place := engine.CleanSpace(object.PrimaryPlace); place != "" {
		parts = append(parts, place)
	}
	if objectType := engine.CleanSpace(object.ObjectType); objectType != "" {
		parts = append(parts, objectType)
	}
	if accession := engine.CleanSpace(object.AccessionNumber); accession != "" {
		parts = append(parts, accession)
	}
	if len(parts) == 0 {
		return "Victoria and Albert Museum"
	}
	return museumClip(strings.Join(parts, " · "), museumSnippetRunes)
}

// vamMetadata keeps the structured fields the UI can show later.
func vamMetadata(object vamObject) map[string]string {
	meta := map[string]string{}
	if accession := engine.CleanSpace(object.AccessionNumber); accession != "" {
		meta["accession_number"] = accession
	}
	if maker := engine.Unescape(engine.CleanSpace(object.PrimaryMaker.Name)); maker != "" {
		meta["maker"] = maker
	}
	if objectType := engine.CleanSpace(object.ObjectType); objectType != "" {
		meta["object_type"] = objectType
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}
