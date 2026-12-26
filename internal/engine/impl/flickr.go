package impl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// flickr searches Flickr's public photo stream: the largest catalogue of
// Creative-Commons and all-rights-reserved photography there is. It fills the
// images category next to openverse and the bing/google image engines, and it
// is the only one of them that answers with a real photo page per hit.
//
// The search page is a JavaScript application, but it ships its first page of
// results as a server-rendered model, so no browser is needed. The grid gives
// the thumbnails, and the model export next to it gives the metadata:
//
//	modelExport: {"main":{"search-photos-lite-models":[{"data":{"photos":
//	  {"data":{"_data":[{"data":{"_flickrModelRegistry":"photo-lite-models",
//	    "id":"38748906441","pathAlias":"pokemonadechroma",
//	    "username":"_ PokemonaDeChroma _","title":"sunset",
//	    "faveCount":453,"commentCount":70,
//	    "sizes":{"data":{"n":{"data":{"displayUrl":"//live.staticflickr.com/4547/
//	      38748906441_2a4b2af2c47_n.jpg"}}, ...}}}}, ...]}}}]}]}}
//
// The object is a JavaScript literal, not a response body, so it is cut out of
// the page with a brace scan before it is decoded. Paging is `?text=...&page=N`
// and each page renders its own model.
type flickr struct{ *engine.Base }

const (
	// flickrBaseURL is the site root; `base_url` overrides it.
	flickrBaseURL = "https://www.flickr.com"
	// flickrSearchPath is the server rendered search page.
	flickrSearchPath = "/search/"
	// flickrDefaultMaxPage caps the page number: the model carries twenty-five
	// photos a page and relevance is gone after a few pages.
	flickrDefaultMaxPage = 10
	// flickrSnippetChars is the display budget, ellipsis included.
	flickrSnippetChars = 300
	// flickrModelMarker is the assignment that starts the model export.
	flickrModelMarker = "modelExport:"
	// flickrModelKey is the model the photo grid registers itself under.
	flickrModelKey = "search-photos-lite-models"
)

func init() {
	engine.Register("flickr", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newFlickrEngine(cfg), nil
	})
}

// newFlickrEngine builds the engine with its default metadata; the test calls
// it directly so it asserts the same Info the registry serves.
func newFlickrEngine(cfg config.EngineConfig) *flickr {
	return &flickr{Base: engine.NewBase(cfg, engine.Info{
		Name:       "flickr",
		Key:        "flickr",
		Shortcut:   "fl",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     true,
		MaxPage:    flickrDefaultMaxPage,
		Weight:     1.0,
	})}
}

// baseURL is the site root, honouring a `base_url` setting.
func (f *flickr) baseURL() string {
	return strings.TrimSuffix(strings.TrimSpace(f.Config().ExtraStr("base_url", flickrBaseURL)), "/")
}

func (f *flickr) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := f.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("text", q.Query)
	if page > 1 {
		args.Set("page", strconv.Itoa(page))
	}

	req := netx.NewRequest(http.MethodGet, f.baseURL()+flickrSearchPath+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

// flickrExport is the outer shape of the model export: one entry per registered
// model, keyed by model name. The entries are kept raw because the page
// registers several models with different shapes — the photo grid, one
// reference ("~0", "~1") per photo, and the Getty advert strip — and decoding
// them all with one Go type would fail on the first one that does not match.
type flickrExport struct {
	Main map[string][]json.RawMessage `json:"main"`
}

// flickrModel is one registered model. Only the photo list is read; the export
// also carries the search form state, the ad config and the layout parameters.
type flickrModel struct {
	Data struct {
		Photos struct {
			Data struct {
				Photos []flickrPhoto `json:"_data"`
			} `json:"data"`
		} `json:"photos"`
	} `json:"data"`
}

// flickrPhoto is one hit. The model wraps every value in a "data" envelope and
// marks it with an export type, so the fields are one level deeper than the
// name suggests.
type flickrPhoto struct {
	Data struct {
		ID           string `json:"id"`
		PathAlias    string `json:"pathAlias"`
		Username     string `json:"username"`
		Title        string `json:"title"`
		Description  string `json:"description"`
		FaveCount    int    `json:"faveCount"`
		CommentCount int    `json:"commentCount"`
		Sizes        struct {
			Data map[string]struct {
				Data struct {
					DisplayURL string `json:"displayUrl"`
					Width      int    `json:"width"`
					Height     int    `json:"height"`
				} `json:"data"`
			} `json:"data"`
		} `json:"sizes"`
	} `json:"data"`
}

func (f *flickr) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	blob := flickrModelObject(resp.Body)
	if len(blob) == 0 {
		return nil, fmt.Errorf("flickr: the search page carried no result model")
	}
	var export flickrExport
	if err := json.Unmarshal(blob, &export); err != nil {
		return nil, fmt.Errorf("flickr: parse error: %w", err)
	}

	base := f.baseURL()
	out := &engine.Results{}
	seen := map[string]bool{}
	for _, raw := range flickrModelEntries(export.Main) {
		var model flickrModel
		if err := json.Unmarshal(raw, &model); err != nil {
			// Not a photo list: the per-photo references and the Getty strip
			// live in the same map.
			continue
		}
		for _, photo := range model.Data.Photos.Data.Photos {
			id := engine.CleanSpace(photo.Data.ID)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true

			link := flickrPhotoURL(base, photo.Data.PathAlias, id)
			if link == "" {
				continue
			}
			title := engine.CleanSpace(photo.Data.Title)
			username := engine.CleanSpace(photo.Data.Username)
			if title == "" {
				// Untitled uploads are common; the account is the only label
				// the model gives us.
				if username == "" {
					continue
				}
				title = "Photo by " + username
			}

			res := models.Result{
				URL:          link,
				Title:        title,
				Content:      flickrContent(username, photo),
				ThumbnailSrc: flickrSize(photo, "n", "s", "m"),
				ImgSrc:       flickrSize(photo, "z", "c", "m", "n"),
				Metadata:     flickrMetadata(username, photo),
			}
			out.Add(f.Info().Name, res)
		}
	}

	return out, nil
}

// flickrModelEntries returns the models of the export in a deterministic order,
// with the photo grid first: the grid is the model the search page registers its
// results under, and the others are only read in case the name changes.
func flickrModelEntries(main map[string][]json.RawMessage) []json.RawMessage {
	names := make([]string, 0, len(main))
	for name := range main {
		if name != flickrModelKey {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if _, ok := main[flickrModelKey]; ok {
		names = append([]string{flickrModelKey}, names...)
	}

	out := make([]json.RawMessage, 0, len(names))
	for _, name := range names {
		out = append(out, main[name]...)
	}
	return out
}

// flickrModelObject cuts the `modelExport: {...}` literal out of the page. The
// literal is JavaScript, so the end is found by counting braces outside of
// strings rather than by searching for the next "};".
func flickrModelObject(body []byte) []byte {
	start := bytes.Index(body, []byte(flickrModelMarker))
	if start < 0 {
		return nil
	}
	open := bytes.IndexByte(body[start:], '{')
	if open < 0 {
		return nil
	}
	open += start

	depth := 0
	inString := false
	escaped := false
	for i := open; i < len(body); i++ {
		c := body[i]
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return body[open : i+1]
			}
		}
	}
	return nil
}

// flickrPhotoURL renders the photo page. The canonical form is
// /photos/<path alias>/<id>; without an alias the id-only resolver is used,
// because a wrong alias 404s while photo.gne always redirects.
func flickrPhotoURL(base, alias, id string) string {
	alias = strings.TrimSpace(alias)
	if alias != "" {
		return base + "/photos/" + url.PathEscape(alias) + "/" + url.PathEscape(id)
	}
	return base + "/photo.gne?id=" + url.QueryEscape(id)
}

// flickrSize returns the first available size from the preference list, with
// the protocol-relative static host resolved to https.
func flickrSize(photo flickrPhoto, preference ...string) string {
	for _, key := range preference {
		size, ok := photo.Data.Sizes.Data[key]
		if !ok {
			continue
		}
		if link := flickrAbsolute(size.Data.DisplayURL); link != "" {
			return link
		}
	}
	return ""
}

// flickrAbsolute resolves the //live.staticflickr.com/... form the model uses.
func flickrAbsolute(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "//") {
		return "https:" + raw
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw
	}
	return ""
}

// flickrContent renders "username · 453 faves · 70 comments" for the line under
// a hit.
func flickrContent(username string, photo flickrPhoto) string {
	parts := make([]string, 0, 3)
	if username != "" {
		parts = append(parts, username)
	}
	if photo.Data.FaveCount > 0 {
		parts = append(parts, strconv.Itoa(photo.Data.FaveCount)+" faves")
	}
	if photo.Data.CommentCount > 0 {
		parts = append(parts, strconv.Itoa(photo.Data.CommentCount)+" comments")
	}
	if len(parts) == 0 {
		return "Flickr photo"
	}
	return flickrClip(strings.Join(parts, " · "), flickrSnippetChars)
}

// flickrMetadata keeps the structured fields the UI can show later.
func flickrMetadata(username string, photo flickrPhoto) map[string]string {
	meta := map[string]string{}
	if username != "" {
		meta["owner"] = username
	}
	if photo.Data.FaveCount > 0 {
		meta["faves"] = strconv.Itoa(photo.Data.FaveCount)
	}
	if photo.Data.CommentCount > 0 {
		meta["comments"] = strconv.Itoa(photo.Data.CommentCount)
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// flickrClip trims s to at most max runes, marking the cut with an ellipsis.
// The ellipsis is counted, so the result never exceeds max.
func flickrClip(s string, max int) string {
	s = strings.TrimSpace(s)
	if s == "" || max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
