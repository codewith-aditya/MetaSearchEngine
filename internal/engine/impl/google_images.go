package impl

import (
	"context"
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

// googleImages is the Google IMAGE engine.
//
// Google redirects `tbm=isch` to the JavaScript image UI (`udm=2`) for desktop
// clients, and that UI ships no markup: the whole body is a "/httpservice/
// retry/enablejs" stub with zero image URLs. The endpoint still renders plain
// HTML for a mobile device identity, and in that document every hit is a
// `/imgres?imgurl=…&imgrefurl=…&h=…&w=…` anchor wrapping a thumbnail <img>,
// with no caption anywhere (the thumbnail's alt attribute is empty). The parser
// therefore reads the metadata from the anchor's query string, which is what
// the page actually contains, and falls back to the source site's host as the
// title — Google itself does not provide a title for these hits.
//
// Anything pulled out of the query string is used verbatim: imgurl → ImgSrc,
// the thumbnail's src → ThumbnailSrc, imgrefurl → URL, "w x h" → Content. No
// field is invented, and no inline script array is parsed: the document this
// endpoint returns has none.
//
// Paging is disabled in Info. The URL shape accepts `ijn=<page>`, but a live
// request with ijn=1 returned the same leading images as ijn=0 (only a shorter
// page), so advertising paging would promise results the engine cannot deliver.
type googleImages struct{ *engine.Base }

func init() {
	engine.Register("google_images", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &googleImages{Base: engine.NewBase(cfg, engine.Info{
			Name:       "google images",
			Key:        "google_images",
			Shortcut:   "goi",
			Categories: engine.JoinCategories("images"),
			Paging:     false,
			MaxPage:    1,
			Weight:     1.0,
		})}, nil
	})
}

// googleImagesUA is the device identity Google serves the no-JavaScript image
// page to. A desktop browser identity gets the JavaScript stub instead; netx
// rotates desktop identities, so the engine sets its own User-Agent (which netx
// documents as the supported escape hatch).
const googleImagesUA = "SAMSUNG-GT-S5230"

// googleImagesEndpoint is the image search endpoint.
const googleImagesEndpoint = "https://www.google.com/search"

func (g *googleImages) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := 1
	if g.Info().Paging {
		if q.PageNo > 1 {
			page = q.PageNo
		}
	}

	args := url.Values{}
	// The whole parameter set is required: dropping hl, ie/oe or sca_esv made
	// Google answer 403 in live testing instead of rendering results.
	args.Set("hl", "en")
	args.Set("q", q.Query)
	args.Set("tbm", "isch")
	args.Set("ie", "utf-8")
	args.Set("oe", "utf-8")
	args.Set("sca_esv", "1")
	if page > 1 {
		args.Set("ijn", strconv.Itoa(page-1))
	}

	req := netx.NewRequest(http.MethodGet, googleImagesEndpoint+"?"+args.Encode())
	req.SetHeader("User-Agent", googleImagesUA)
	req.SetHeader("Accept", "*/*")
	return req, nil
}

func (g *googleImages) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	if len(resp.Body) == 0 {
		return nil, fmt.Errorf("google images: empty response")
	}

	body := resp.Text()
	if strings.Contains(body, "detected unusual traffic") || strings.Contains(body, "/sorry/") ||
		strings.Contains(body, "sorry.google.com") || strings.Contains(body, "solveSimpleChallenge") {
		return nil, fmt.Errorf("google images: CAPTCHA")
	}

	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("google images: parse error, empty document")
	}

	out := &engine.Results{}

	// Every rendered hit: an anchor to /imgres carrying the real image URL and
	// the page the image was found on.
	for _, anchor := range engine.Find(doc, `//a[contains(@href, "/imgres?")]`) {
		params, ok := googleImagesResParams(engine.Attr(anchor, "href"))
		if !ok {
			continue
		}
		pageURL := engine.UnwrapGoogleURL(engine.CleanSpace(params.Get("imgrefurl")))
		imgURL := engine.CleanSpace(params.Get("imgurl"))
		if !strings.HasPrefix(pageURL, "http") || !strings.HasPrefix(imgURL, "http") {
			continue
		}

		// The thumbnail's alt attribute is empty on this page, so the host of
		// the source page is the title of last resort.
		title := engine.CleanSpace(engine.Unescape(engine.FindAttr(anchor, `.//img/@alt`)))
		if title == "" {
			title = googleImagesHost(pageURL)
		}
		if title == "" {
			continue
		}

		res := models.Result{
			URL:     pageURL,
			Title:   title,
			ImgSrc:  imgURL,
			Content: googleImagesResolution(params),
		}
		if thumb := engine.FindAttr(anchor, `.//img/@src`); strings.HasPrefix(thumb, "http") {
			res.ThumbnailSrc = thumb
		}
		out.Add(g.Info().Name, res)
	}

	// Fallback for a document that keeps the image in the DOM instead of the
	// /imgres query string (the layout Google serves JS-capable clients uses
	// data-src for the full image and src for the thumbnail). Unverified from a
	// plain HTTP client — Google does not render that DOM for one — so it is a
	// safety net, not the primary path.
	if len(out.Results) == 0 {
		for _, anchor := range engine.Find(doc, `//a[.//img[@data-src]]`) {
			img := engine.FindOne(anchor, `.//img[@data-src]`)
			imgURL := engine.CleanSpace(engine.Attr(img, "data-src"))
			pageURL := engine.UnwrapGoogleURL(engine.CleanSpace(engine.Attr(anchor, "href")))
			if strings.HasPrefix(pageURL, "/") {
				pageURL = engine.AbsURL(googleImagesEndpoint, pageURL)
			}
			if !strings.HasPrefix(pageURL, "http") || !strings.HasPrefix(imgURL, "http") {
				continue
			}
			title := engine.CleanSpace(engine.Unescape(engine.Attr(img, "alt")))
			if title == "" {
				title = googleImagesHost(pageURL)
			}
			if title == "" {
				continue
			}
			res := models.Result{URL: pageURL, Title: title, ImgSrc: imgURL}
			if thumb := engine.Attr(img, "src"); strings.HasPrefix(thumb, "http") {
				res.ThumbnailSrc = thumb
			}
			out.Add(g.Info().Name, res)
		}
	}

	return out, nil
}

// googleImagesResParams parses the query string of an /imgres href.
func googleImagesResParams(href string) (url.Values, bool) {
	href = strings.TrimSpace(href)
	if href == "" {
		return nil, false
	}
	u, err := url.Parse(href)
	if err != nil {
		return nil, false
	}
	if !strings.Contains(u.Path, "/imgres") {
		return nil, false
	}
	params := u.Query()
	if params.Get("imgurl") == "" {
		return nil, false
	}
	return params, true
}

// googleImagesHost is the title of last resort: the source site of the image.
func googleImagesHost(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.TrimPrefix(u.Host, "www.")
}

// googleImagesResolution renders the w/h pair the /imgres link carries.
func googleImagesResolution(params url.Values) string {
	w, h := params.Get("w"), params.Get("h")
	if w == "" || h == "" {
		return ""
	}
	return w + " x " + h
}
