package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// itunes searches the Apple iTunes Store catalogue through its public search
// API. The endpoint needs no key, answers JSON and returns artwork, a preview
// audio URL and the release date alongside every track, which is what the
// music tab shows.
type itunes struct{ *engine.Base }

const (
	// itunesEndpoint is the catalogue search API.
	itunesEndpoint = "https://itunes.apple.com/search"
	// itunesPageSize is the number of hits requested per page.
	itunesPageSize = 25
)

func init() {
	engine.Register("itunes", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newItunesEngine(cfg), nil
	})
}

// newItunesEngine builds the engine with its default metadata; the test calls
// it directly so it asserts against the same Info the registry sees.
func newItunesEngine(cfg config.EngineConfig) *itunes {
	return &itunes{Base: engine.NewBase(cfg, engine.Info{
		Name:       "itunes",
		Key:        "itunes",
		Shortcut:   "it",
		Categories: engine.JoinCategories("music"),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

// itunesAPI is the subset of the search response the engine reads.
type itunesAPI struct {
	Results []itunesTrack `json:"results"`
}

// itunesTrack is one catalogue entry: a song, an album or an artist.
type itunesTrack struct {
	ArtistName     string `json:"artistName"`
	CollectionName string `json:"collectionName"`
	TrackName      string `json:"trackName"`
	TrackViewURL   string `json:"trackViewUrl"`
	CollectionURL  string `json:"collectionViewUrl"`
	ArtistViewURL  string `json:"artistViewUrl"`
	ArtworkURL100  string `json:"artworkUrl100"`
	PreviewURL     string `json:"previewUrl"`
	ReleaseDate    string `json:"releaseDate"`
	TrackTimeMS    int    `json:"trackTimeMillis"`
	Genre          string `json:"primaryGenreName"`
}

func (i *itunes) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := 1
	if i.Info().Paging && q.PageNo > 1 {
		page = q.PageNo
	}

	args := url.Values{}
	args.Set("term", q.Query)
	args.Set("limit", fmt.Sprint(itunesPageSize))
	args.Set("offset", fmt.Sprint((page-1)*itunesPageSize))
	args.Set("media", "music")

	req := netx.NewRequest(http.MethodGet, itunesEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (i *itunes) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api itunesAPI
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("itunes: parse error: %w", err)
	}
	out := &engine.Results{}

	for _, track := range api.Results {
		// Albums and artists come back without a trackViewUrl or a trackName.
		link := engine.FirstNonEmpty(track.TrackViewURL, track.CollectionURL, track.ArtistViewURL)
		title := engine.FirstNonEmpty(
			engine.CleanSpace(track.TrackName),
			engine.CleanSpace(track.CollectionName),
			engine.CleanSpace(track.ArtistName),
		)
		if link == "" || title == "" {
			continue
		}

		artwork := engine.CleanSpace(track.ArtworkURL100)
		res := models.Result{
			URL:          engine.UnwrapSearchURL(link),
			Title:        title,
			Content:      itunesContent(track),
			ThumbnailSrc: artwork,
			ImgSrc:       itunesArtwork(artwork, "600x600bb"),
			AudioSrc:     engine.CleanSpace(track.PreviewURL),
			Metadata:     itunesMetadata(track),
		}
		if published := engine.ParseDate(track.ReleaseDate); published != nil {
			res.PublishedDate = published
		}
		out.Add(i.Info().Name, res)
	}

	return out, nil
}

// itunesArtwork rewrites the 100x100 artwork URL the API returns into a larger
// size; Apple serves every variant from the same path.
func itunesArtwork(raw, size string) string {
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "100x100bb") {
		return strings.Replace(raw, "100x100bb", size, 1)
	}
	return raw
}

// itunesContent renders "artist · album · genre · 2013 · 6:09".
func itunesContent(track itunesTrack) string {
	parts := make([]string, 0, 5)
	if v := engine.CleanSpace(track.ArtistName); v != "" {
		parts = append(parts, v)
	}
	if v := engine.CleanSpace(track.CollectionName); v != "" && v != engine.CleanSpace(track.TrackName) {
		parts = append(parts, v)
	}
	if v := engine.CleanSpace(track.Genre); v != "" {
		parts = append(parts, v)
	}
	if v := itunesYear(track.ReleaseDate); v != "" {
		parts = append(parts, v)
	}
	if track.TrackTimeMS > 0 {
		d := time.Duration(track.TrackTimeMS) * time.Millisecond
		parts = append(parts, fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60))
	}
	return strings.Join(parts, " · ")
}

// itunesYear extracts the four digit release year.
func itunesYear(value string) string {
	value = engine.CleanSpace(value)
	if len(value) < 4 {
		return ""
	}
	year := value[:4]
	for _, r := range year {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return year
}

// itunesMetadata keeps the structured fields the UI can show later.
func itunesMetadata(track itunesTrack) map[string]string {
	meta := map[string]string{}
	if v := engine.CleanSpace(track.ArtistName); v != "" {
		meta["artist"] = v
	}
	if v := engine.CleanSpace(track.CollectionName); v != "" {
		meta["album"] = v
	}
	if v := engine.CleanSpace(track.Genre); v != "" {
		meta["genre"] = v
	}
	if track.TrackTimeMS > 0 {
		d := time.Duration(track.TrackTimeMS) * time.Millisecond
		meta["length"] = fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60)
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}
