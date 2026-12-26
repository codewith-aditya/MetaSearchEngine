package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// openverse searches the Openverse image collection: openly licensed pictures
// from Flickr, Wikimedia Commons, museums and similar providers. The API
// returns the direct image URL, a thumbnail, the landing page and the licence
// metadata in one JSON document, so there is no markup to scrape.
//
// The endpoint is anonymous and rate limited, no key required.
type openverse struct{ *engine.Base }

const (
	// openverseEndpoint is the image search API.
	openverseEndpoint = "https://api.openverse.org/v1/images/"
	// openversePageSize is the number of hits requested per page.
	openversePageSize = 20
)

func init() {
	engine.Register("openverse", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newOpenverseEngine(cfg), nil
	})
}

// newOpenverseEngine builds the engine with its default metadata; the test
// calls it directly so it asserts against the same Info the registry sees.
func newOpenverseEngine(cfg config.EngineConfig) *openverse {
	return &openverse{Base: engine.NewBase(cfg, engine.Info{
		Name:       "openverse",
		Key:        "openverse",
		Shortcut:   "opv",
		Categories: engine.JoinCategories("images"),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

// openverseAPI is the subset of the search response the engine reads.
type openverseAPI struct {
	Results []struct {
		Title          string `json:"title"`
		URL            string `json:"url"`
		Thumbnail      string `json:"thumbnail"`
		ForeignLanding string `json:"foreign_landing_url"`
		Creator        string `json:"creator"`
		License        string `json:"license"`
		LicenseVersion string `json:"license_version"`
		Source         string `json:"source"`
		Width          int    `json:"width"`
		Height         int    `json:"height"`
	} `json:"results"`
}

func (o *openverse) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := 1
	if o.Info().Paging && q.PageNo > 1 {
		page = q.PageNo
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("page_size", fmt.Sprint(openversePageSize))
	args.Set("page", fmt.Sprint(page))

	req := netx.NewRequest(http.MethodGet, openverseEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (o *openverse) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api openverseAPI
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("openverse: parse error: %w", err)
	}
	out := &engine.Results{}

	for _, item := range api.Results {
		// foreign_landing_url is the page the image lives on; url is the file
		// itself. The landing page is what belongs in a result link.
		landing := openverseURL(item.ForeignLanding)
		image := openverseURL(item.URL)
		target := engine.FirstNonEmpty(landing, image)
		if target == "" {
			continue
		}
		thumbnail := openverseURL(item.Thumbnail)
		if thumbnail == "" {
			thumbnail = image
		}

		title := engine.CleanSpace(item.Title)
		if title == "" {
			// Untitled uploads are common on Flickr; the creator is the only
			// label the API gives us.
			if creator := engine.CleanSpace(item.Creator); creator != "" {
				title = "Image by " + creator
			} else {
				continue
			}
		}

		res := models.Result{
			URL:          target,
			Title:        title,
			Content:      openverseContent(item.Creator, item.License, item.LicenseVersion, item.Source, item.Width, item.Height),
			ImgSrc:       image,
			ThumbnailSrc: thumbnail,
			Metadata:     openverseMetadata(item.Creator, item.License, item.LicenseVersion, item.Source),
		}
		out.Add(o.Info().Name, res)
	}

	return out, nil
}

// openverseURL normalises an absolute URL and drops anything unusable.
func openverseURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return ""
	}
	return engine.UnwrapSearchURL(raw)
}

// openverseContent renders the licence line shown under the hit.
func openverseContent(creator, license, licenseVersion, source string, width, height int) string {
	parts := make([]string, 0, 4)
	if c := engine.CleanSpace(creator); c != "" {
		parts = append(parts, c)
	}
	if lic := openverseLicense(license, licenseVersion); lic != "" {
		parts = append(parts, lic)
	}
	if s := engine.CleanSpace(source); s != "" {
		parts = append(parts, s)
	}
	if width > 0 && height > 0 {
		parts = append(parts, fmt.Sprintf("%d×%d px", width, height))
	}
	return strings.Join(parts, " · ")
}

// openverseLicense formats the licence the way the API's attribution text
// does: "CC BY-NC-SA 2.0".
func openverseLicense(license, version string) string {
	license = strings.ToUpper(engine.CleanSpace(license))
	if license == "" {
		return ""
	}
	out := "CC " + license
	if v := engine.CleanSpace(version); v != "" {
		out += " " + v
	}
	return out
}

// openverseMetadata keeps the structured fields the UI can show later.
func openverseMetadata(creator, license, licenseVersion, source string) map[string]string {
	meta := map[string]string{}
	if v := engine.CleanSpace(creator); v != "" {
		meta["creator"] = v
	}
	if v := engine.CleanSpace(license); v != "" {
		meta["license"] = openverseLicense(license, licenseVersion)
	}
	if v := engine.CleanSpace(source); v != "" {
		meta["source"] = v
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}
