package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// yandexImages searches Yandex Images. The result grid is a React app, but the
// server renders its whole state into `data-state` attributes: the search
// payload is one HTML-escaped JSON blob holding
//
//	initialState.serpList.items = {keys: [<entity id>…], entities: {<id>: {…}}}
//
// and every entity carries `origUrl` (the full image), `image` (the thumbnail,
// protocol relative), `alt`, `origWidth`/`origHeight` and a `snippet` with the
// page the image was found on (`url`, `domain`, `title`) (verified 2026-12-27).
// The parser therefore reads the embedded JSON instead of the div grid the old
// `serp-item` markup used, and picks whichever data-state blob actually holds a
// serpList — the page ships several.
//
// The result URL is the source page, not Yandex's own /images/search viewer, so
// a click lands where the picture lives.
//
// Paging is off: `?p=1` answers 302 to /showcaptcha (verified 2026-12-27), so
// the engine stays on the first page of 30 images.
type yandexImages struct{ *engine.Base }

const (
	// yandexImagesSearchURL is the image search route.
	yandexImagesSearchURL = "https://yandex.com/images/search"
	// yandexImagesSiteURL is used to resolve the protocol-relative thumbnail
	// URLs and to build the request.
	yandexImagesSiteURL = "https://yandex.com"
	// yandexImagesSnippetRunes is the display budget, ellipsis included.
	yandexImagesSnippetRunes = 300
	// yandexImagesStateXPath selects every element carrying an embedded state
	// blob; the search payload is whichever one holds a serpList.
	yandexImagesStateXPath = `//*[@data-state]`
)

func init() {
	engine.Register("yandex_images", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newYandexImagesEngine(cfg), nil
	})
}

// newYandexImagesEngine builds the engine with its default metadata.
func newYandexImagesEngine(cfg config.EngineConfig) *yandexImages {
	return &yandexImages{Base: engine.NewBase(cfg, engine.Info{
		Name:       "yandex_images",
		Key:        "yandex_images",
		Shortcut:   "yxi",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

func (y *yandexImages) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	args := url.Values{}
	args.Set("text", q.Query)

	req := netx.NewRequest(http.MethodGet, yandexImagesSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	return req, nil
}

// yandexState is one embedded state blob. Only the path to the image list is
// decoded; the rest of the blob describes the UI.
type yandexState struct {
	InitialState yandexInitialState `json:"initialState"`
}

// yandexInitialState holds the search payload.
type yandexInitialState struct {
	SerpList yandexSerpList `json:"serpList"`
}

// yandexSerpList is the item list, stored as an ordered key list plus a map.
type yandexSerpList struct {
	Items yandexItems `json:"items"`
}

// yandexItems keeps display order in Keys and the records in Entities.
type yandexItems struct {
	Keys     []string               `json:"keys"`
	Entities map[string]yandexImage `json:"entities"`
}

// yandexImage is one image record. `url` is Yandex's own viewer and is not
// used; the source page is in the snippet.
type yandexImage struct {
	ID         string `json:"id"`
	OrigURL    string `json:"origUrl"`
	Image      string `json:"image"`
	Alt        string `json:"alt"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	OrigWidth  int    `json:"origWidth"`
	OrigHeight int    `json:"origHeight"`
	Snippet    struct {
		Title  string `json:"title"`
		Domain string `json:"domain"`
		URL    string `json:"url"`
	} `json:"snippet"`
}

func (y *yandexImages) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("yandex_images: parse error, empty document")
	}

	items, ok := yandexItemsFromNodes(doc)
	if !ok {
		// A captcha or a consent page has no payload; that is an empty page,
		// not a parser failure.
		return &engine.Results{}, nil
	}

	out := &engine.Results{}
	for _, key := range items.Keys {
		image, found := items.Entities[key]
		if !found {
			continue
		}
		pageURL := engine.AbsURL(yandexImagesSiteURL, image.Snippet.URL)
		imgSrc := engine.AbsURL(yandexImagesSiteURL, image.OrigURL)
		title := engine.CleanSpace(engine.FirstNonEmpty(image.Alt, image.Snippet.Title))
		if pageURL == "" || imgSrc == "" || title == "" {
			continue
		}

		out.Add(y.Info().Name, models.Result{
			URL:          pageURL,
			Title:        title,
			Content:      yandexImagesClip(yandexImagesContent(image), yandexImagesSnippetRunes),
			ImgSrc:       imgSrc,
			ThumbnailSrc: engine.AbsURL(yandexImagesSiteURL, image.Image),
			Metadata:     yandexImagesMetaFields(image),
		})
	}

	return out, nil
}

// yandexItemsFromNodes walks the data-state blobs and returns the first one
// that carries the image list.
func yandexItemsFromNodes(doc *html.Node) (yandexItems, bool) {
	for _, node := range engine.Find(doc, yandexImagesStateXPath) {
		raw := engine.Attr(node, "data-state")
		if raw == "" {
			continue
		}
		var state yandexState
		if err := json.Unmarshal([]byte(engine.Unescape(raw)), &state); err != nil {
			continue
		}
		if items := state.InitialState.SerpList.Items; len(items.Keys) > 0 {
			return items, true
		}
	}
	return yandexItems{}, false
}

// yandexImagesContent builds "ru.pinterest.com · 4898x3600".
func yandexImagesContent(image yandexImage) string {
	parts := make([]string, 0, 2)
	if domain := engine.CleanSpace(image.Snippet.Domain); domain != "" {
		parts = append(parts, domain)
	}
	if size := yandexImagesSize(image); size != "" {
		parts = append(parts, size)
	}
	return strings.Join(parts, " · ")
}

// yandexImagesSize renders the original dimensions, falling back to the
// thumbnail's.
func yandexImagesSize(image yandexImage) string {
	width, height := image.OrigWidth, image.OrigHeight
	if width <= 0 || height <= 0 {
		width, height = image.Width, image.Height
	}
	if width <= 0 || height <= 0 {
		return ""
	}
	return strconv.Itoa(width) + "x" + strconv.Itoa(height)
}

// yandexImagesMetaFields exposes the source host and the dimensions.
func yandexImagesMetaFields(image yandexImage) map[string]string {
	meta := map[string]string{}
	if domain := engine.CleanSpace(image.Snippet.Domain); domain != "" {
		meta["domain"] = domain
	}
	if size := yandexImagesSize(image); size != "" {
		meta["resolution"] = size
	}
	if id := engine.CleanSpace(image.ID); id != "" {
		meta["id"] = id
	}
	return meta
}

// yandexImagesClip caps a snippet at max runes, ellipsis included.
func yandexImagesClip(s string, max int) string {
	s = engine.CleanSpace(s)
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
	// The ellipsis counts against the budget, so a snippet never exceeds max runes.
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
