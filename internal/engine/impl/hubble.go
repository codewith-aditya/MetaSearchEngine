package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// hubble searches the ESA/Hubble image archive: every picture the Hubble Space
// Telescope released, with the press release it belongs to. The site has no
// JSON API, but its image listing is server rendered and ships the whole first
// page of hits as a JavaScript literal, so no browser and no second request are
// needed:
//
//	var images = [
//	    {
//	        id: 'heic0601a',
//	        title: 'Hubble&#39;s sharpest view of the Orion Nebula',
//	        width: 18000,
//	        height: 18000,
//	        src: 'https://cdn.esahubble.org/archives/images/thumb300y/heic0601a.jpg',
//	        url: '/images/heic0601a/',
//	        potw: ''
//	    },
//	    ...
//
// The literal is scanned with a pattern that pins the field order, which is
// what the template emits; a trailer that does not match simply yields no hit.
// The CDN keeps one directory per derivative (thumb300y, screen, large), so the
// picture URL is the payload thumbnail with the segment swapped: thumb300y is
// 300 px, screen 1024 px, large the 40 MB original.
type hubble struct{ *engine.Base }

const (
	// hubbleSearchEndpoint is the server rendered image search.
	hubbleSearchEndpoint = "https://esahubble.org/images/"
	// hubbleSiteURL is the origin the payload's relative links are resolved
	// against.
	hubbleSiteURL = "https://esahubble.org"
	// hubbleDefaultMaxPage caps paging: fifty hits a page, ranked by the CMS.
	hubbleDefaultMaxPage = 5
	// hubbleThumbSegment is the derivative the payload links to.
	hubbleThumbSegment = "/thumb300y/"
	// hubbleScreenSegment is the 1024 px derivative used as the picture.
	hubbleScreenSegment = "/screen/"
	// hubbleUserAgent is sent because the site answers 403 to the bare Go
	// client and to requests without a browser identity.
	hubbleUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// hubbleHit matches one entry of the `var images = [...]` literal. Single
// quotes inside the strings are HTML escaped by the template, so they cannot
// terminate a match early.
var hubbleHit = regexp.MustCompile(`id: '([^']+)',\s*title: '([^']*)',\s*width: (\d+),\s*height: (\d+),\s*src: '([^']*)',\s*url: '([^']*)'`)

func init() {
	engine.Register("hubble", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newHubbleEngine(cfg), nil
	})
}

// newHubbleEngine builds the engine with its default metadata; the test calls
// it directly so it asserts the same Info the registry serves.
func newHubbleEngine(cfg config.EngineConfig) *hubble {
	return &hubble{Base: engine.NewBase(cfg, engine.Info{
		Name:       "hubble",
		Key:        "hubble",
		Shortcut:   "hst",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     true,
		MaxPage:    hubbleDefaultMaxPage,
		Weight:     1.0,
	})}
}

func (h *hubble) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := h.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("search", q.Query)
	if page > 1 {
		args.Set("page", strconv.Itoa(page))
	}

	req := netx.NewRequest(http.MethodGet, hubbleSearchEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	req.SetHeader("Accept-Language", "en-GB,en;q=0.9")
	req.SetHeader("User-Agent", hubbleUserAgent)
	return req, nil
}

func (h *hubble) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	matches := hubbleHit.FindAllStringSubmatch(string(resp.Body), -1)
	if len(matches) == 0 {
		return nil, fmt.Errorf("hubble: no image found in the listing")
	}

	out := &engine.Results{}
	for _, match := range matches {
		id := engine.CleanSpace(match[1])
		title := engine.Unescape(engine.CleanSpace(match[2]))
		if id == "" || title == "" {
			continue
		}
		picture := hubbleScreenURL(match[5])
		link := hubbleAbsoluteURL(match[6])

		out.Add(h.Info().Name, models.Result{
			URL:          engine.FirstNonEmpty(link, hubbleSiteURL+"/images/"+url.PathEscape(id)+"/"),
			Title:        title,
			Content:      hubbleContent(id, match[3], match[4]),
			ImgSrc:       picture,
			ThumbnailSrc: hubbleAbsoluteURL(match[5]),
			Metadata:     map[string]string{"image_id": id},
		})
	}

	return out, nil
}

// hubbleAbsoluteURL resolves a payload link against the site origin and drops
// anything that is not http(s).
func hubbleAbsoluteURL(raw string) string {
	raw = strings.TrimSpace(raw)
	switch {
	case raw == "":
		return ""
	case strings.HasPrefix(raw, "/"):
		return hubbleSiteURL + raw
	case strings.HasPrefix(raw, "https://"), strings.HasPrefix(raw, "http://"):
		return raw
	default:
		return ""
	}
}

// hubbleScreenURL swaps the 300 px thumbnail segment for the 1024 px one; a
// URL that does not carry the segment is passed through unchanged.
func hubbleScreenURL(raw string) string {
	raw = hubbleAbsoluteURL(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, hubbleThumbSegment) {
		return raw
	}
	return strings.Replace(raw, hubbleThumbSegment, hubbleScreenSegment, 1)
}

// hubbleContent labels the hit: the archive, the release id and the shape of
// the original.
func hubbleContent(id, width, height string) string {
	text := "ESA/Hubble · " + id
	if width != "" && height != "" && width != "0" && height != "0" {
		text += " · " + width + "×" + height + " px"
	}
	return museumClip(text, museumSnippetRunes)
}
