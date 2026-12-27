package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// audius searches Audius, the decentralised streaming platform. Its discovery
// node serves a key-free track search in one request:
//
//	GET /v1/tracks/search?query=daft+punk&limit=20
//	{"data": [{"id": "bVrd2zW", "title": "…", "permalink": "/user/slug",
//	           "user": {"name": "…"}, "genre": "Dubstep", "mood": "Energizing",
//	           "duration": 332, "play_count": 7833, "favorite_count": 158,
//	           "release_date": "2025-06-06T21:38:07Z", "is_streamable": true,
//	           "tags": "edm,dubstep", "artwork": {"150x150": "https://…"}}]}
//
// The payload is a firehose (a single hit carries ~80 fields, 20 hits weigh
// ~130 kB), so only what a result row shows is decoded and `artwork` is modelled
// as a struct rather than a map: it mixes strings with a `mirrors` array, and a
// map[string]string would fail on the array.
//
// What to expect from the ranking: Audius is a community catalogue, so a
// search for a famous act returns remixes, edits and mash-ups by its users
// before any original — the fixture for "daft punk" is exactly that. Results
// are still on topic (every hit names the artist), which is why the engine
// keeps full weight.
type audius struct{ *engine.Base }

const (
	// audiusSearchURL is the track search of the discovery provider.
	audiusSearchURL = "https://discoveryprovider.audius.co/v1/tracks/search"
	// audiusTrackURL renders a track page: permalinks are host-relative.
	audiusTrackURL = "https://audius.co"
	// audiusPerPage is the page size.
	audiusPerPage = 20
	// audiusMaxPage bounds the fan-out; every page is a 130 kB download.
	audiusMaxPage = 5
	// audiusSnippetRunes is the display budget, ellipsis included.
	audiusSnippetRunes = 300
	// audiusTimeout outlives the 4 s default: the search answered in 2.2 s
	// during the live check and ships ~130 kB per page.
	audiusTimeout = 8 * time.Second
)

func init() {
	engine.Register("audius", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newAudiusEngine(cfg), nil
	})
}

// newAudiusEngine builds the engine with its default metadata; the test calls
// it directly so it asserts against the same Info the registry sees.
func newAudiusEngine(cfg config.EngineConfig) *audius {
	return &audius{Base: engine.NewBase(cfg, engine.Info{
		Name:       "audius",
		Key:        "audius",
		Shortcut:   "aud",
		Categories: engine.JoinCategories(models.CategoryMusic),
		Paging:     true,
		MaxPage:    audiusMaxPage,
		Weight:     1.0,
		Timeout:    audiusTimeout,
	})}
}

// audiusAnswer is the envelope. The API also returns a top-level "latest_..."
// hint and per-user data; neither is used here.
type audiusAnswer struct {
	Data []audiusTrack `json:"data"`
}

// audiusTrack is one hit.
type audiusTrack struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Permalink     string `json:"permalink"`
	Genre         string `json:"genre"`
	Mood          string `json:"mood"`
	Duration      int    `json:"duration"`
	PlayCount     int    `json:"play_count"`
	FavoriteCount int    `json:"favorite_count"`
	RepostCount   int    `json:"repost_count"`
	ReleaseDate   string `json:"release_date"`
	IsStreamable  bool   `json:"is_streamable"`
	IsDelete      bool   `json:"is_delete"`
	Tags          string `json:"tags"`
	User          struct {
		Name   string `json:"name"`
		Handle string `json:"handle"`
	} `json:"user"`
	// Artwork keys are sizes ("150x150", "480x480", "1000x1000") plus a
	// "mirrors" list, which is why this is a struct and not a map.
	Artwork struct {
		Small string `json:"150x150"`
		Large string `json:"480x480"`
	} `json:"artwork"`
}

func (a *audius) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := a.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("query", query)
	args.Set("limit", strconv.Itoa(audiusPerPage))
	// The search pages with an offset and defaults to 0, so page one asks for
	// nothing extra.
	if page > 1 {
		args.Set("offset", strconv.Itoa((page-1)*audiusPerPage))
	}

	req := netx.NewRequest(http.MethodGet, audiusSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (a *audius) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer audiusAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("audius: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, track := range answer.Data {
		title := engine.CleanSpace(track.Title)
		permalink := engine.CleanSpace(track.Permalink)
		// A deleted or unlisted upload keeps its row in the index but cannot be
		// played; linking to it would be a dead end.
		if title == "" || permalink == "" || track.IsDelete {
			continue
		}

		res := models.Result{
			URL:     audiusTrackURL + "/" + strings.TrimPrefix(permalink, "/"),
			Title:   title,
			Content: audiusClip(audiusContent(track), audiusSnippetRunes),
		}
		if image := engine.CleanSpace(track.Artwork.Small); strings.HasPrefix(image, "http") {
			res.ThumbnailSrc = image
		}
		if published := engine.ParseDate(track.ReleaseDate); published != nil {
			res.PublishedDate = published
		}
		if meta := audiusMeta(track); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(a.Info().Name, res)
	}

	return out, nil
}

// audiusContent renders "Sury Have Dubz · Dubstep · 5:32 · 7833 plays".
func audiusContent(track audiusTrack) string {
	parts := make([]string, 0, 4)
	if artist := engine.CleanSpace(engine.FirstNonEmpty(track.User.Name, track.User.Handle)); artist != "" {
		parts = append(parts, artist)
	}
	if genre := engine.CleanSpace(track.Genre); genre != "" {
		parts = append(parts, genre)
	}
	if length := audiusLength(track.Duration); length != "" {
		parts = append(parts, length)
	}
	if track.PlayCount > 0 {
		parts = append(parts, strconv.Itoa(track.PlayCount)+" plays")
	}
	if len(parts) == 0 {
		return "track on Audius"
	}
	return strings.Join(parts, " · ")
}

// audiusLength renders the second duration as m:ss; 0 means the upload did not
// declare one.
func audiusLength(seconds int) string {
	if seconds <= 0 {
		return ""
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

// audiusMeta keeps the fields the snippet abbreviates.
func audiusMeta(track audiusTrack) map[string]string {
	meta := map[string]string{}
	if artist := engine.CleanSpace(engine.FirstNonEmpty(track.User.Name, track.User.Handle)); artist != "" {
		meta["artist"] = artist
	}
	if genre := engine.CleanSpace(track.Genre); genre != "" {
		meta["genre"] = genre
	}
	if mood := engine.CleanSpace(track.Mood); mood != "" {
		meta["mood"] = mood
	}
	if length := audiusLength(track.Duration); length != "" {
		meta["length"] = length
	}
	if track.PlayCount > 0 {
		meta["plays"] = strconv.Itoa(track.PlayCount)
	}
	if track.FavoriteCount > 0 {
		meta["favorites"] = strconv.Itoa(track.FavoriteCount)
	}
	if !track.IsStreamable {
		meta["streamable"] = "false"
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// audiusClip truncates s to at most max runes, marking the cut.
func audiusClip(s string, max int) string {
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
