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

// nasa searches NASA's Image and Video Library, the catalogue behind
// images.nasa.gov. Every mission image, illustration and photograph the agency
// publishes is in it, and the API is anonymous: no key, no quota header, one
// request per page.
//
// A hit is one collection.items[] entry. The metadata sits in data[] (a list
// with a single member for image assets) and the files sit in links[]:
//
//	{"collection":{"items":[{"href":"https://images-assets.nasa.gov/image/PIA14417/collection.json",
//	  "data":[{"nasa_id":"PIA14417","title":"Weighing in on the Dumbbell Nebula",
//	   "description":"The Dumbbell nebula ...","date_created":"2011-08-10T21:00:09Z",
//	   "center":"JPL","media_type":"image"}],
//	  "links":[{"href":".../PIA14417~medium.jpg","rel":"alternate","render":"image"},
//	           {"href":".../PIA14417~thumb.jpg","rel":"preview","render":"image"}, ...]}]}}
//
// The links are the derivatives NASA already rendered: ~orig, ~medium, ~small
// and ~thumb. The engine picks medium for the picture and thumb for the
// thumbnail, so the result never points at a 30 MB original.
type nasa struct{ *engine.Base }

const (
	// nasaSearchEndpoint is the anonymous search API.
	nasaSearchEndpoint = "https://images-api.nasa.gov/search"
	// nasaDetailsEndpoint renders the public page of one asset.
	nasaDetailsEndpoint = "https://images.nasa.gov/details/"
	// nasaDefaultMaxPage caps paging: the library re-ranks wildly after a few
	// pages and each answer is large.
	nasaDefaultMaxPage = 5
)

func init() {
	engine.Register("nasa", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newNasaEngine(cfg), nil
	})
}

// newNasaEngine builds the engine with its default metadata; the test calls it
// directly so it asserts the same Info the registry serves.
func newNasaEngine(cfg config.EngineConfig) *nasa {
	return &nasa{Base: engine.NewBase(cfg, engine.Info{
		Name:       "nasa",
		Key:        "nasa",
		Shortcut:   "nasa",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     true,
		MaxPage:    nasaDefaultMaxPage,
		Weight:     1.0,
	})}
}

// nasaSearch is the envelope of an answer. The collection also carries version
// and href; only the items are read.
type nasaSearch struct {
	Collection struct {
		Items []nasaItem `json:"items"`
	} `json:"collection"`
}

// nasaItem is one asset: its metadata, its files and a collection.json href
// that is only interesting for videos.
type nasaItem struct {
	Href  string     `json:"href"`
	Data  []nasaData `json:"data"`
	Links []nasaLink `json:"links"`
}

// nasaData is the metadata block. The API repeats it per file for some
// collections; the first entry is the one that describes the asset.
type nasaData struct {
	NASAID      string `json:"nasa_id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	DateCreated string `json:"date_created"`
	Center      string `json:"center"`
	MediaType   string `json:"media_type"`
}

// nasaLink is one file of the asset, already sized by NASA.
type nasaLink struct {
	Href   string `json:"href"`
	Rel    string `json:"rel"`
	Render string `json:"render"`
}

func (n *nasa) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := n.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	// media_type=image drops the video and audio assets the same index serves.
	args.Set("media_type", "image")
	if page > 1 {
		args.Set("page", strconv.Itoa(page))
	}

	req := netx.NewRequest(http.MethodGet, nasaSearchEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (n *nasa) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api nasaSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("nasa: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, item := range api.Collection.Items {
		if len(item.Data) == 0 {
			continue
		}
		data := item.Data[0]
		// The endpoint is asked for images only; a mixed answer still happens
		// when the query itself names a video.
		if media := engine.CleanSpace(data.MediaType); media != "" && media != "image" {
			continue
		}
		id := engine.CleanSpace(data.NASAID)
		if id == "" {
			continue
		}
		title := engine.Unescape(engine.CleanSpace(data.Title))
		if title == "" {
			title = id
		}

		picture := engine.FirstNonEmpty(
			nasaFile(item.Links, "~medium.jpg"),
			nasaFile(item.Links, "~small.jpg"),
			nasaFile(item.Links, "~orig.jpg"),
			nasaFirstImage(item.Links),
		)
		thumbnail := engine.FirstNonEmpty(nasaFile(item.Links, "~thumb.jpg"), picture)

		res := models.Result{
			URL:          nasaDetailsEndpoint + url.PathEscape(id),
			Title:        title,
			Content:      nasaContent(data),
			ImgSrc:       picture,
			ThumbnailSrc: thumbnail,
			Metadata:     nasaMetadata(data),
		}
		if published := engine.ParseDate(data.DateCreated); published != nil {
			res.PublishedDate = published
		}
		out.Add(n.Info().Name, res)
	}

	return out, nil
}

// nasaFile returns the link whose href ends with want, e.g. "~thumb.jpg".
func nasaFile(links []nasaLink, want string) string {
	for _, link := range links {
		if strings.HasSuffix(strings.TrimSpace(link.Href), want) {
			return nasaAbsoluteURL(link.Href)
		}
	}
	return ""
}

// nasaFirstImage is the fallback when none of the known derivatives exist: the
// first link NASA renders as an image.
func nasaFirstImage(links []nasaLink) string {
	for _, link := range links {
		if link.Render == "image" {
			return nasaAbsoluteURL(link.Href)
		}
	}
	return ""
}

// nasaAbsoluteURL drops anything that is not an absolute http(s) URL.
func nasaAbsoluteURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "http://") {
		return ""
	}
	return raw
}

// nasaContent is the description NASA wrote, clipped to the display budget.
// Assets without a description fall back to the centre that published them and
// the capture date.
func nasaContent(data nasaData) string {
	if text := museumClip(data.Description, museumSnippetRunes); text != "" {
		return text
	}
	parts := make([]string, 0, 2)
	if center := engine.CleanSpace(data.Center); center != "" {
		parts = append(parts, center)
	}
	if date := engine.CleanSpace(data.DateCreated); len(date) >= 10 {
		parts = append(parts, date[:10])
	}
	if len(parts) == 0 {
		return "NASA Image and Video Library"
	}
	return museumClip("NASA · "+strings.Join(parts, " · "), museumSnippetRunes)
}

// nasaMetadata keeps the fields the UI can show next to the hit.
func nasaMetadata(data nasaData) map[string]string {
	meta := map[string]string{}
	if center := engine.CleanSpace(data.Center); center != "" {
		meta["center"] = center
	}
	if id := engine.CleanSpace(data.NASAID); id != "" {
		meta["nasa_id"] = id
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// museumSnippetRunes is the snippet budget the collection engines share,
// ellipsis included.
const museumSnippetRunes = 300

// museumClip collapses whitespace and shortens s to limit runes, appending an
// ellipsis when it has to cut.
func museumClip(s string, limit int) string {
	s = engine.CleanSpace(s)
	if limit <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}
