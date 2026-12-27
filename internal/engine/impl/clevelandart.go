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

// clevelandart searches the Cleveland Museum of Art's open access collection:
// roughly 35 000 published works, most of them photographed, most of them CC0.
// The API is anonymous and answers with the same JSON the museum's own site
// renders, so nothing is scraped and no key is involved.
//
// A hit is one data[] entry. The interesting parts:
//
//	{"data":[{"id":152499,"title":"The Moon-Viewing Promontory, ...",
//	  "url":"https://clevelandart.org/art/1985.320","creation_date":"1857",
//	  "culture":["Japan, Edo period (1615-1868)"],"technique":"Color woodblock print",
//	  "department":"Japanese Art","accession_number":"1985.320",
//	  "share_license_status":"CC0",
//	  "creators":[{"description":"Utagawa Hiroshige (Japanese, 1797-1858)"}],
//	  "images":{"web":{"url":"https://openaccess-cdn.clevelandart.org/1985.320/1985.320_web.jpg",
//	                   "width":"613","height":"900"},
//	            "print":{"url":".../1985.320_print.jpg","width":"2317"}}}]}
//
// images.web is the 600-900 px derivative (used as the thumbnail) and
// images.print the 1600-3200 px one (used as the picture).
type clevelandart struct{ *engine.Base }

const (
	// clevelandSearchEndpoint is the anonymous search API.
	clevelandSearchEndpoint = "https://openaccess-api.clevelandart.org/api/artworks/"
	// clevelandWorkURL renders the museum page of one work, used when a record
	// carries no url of its own.
	clevelandWorkURL = "https://clevelandart.org/art/"
	// clevelandPageSize is the largest page the API serves comfortably.
	clevelandPageSize = 20
	// clevelandDefaultMaxPage caps paging: the API has no relevance tuning, so
	// deep pages drift off topic.
	clevelandDefaultMaxPage = 5
)

func init() {
	engine.Register("clevelandart", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newClevelandArtEngine(cfg), nil
	})
}

// newClevelandArtEngine builds the engine with its default metadata; the test
// calls it directly so it asserts the same Info the registry serves.
func newClevelandArtEngine(cfg config.EngineConfig) *clevelandart {
	return &clevelandart{Base: engine.NewBase(cfg, engine.Info{
		Name:       "clevelandart",
		Key:        "clevelandart",
		Shortcut:   "cle",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     true,
		MaxPage:    clevelandDefaultMaxPage,
		Weight:     1.0,
	})}
}

// clevelandSearch is the envelope: data[] holds the works, info the counters.
type clevelandSearch struct {
	Data []clevelandWork `json:"data"`
}

// clevelandWork is one record. The API returns far more (provenance,
// exhibitions, dimensions); only what the result shows is decoded.
type clevelandWork struct {
	ID                 int      `json:"id"`
	AccessionNumber    string   `json:"accession_number"`
	Title              string   `json:"title"`
	URL                string   `json:"url"`
	CreationDate       string   `json:"creation_date"`
	Technique          string   `json:"technique"`
	Department         string   `json:"department"`
	ShareLicenseStatus string   `json:"share_license_status"`
	Culture            []string `json:"culture"`
	Creators           []struct {
		Description string `json:"description"`
	} `json:"creators"`
	Images struct {
		Web   clevelandImage `json:"web"`
		Print clevelandImage `json:"print"`
	} `json:"images"`
}

// clevelandImage is one derivative. Width and height are strings, not numbers.
type clevelandImage struct {
	URL    string `json:"url"`
	Width  string `json:"width"`
	Height string `json:"height"`
}

func (c *clevelandart) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := c.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("limit", strconv.Itoa(clevelandPageSize))
	args.Set("skip", strconv.Itoa((page-1)*clevelandPageSize))
	// has_image=1 keeps the text-only records out: this is an image engine.
	args.Set("has_image", "1")

	req := netx.NewRequest(http.MethodGet, clevelandSearchEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (c *clevelandart) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api clevelandSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("clevelandart: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, work := range api.Data {
		title := engine.Unescape(engine.CleanSpace(work.Title))
		if title == "" {
			continue
		}
		link := clevelandAbsoluteURL(work.URL)
		if link == "" {
			if accession := strings.TrimSpace(work.AccessionNumber); accession != "" {
				link = clevelandWorkURL + url.PathEscape(accession)
			}
		}
		if link == "" {
			continue
		}

		picture := engine.FirstNonEmpty(
			clevelandAbsoluteURL(work.Images.Print.URL),
			clevelandAbsoluteURL(work.Images.Web.URL),
		)
		thumbnail := engine.FirstNonEmpty(clevelandAbsoluteURL(work.Images.Web.URL), picture)

		out.Add(c.Info().Name, models.Result{
			URL:          link,
			Title:        title,
			Content:      clevelandContent(work),
			ImgSrc:       picture,
			ThumbnailSrc: thumbnail,
			Metadata:     clevelandMetadata(work),
		})
	}

	return out, nil
}

// clevelandAbsoluteURL drops anything that is not an absolute http(s) URL.
func clevelandAbsoluteURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "http://") {
		return ""
	}
	return raw
}

// clevelandContent renders the attribution line: maker, date, culture,
// technique, licence. Empty pieces are skipped rather than printed as gaps.
func clevelandContent(work clevelandWork) string {
	parts := make([]string, 0, 6)
	if maker := clevelandCreator(work); maker != "" {
		parts = append(parts, maker)
	}
	if date := engine.CleanSpace(work.CreationDate); date != "" {
		parts = append(parts, date)
	}
	if culture := engine.CleanSpace(strings.Join(work.Culture, ", ")); culture != "" {
		parts = append(parts, culture)
	}
	if technique := engine.CleanSpace(work.Technique); technique != "" {
		parts = append(parts, technique)
	}
	if license := engine.CleanSpace(work.ShareLicenseStatus); license != "" {
		parts = append(parts, license)
	}
	if len(parts) == 0 {
		return "Cleveland Museum of Art"
	}
	return museumClip(strings.Join(parts, " · "), museumSnippetRunes)
}

// clevelandCreator is the first credited maker, the way the museum page shows
// it.
func clevelandCreator(work clevelandWork) string {
	for _, creator := range work.Creators {
		if name := engine.CleanSpace(creator.Description); name != "" {
			return engine.Unescape(name)
		}
	}
	return ""
}

// clevelandMetadata keeps the structured fields the UI can show later.
func clevelandMetadata(work clevelandWork) map[string]string {
	meta := map[string]string{}
	if accession := engine.CleanSpace(work.AccessionNumber); accession != "" {
		meta["accession_number"] = accession
	}
	if department := engine.CleanSpace(work.Department); department != "" {
		meta["department"] = department
	}
	if license := engine.CleanSpace(work.ShareLicenseStatus); license != "" {
		meta["license"] = license
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}
