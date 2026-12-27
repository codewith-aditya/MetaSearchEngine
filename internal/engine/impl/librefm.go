package impl

import (
	"bytes"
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

// librefm searches artist pages on Libre.fm, the free-software scrobbling site
// that speaks the last.fm API. One key-free request answers JSON:
//
//	GET /2.0/?method=artist.search&artist=beethoven&format=json&limit=20
//	{"results": {"artistmatches": {"artist": [
//	   {"name": "Ludwig van Beethoven", "mbid": "",
//	    "url": "https://libre.fm/artist/Ludwig+van+Beethoven/",
//	    "streamable": "0", "image": [{"#text": "", "size": "small"}]}]},
//	  "@attr": {"for": "beethoven"}}}
//
// The endpoint is narrower than its last.fm counterpart and that shapes this
// engine: `track.search`, `album.search` and every track entity method answer
// HTTP 200 with {"error": 3, "message": "Invalid Method - No method with this
// name in this package"}, so there are no songs to return — only artists. The
// HTML site is behind a Cloudflare challenge (HTTP 403), so the API is the only
// door. Artist pages are still a useful answer next to a track catalogue, but
// they carry no title, album or duration, which is why the engine is one of the
// last to be asked.
//
// Two quirks of the payload: `artistmatches` is "" (an empty string, not an
// object) when nothing matched, and the same artist appears several times in
// different capitalisation ("Nine Inch Nails", "nine inch nails", "NINE INCH
// NAILS") because Libre.fm keys artists by exact name. Both are handled here,
// the second by folding case-insensitive duplicates into one result.
type librefm struct{ *engine.Base }

const (
	// librefmAPIURL is the last.fm-compatible API root.
	librefmAPIURL = "https://libre.fm/2.0/"
	// librefmPerPage is the page size. The API caps the answer itself
	// (a five-hit answer for "nine inch nails" is all it has), so the value is
	// a request, not a guarantee.
	librefmPerPage = 20
	// librefmSnippetRunes is the display budget, ellipsis included.
	librefmSnippetRunes = 300
	// librefmTimeout outlives the 4 s default: the API answered in ~2 s during
	// the live check and rate limits bursts with a 429.
	librefmTimeout = 10 * time.Second
)

func init() {
	engine.Register("librefm", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newLibrefmEngine(cfg), nil
	})
}

// newLibrefmEngine builds the engine with its default metadata; the test calls
// it directly so it asserts against the same Info the registry sees.
func newLibrefmEngine(cfg config.EngineConfig) *librefm {
	return &librefm{Base: engine.NewBase(cfg, engine.Info{
		Name:       "librefm",
		Key:        "librefm",
		Shortcut:   "lfm",
		Categories: engine.JoinCategories(models.CategoryMusic),
		// The API ignores `page`: page 2 repeats page 1, so paging is off.
		Paging:  false,
		MaxPage: 1,
		// Below full weight: artist pages, no recordings.
		Weight:  0.6,
		Timeout: librefmTimeout,
	})}
}

// librefmAnswer is the envelope. error/message appear instead of results when
// the API refuses (`error: 3`) or rate limits (`error: 29`), always with
// HTTP 200.
type librefmAnswer struct {
	Results struct {
		ArtistMatches librefmMatches `json:"artistmatches"`
	} `json:"results"`
	Error   int    `json:"error"`
	Message string `json:"message"`
}

// librefmMatches wraps the artist list, which is an object when there are hits
// and an empty string when there are none.
type librefmMatches struct {
	Artists librefmArtists
}

func (m *librefmMatches) UnmarshalJSON(raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	// "" is the API's way of saying "no matches"; anything that is not an
	// object carries no artists.
	if len(trimmed) == 0 || trimmed[0] != '{' {
		m.Artists = nil
		return nil
	}
	var decoded struct {
		Artist librefmArtists `json:"artist"`
	}
	if err := json.Unmarshal(trimmed, &decoded); err != nil {
		return err
	}
	m.Artists = decoded.Artist
	return nil
}

// librefmArtists decodes artist, which is a list for several hits and a bare
// object for exactly one.
type librefmArtists []librefmArtist

func (a *librefmArtists) UnmarshalJSON(raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || (trimmed[0] != '[' && trimmed[0] != '{') {
		*a = nil
		return nil
	}
	if trimmed[0] == '{' {
		var one librefmArtist
		if err := json.Unmarshal(trimmed, &one); err != nil {
			return err
		}
		*a = librefmArtists{one}
		return nil
	}
	var list []librefmArtist
	if err := json.Unmarshal(trimmed, &list); err != nil {
		return err
	}
	*a = librefmArtists(list)
	return nil
}

// librefmArtist is one hit.
type librefmArtist struct {
	Name       string `json:"name"`
	URL        string `json:"url"`
	MBID       string `json:"mbid"`
	Streamable string `json:"streamable"`
	// Image is the last.fm image triple. Libre.fm answers it with empty texts,
	// so it is decoded for completeness rather than used.
	Image []struct {
		Text string `json:"#text"`
		Size string `json:"size"`
	} `json:"image"`
}

func (l *librefm) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("method", "artist.search")
	args.Set("artist", query)
	args.Set("format", "json")
	args.Set("limit", strconv.Itoa(librefmPerPage))

	req := netx.NewRequest(http.MethodGet, librefmAPIURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (l *librefm) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer librefmAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("librefm: parse error: %w", err)
	}
	// The API reports refusals and rate limits inside a 200; pass the reason on
	// instead of pretending the query had no hits.
	if answer.Error != 0 {
		return nil, fmt.Errorf("librefm: %s (code %d)", engine.FirstNonEmpty(answer.Message, "request refused"), answer.Error)
	}

	out := &engine.Results{}
	seen := make(map[string]struct{}, len(answer.Results.ArtistMatches.Artists))
	for _, artist := range answer.Results.ArtistMatches.Artists {
		// Names arrive HTML-escaped ("Health &amp; Nine Inch Nails").
		name := engine.CleanSpace(engine.Unescape(artist.Name))
		link := engine.CleanSpace(artist.URL)
		if name == "" || !strings.HasPrefix(link, "http") {
			continue
		}
		// Libre.fm keys artists by exact name, so one artist shows up several
		// times in different capitalisation; keep the first spelling.
		key := strings.ToLower(name)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		res := models.Result{
			URL:     link,
			Title:   name,
			Content: librefmClip(librefmContent(artist), librefmSnippetRunes),
		}
		if meta := librefmMeta(artist); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(l.Info().Name, res)
	}

	return out, nil
}

// librefmContent renders what the API actually knows about the artist. There is
// no listener count, no track list and no biography in this answer, so the
// snippet names the source and adds the MusicBrainz id when the artist is
// linked.
func librefmContent(artist librefmArtist) string {
	if mbid := engine.CleanSpace(artist.MBID); mbid != "" {
		return "artist page on Libre.fm · MusicBrainz id " + mbid
	}
	return "artist page on Libre.fm"
}

// librefmMeta keeps the identifiers the snippet abbreviates.
func librefmMeta(artist librefmArtist) map[string]string {
	meta := map[string]string{"source": "libre.fm"}
	if mbid := engine.CleanSpace(artist.MBID); mbid != "" {
		meta["mbid"] = mbid
	}
	return meta
}

// librefmClip truncates s to at most max runes, marking the cut.
func librefmClip(s string, max int) string {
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
