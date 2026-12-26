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

// deezer searches the Deezer music catalogue through its public JSON API.
// Every hit carries the track page, the album cover and the duration, so the
// music tab can render an album card without a second request.
//
// Paging is advertised as unsupported: the anonymous search endpoint serves
// depleted pages — an empty data list next to a non-zero total — so a second
// page buys nothing. The index parameter stays wired up in case a settings
// entry turns paging on.
type deezer struct{ *engine.Base }

const (
	// deezerEndpoint is the track search API.
	deezerEndpoint = "https://api.deezer.com/search"
	// deezerPageSize is the number of hits requested per page.
	deezerPageSize = 25
)

func init() {
	engine.Register("deezer", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newDeezerEngine(cfg), nil
	})
}

// newDeezerEngine builds the engine with its default metadata; the test calls
// it directly so it asserts against the same Info the registry sees.
func newDeezerEngine(cfg config.EngineConfig) *deezer {
	return &deezer{Base: engine.NewBase(cfg, engine.Info{
		Name:       "deezer",
		Key:        "deezer",
		Shortcut:   "dz",
		Categories: engine.JoinCategories("music"),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

// deezerAPI is the subset of the search response the engine reads.
type deezerAPI struct {
	Data []struct {
		Title    string `json:"title"`
		Link     string `json:"link"`
		Duration int    `json:"duration"`
		Preview  string `json:"preview"`
		Artist   struct {
			Name string `json:"name"`
		} `json:"artist"`
		Album struct {
			Title       string `json:"title"`
			CoverMedium string `json:"cover_medium"`
			CoverBig    string `json:"cover_big"`
		} `json:"album"`
	} `json:"data"`
	Total int `json:"total"`
	// Error is returned with HTTP 200 for quota and query errors.
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
		Code    int    `json:"code"`
	} `json:"error"`
}

func (d *deezer) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := 1
	if d.Info().Paging && q.PageNo > 1 {
		page = q.PageNo
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("limit", fmt.Sprint(deezerPageSize))
	args.Set("index", fmt.Sprint((page-1)*deezerPageSize))

	req := netx.NewRequest(http.MethodGet, deezerEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (d *deezer) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api deezerAPI
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("deezer: parse error: %w", err)
	}
	if api.Error != nil && api.Error.Message != "" {
		return nil, fmt.Errorf("deezer: %s (code %d)", api.Error.Message, api.Error.Code)
	}
	out := &engine.Results{}

	for _, track := range api.Data {
		title := engine.CleanSpace(track.Title)
		link := deezerURL(track.Link)
		if title == "" || link == "" {
			continue
		}

		cover := deezerURL(track.Album.CoverMedium)
		res := models.Result{
			URL:          link,
			Title:        title,
			Content:      deezerContent(track.Artist.Name, track.Album.Title, track.Duration),
			ThumbnailSrc: cover,
			ImgSrc:       engine.FirstNonEmpty(deezerURL(track.Album.CoverBig), cover),
			AudioSrc:     deezerURL(track.Preview),
			Metadata:     deezerMetadata(track.Artist.Name, track.Album.Title, track.Duration),
		}
		out.Add(d.Info().Name, res)
	}

	return out, nil
}

// deezerURL normalises an absolute URL and drops anything unusable.
func deezerURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return ""
	}
	return engine.UnwrapSearchURL(raw)
}

// deezerContent renders "artist · album · 5:29".
func deezerContent(artist, album string, duration int) string {
	parts := make([]string, 0, 3)
	if v := engine.CleanSpace(artist); v != "" {
		parts = append(parts, v)
	}
	if v := engine.CleanSpace(album); v != "" {
		parts = append(parts, v)
	}
	if duration > 0 {
		parts = append(parts, fmt.Sprintf("%d:%02d", duration/60, duration%60))
	}
	return strings.Join(parts, " · ")
}

// deezerMetadata keeps the structured fields the UI can show later.
func deezerMetadata(artist, album string, duration int) map[string]string {
	meta := map[string]string{}
	if v := engine.CleanSpace(artist); v != "" {
		meta["artist"] = v
	}
	if v := engine.CleanSpace(album); v != "" {
		meta["album"] = v
	}
	if duration > 0 {
		meta["length"] = fmt.Sprintf("%d:%02d", duration/60, duration%60)
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}
