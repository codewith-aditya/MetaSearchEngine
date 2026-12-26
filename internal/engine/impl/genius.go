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

// genius searches Genius, the song catalogue behind the lyrics site: titles,
// credited artists, release dates and the song artwork, one JSON answer, no key.
// It fills the music category with the one thing the streaming engines cannot
// give — the canonical song page for a track rather than a stream of it.
//
// The endpoint is the one the site's own search box calls:
//
//	{"response":{"sections":[
//	  {"type":"song","hits":[{"type":"song","result":{
//	    "_type":"song","title":"Avril 14th",
//	    "url":"https://genius.com/Aphex-twin-avril-14th-lyrics",
//	    "artist_names":"Aphex Twin",
//	    "song_art_image_thumbnail_url":"https://images.genius.com/....300x300x1.png",
//	    "song_art_image_url":"https://images.genius.com/....1000x1000x1.png",
//	    "release_date_for_display":"October 22, 2001",
//	    "release_date_components":{"year":2001,"month":10,"day":22}}}]},
//	  {"type":"album",...},{"type":"artist",...}]}}
//
// Only the song section is read: albums and artists are a directory, and the
// lyric section carries markup rather than a snippet. Paging is not offered —
// the endpoint takes `per_page` up to five and has no page parameter, so page 1
// is the whole answer.
type genius struct{ *engine.Base }

const (
	// geniusEndpoint is the site's own multi-search API.
	geniusEndpoint = "https://genius.com/api/search/multi"
	// geniusPerPage is the number of hits per section; 5 is the maximum the
	// endpoint accepts (10 comes back as HTTP 422).
	geniusPerPage = 5
	// geniusSnippetChars is the display budget, ellipsis included.
	geniusSnippetChars = 300
)

func init() {
	engine.Register("genius", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newGeniusEngine(cfg), nil
	})
}

// newGeniusEngine builds the engine with its default metadata; the test calls it
// directly so it asserts the same Info the registry serves.
func newGeniusEngine(cfg config.EngineConfig) *genius {
	return &genius{Base: engine.NewBase(cfg, engine.Info{
		Name:       "genius",
		Key:        "genius",
		Shortcut:   "gen",
		Categories: engine.JoinCategories(models.CategoryMusic),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

// geniusAnswer is the envelope of a search answer.
type geniusAnswer struct {
	Response struct {
		Sections []geniusSection `json:"sections"`
	} `json:"response"`
}

// geniusSection is one block of the answer. The API returns the same envelope
// for songs, albums, artists, lyrics, videos, articles and users, so the type
// decides whether a section is read at all.
type geniusSection struct {
	Type string      `json:"type"`
	Hits []geniusHit `json:"hits"`
}

// geniusHit is one entry of a section.
type geniusHit struct {
	Type   string      `json:"type"`
	Result geniusEntry `json:"result"`
}

// geniusEntry is one song. The API returns much more (stats, annotations,
// relationships, verified flags); decoding only what the result shows keeps the
// parser readable when new fields appear.
type geniusEntry struct {
	Type                     string `json:"_type"`
	Title                    string `json:"title"`
	TitleWithFeatured        string `json:"title_with_featured"`
	URL                      string `json:"url"`
	ArtistNames              string `json:"artist_names"`
	SongArtImageThumbnailURL string `json:"song_art_image_thumbnail_url"`
	SongArtImageURL          string `json:"song_art_image_url"`
	ReleaseDateForDisplay    string `json:"release_date_for_display"`
	ReleaseDateComponents    struct {
		Year  int `json:"year"`
		Month int `json:"month"`
		Day   int `json:"day"`
	} `json:"release_date_components"`
	PrimaryArtist struct {
		Name string `json:"name"`
	} `json:"primary_artist"`
}

func (g *genius) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("per_page", strconv.Itoa(geniusPerPage))

	req := netx.NewRequest(http.MethodGet, geniusEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (g *genius) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api geniusAnswer
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("genius: parse error: %w", err)
	}
	out := &engine.Results{}
	seen := map[string]bool{}

	for _, section := range api.Response.Sections {
		if section.Type != "song" {
			continue
		}
		for _, hit := range section.Hits {
			entry := hit.Result
			if entry.Type != "" && entry.Type != "song" {
				continue
			}
			link := geniusLink(entry.URL)
			if link == "" || seen[link] {
				continue
			}
			seen[link] = true

			title := engine.CleanSpace(engine.FirstNonEmpty(entry.Title, entry.TitleWithFeatured))
			if title == "" {
				continue
			}
			artist := geniusArtist(entry)

			res := models.Result{
				URL:           link,
				Title:         title,
				Content:       geniusContent(artist, entry),
				ThumbnailSrc:  geniusImage(entry.SongArtImageThumbnailURL),
				ImgSrc:        geniusImage(engine.FirstNonEmpty(entry.SongArtImageURL, entry.SongArtImageThumbnailURL)),
				PublishedDate: geniusDate(entry),
				Metadata:      geniusMetadata(artist, entry),
			}
			out.Add(g.Info().Name, res)
		}
	}

	return out, nil
}

// geniusLink keeps the absolute song page the API hands out.
func geniusLink(raw string) string {
	raw = engine.CleanSpace(raw)
	if !strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "http://") {
		return ""
	}
	return raw
}

// geniusImage keeps the absolute artwork URL.
func geniusImage(raw string) string {
	raw = engine.CleanSpace(raw)
	if !strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "http://") {
		return ""
	}
	return raw
}

// geniusArtist prefers the credited artist list ("Aphex Twin, Featured") and
// falls back to the primary artist object.
func geniusArtist(entry geniusEntry) string {
	if names := engine.CleanSpace(entry.ArtistNames); names != "" {
		return names
	}
	return engine.CleanSpace(entry.PrimaryArtist.Name)
}

// geniusContent renders "Aphex Twin · October 22, 2001" for the line under a
// hit, falling back to a constant so a snippet is never empty.
func geniusContent(artist string, entry geniusEntry) string {
	parts := make([]string, 0, 2)
	if artist != "" {
		parts = append(parts, artist)
	}
	if release := engine.CleanSpace(entry.ReleaseDateForDisplay); release != "" {
		parts = append(parts, release)
	}
	if len(parts) == 0 {
		return "Genius song"
	}
	return geniusClip(strings.Join(parts, " · "), geniusSnippetChars)
}

// geniusMetadata keeps the structured fields the UI can show later.
func geniusMetadata(artist string, entry geniusEntry) map[string]string {
	meta := map[string]string{}
	if artist != "" {
		meta["artist"] = artist
	}
	if date := geniusDate(entry); date != nil {
		meta["released"] = date.Format("2006-01-02")
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// geniusDate reads release_date_components, which is the machine readable half
// of the pair; the display string is the fallback when the components are
// partial.
func geniusDate(entry geniusEntry) *time.Time {
	parts := entry.ReleaseDateComponents
	if parts.Year > 0 && parts.Month > 0 && parts.Day > 0 {
		date := time.Date(parts.Year, time.Month(parts.Month), parts.Day, 0, 0, 0, 0, time.UTC)
		return &date
	}
	return engine.ParseDate(entry.ReleaseDateForDisplay)
}

// geniusClip trims s to at most max runes, marking the cut with an ellipsis.
// The ellipsis is counted, so the result never exceeds max.
func geniusClip(s string, max int) string {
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
