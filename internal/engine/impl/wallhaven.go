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

// wallhaven searches Wallhaven, a wallpaper gallery whose whole catalogue is
// served by one public JSON endpoint: /api/v1/search answers 200 with a `data`
// array of wallpapers plus a `meta` envelope (current_page, last_page,
// per_page, total) for the client side (verified 2026-12-27).
//
// Unlike the HTML image engines there is no scraping here: each record already
// carries the full image (`path`), three thumbnail sizes (`thumbs`) and the
// wallpaper's own page (`url`, https://wallhaven.cc/w/<id>). Records have no
// title at all, so the title is built from the facts the API does give —
// resolution, category, and the word "wallpaper" — while the snippet carries
// format, size and popularity counters.
//
// The API is SFW by default: without a `purity` parameter it only returns
// `sfw` records, which is the behaviour a metasearch engine wants. It accepts
// `page` (1-based, `last_page` is in the envelope), so paging is on.
type wallhaven struct{ *engine.Base }

const (
	// wallhavenSearchURL is the JSON search endpoint.
	wallhavenSearchURL = "https://wallhaven.cc/api/v1/search"
	// wallhavenSiteURL is the site root, used to resolve relative fields and
	// to build the result links.
	wallhavenSiteURL = "https://wallhaven.cc"
	// wallhavenSnippetRunes is the display budget, ellipsis included.
	wallhavenSnippetRunes = 300
	// wallhavenMaxPage caps paging; the API exposes ~118 pages for a common
	// query and nothing below page 10 adds relevance.
	wallhavenMaxPage = 10
)

func init() {
	engine.Register("wallhaven", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newWallhavenEngine(cfg), nil
	})
}

// newWallhavenEngine builds the engine with its default metadata; the test
// calls it through the registry, so it asserts the same Info the server serves.
func newWallhavenEngine(cfg config.EngineConfig) *wallhaven {
	return &wallhaven{Base: engine.NewBase(cfg, engine.Info{
		Name:       "wallhaven",
		Key:        "wallhaven",
		Shortcut:   "wh",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     true,
		MaxPage:    wallhavenMaxPage,
		Weight:     1.0,
	})}
}

// wallhavenSearch is the response envelope.
type wallhavenSearch struct {
	Data []wallhavenWallpaper `json:"data"`
	Meta wallhavenMeta        `json:"meta"`
}

// wallhavenMeta describes the result set, not a result.
type wallhavenMeta struct {
	CurrentPage int    `json:"current_page"`
	LastPage    int    `json:"last_page"`
	PerPage     int    `json:"per_page"`
	Total       int    `json:"total"`
	Query       string `json:"query"`
}

// wallhavenWallpaper is one record. `id` is a short slug, not a number.
type wallhavenWallpaper struct {
	ID         string          `json:"id"`
	URL        string          `json:"url"`
	ShortURL   string          `json:"short_url"`
	Views      int             `json:"views"`
	Favorites  int             `json:"favorites"`
	Source     string          `json:"source"`
	Purity     string          `json:"purity"`
	Category   string          `json:"category"`
	Resolution string          `json:"resolution"`
	FileSize   int64           `json:"file_size"`
	FileType   string          `json:"file_type"`
	Path       string          `json:"path"`
	Thumbs     wallhavenThumbs `json:"thumbs"`
}

// wallhavenThumbs holds the three thumbnail variants the API returns.
type wallhavenThumbs struct {
	Large    string `json:"large"`
	Original string `json:"original"`
	Small    string `json:"small"`
}

func (w *wallhaven) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := w.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, wallhavenSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (w *wallhaven) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var payload wallhavenSearch
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("wallhaven: decode response: %w", err)
	}

	out := &engine.Results{}
	for _, wallpaper := range payload.Data {
		pageURL := engine.AbsURL(wallhavenSiteURL, wallpaper.URL)
		imgSrc := engine.AbsURL(wallhavenSiteURL, wallpaper.Path)
		thumb := engine.FirstNonEmpty(
			engine.AbsURL(wallhavenSiteURL, wallpaper.Thumbs.Large),
			engine.AbsURL(wallhavenSiteURL, wallpaper.Thumbs.Original),
			imgSrc,
		)
		title := engine.CleanSpace(wallhavenTitle(wallpaper))
		if pageURL == "" || imgSrc == "" || title == "" {
			continue
		}

		out.Add(w.Info().Name, models.Result{
			URL:          pageURL,
			Title:        title,
			Content:      wallhavenClip(wallhavenContent(wallpaper), wallhavenSnippetRunes),
			ImgSrc:       imgSrc,
			ThumbnailSrc: thumb,
			Metadata:     wallhavenMetaFields(wallpaper),
		})
	}

	return out, nil
}

// wallhavenTitle builds the title the API does not provide: "1920x1080 anime
// wallpaper". Records without a resolution fall back to the plain word.
func wallhavenTitle(w wallhavenWallpaper) string {
	category := engine.CleanSpace(w.Category)
	resolution := engine.CleanSpace(w.Resolution)
	switch {
	case resolution != "" && category != "":
		return resolution + " " + category + " wallpaper"
	case resolution != "":
		return resolution + " wallpaper"
	case category != "":
		return category + " wallpaper"
	}
	return "wallpaper"
}

// wallhavenContent is the snippet: format, file size and the two counters the
// site shows under every wallpaper.
func wallhavenContent(w wallhavenWallpaper) string {
	parts := make([]string, 0, 5)
	if format := wallhavenFormat(w.FileType); format != "" {
		parts = append(parts, format)
	}
	if size := wallhavenSize(w.FileSize); size != "" {
		parts = append(parts, size)
	}
	if w.Views > 0 {
		parts = append(parts, strconv.Itoa(w.Views)+" views")
	}
	if w.Favorites > 0 {
		parts = append(parts, strconv.Itoa(w.Favorites)+" favorites")
	}
	if purity := engine.CleanSpace(w.Purity); purity != "" {
		parts = append(parts, purity)
	}
	return strings.Join(parts, " · ")
}

// wallhavenFormat turns the MIME type into the bare format name ("JPEG").
func wallhavenFormat(mime string) string {
	mime = engine.CleanSpace(mime)
	if mime == "" {
		return ""
	}
	if i := strings.LastIndex(mime, "/"); i >= 0 {
		mime = mime[i+1:]
	}
	return strings.ToUpper(mime)
}

// wallhavenSize renders the byte count the way the site does, in binary units.
func wallhavenSize(bytes int64) string {
	const mib = 1 << 20
	switch {
	case bytes <= 0:
		return ""
	case bytes >= mib:
		return fmt.Sprintf("%.1f MiB", float64(bytes)/mib)
	default:
		return fmt.Sprintf("%d KiB", bytes/1024)
	}
}

// wallhavenMetaFields carries the numeric/structural facts into the JSON
// payload, where "resolution" and "category" are filterable by the client.
func wallhavenMetaFields(w wallhavenWallpaper) map[string]string {
	meta := map[string]string{}
	for key, value := range map[string]string{
		"id":         engine.CleanSpace(w.ID),
		"resolution": engine.CleanSpace(w.Resolution),
		"category":   engine.CleanSpace(w.Category),
		"purity":     engine.CleanSpace(w.Purity),
		"file_type":  engine.CleanSpace(w.FileType),
		"source":     engine.CleanSpace(w.Source),
	} {
		if value != "" {
			meta[key] = value
		}
	}
	return meta
}

// wallhavenClip caps a snippet at max runes, ellipsis included.
func wallhavenClip(s string, max int) string {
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
