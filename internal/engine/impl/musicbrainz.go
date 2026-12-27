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

// musicbrainz searches recordings in MusicBrainz, the open music encyclopaedia
// behind most cover-art and metadata lookups. The web service answers JSON in
// one key-free request:
//
//	GET /ws/2/recording/?query=bohemian+rhapsody&fmt=json&limit=20
//	{"created": "...", "count": 22243, "offset": 0, "recordings": [
//	   {"id": "1eecaecb-...", "score": 100, "title": "Bohemian Rhapsody",
//	    "length": 333000, "artist-credit": [{"name": "Queen", "joinphrase": ""}],
//	    "first-release-date": "1975-10-31",
//	    "releases": [{"title": "A Night at the Opera", "date": "1975-10-31",
//	                  "status": "Official",
//	                  "release-group": {"primary-type": "Album"}}]}]}
//
// Two properties of that payload shape the parser: nearly every field is
// optional (length, releases and first-release-date are missing on some hits,
// joinphrase is "" or ", "), and the artist is a credit list rather than a
// string, so collaborators have to be joined with their own join phrases.
//
// What the ranking means: recording search matches the recording *title*
// first, and every title match gets score 100. A search for an artist name
// therefore surfaces recordings that carry that name — covers, tributes,
// karaoke and mash-ups — before the artist's own work. That is the endpoint,
// not a parser failure, and it is why the engine carries half weight: it is
// worth asking, since an exact song title resolves cleanly, but it should not
// outrank a catalogue that knows the track.
//
// MusicBrainz asks clients for at most one request per second and for a
// User-Agent that names the application; both are honoured here (descriptive
// User-Agent, five pages at most, ten second budget for a service that is
// regularly "busy" and answers 503 while it catches up).
type musicbrainz struct{ *engine.Base }

const (
	// musicbrainzSearchURL is the recording search endpoint. The trailing
	// slash is what the site itself uses.
	musicbrainzSearchURL = "https://musicbrainz.org/ws/2/recording/"
	// musicbrainzRecordingURL renders a recording page from its MBID, which is
	// the only link the answer carries.
	musicbrainzRecordingURL = "https://musicbrainz.org/recording/"
	// musicbrainzPerPage is the page size: 20 hits, the same as the other music
	// engines.
	musicbrainzPerPage = 20
	// musicbrainzMaxPage keeps the fan-out inside the one-request-per-second
	// rule: five pages of a metasearch query are five requests.
	musicbrainzMaxPage = 5
	// musicbrainzSnippetRunes is the display budget, ellipsis included.
	musicbrainzSnippetRunes = 300
	// musicbrainzDefaultUserAgent identifies this client. MusicBrainz rejects
	// anonymous and generic agents, and asks every client to say who it is.
	musicbrainzDefaultUserAgent = "metasucherengine/1.0 (metasearch engine; +https://github.com/metasucherengine/metasucherengine)"
	// musicbrainzTimeout outlives the 4 s default: a busy index answered in
	// 2.7..3.9 s during the live check, and the answer that finally arrived
	// took longer than that.
	musicbrainzTimeout = 10 * time.Second
	// musicbrainzQueryRunes caps the query: the search server truncates long
	// Lucene expressions anyway, and the URL should stay short.
	musicbrainzQueryRunes = 250
)

func init() {
	engine.Register("musicbrainz", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newMusicbrainzEngine(cfg), nil
	})
}

// newMusicbrainzEngine builds the engine with its default metadata; the test
// calls it directly so it asserts against the same Info the registry sees.
func newMusicbrainzEngine(cfg config.EngineConfig) *musicbrainz {
	return &musicbrainz{Base: engine.NewBase(cfg, engine.Info{
		Name:       "musicbrainz",
		Key:        "musicbrainz",
		Shortcut:   "mb",
		Categories: engine.JoinCategories(models.CategoryMusic),
		Paging:     true,
		MaxPage:    musicbrainzMaxPage,
		// Half weight: exact title matches are excellent, but the ranking puts
		// covers and tributes named after the artist above the artist itself.
		Weight:  0.5,
		Timeout: musicbrainzTimeout,
	})}
}

// musicbrainzAnswer is the envelope. count is informational only: paging is
// driven by the requested page number, not by counting hits.
type musicbrainzAnswer struct {
	Count      int                    `json:"count"`
	Recordings []musicbrainzRecording `json:"recordings"`
	// Error carries the service's own refusal ("The MusicBrainz web server is
	// currently busy...") when it is announced inside a 200.
	Error string `json:"error"`
}

// musicbrainzRecording is one hit. The payload carries far more (media, track
// offsets, release events, ISO codes); only what a result row shows is decoded
// so a new field in the answer cannot break the parser.
type musicbrainzRecording struct {
	ID           string               `json:"id"`
	Score        int                  `json:"score"`
	Title        string               `json:"title"`
	Length       int64                `json:"length"`
	FirstRelease string               `json:"first-release-date"`
	ArtistCredit []musicbrainzCredit  `json:"artist-credit"`
	Releases     []musicbrainzRelease `json:"releases"`
}

// musicbrainzCredit is one link of the artist credit chain. Collaborations
// arrive as several entries whose joinphrase (" & ", " feat. ", ", ")
// reconstructs the printed credit.
type musicbrainzCredit struct {
	Name       string `json:"name"`
	JoinPhrase string `json:"joinphrase"`
}

// musicbrainzRelease is the first release a recording appears on.
type musicbrainzRelease struct {
	Title  string `json:"title"`
	Date   string `json:"date"`
	Status string `json:"status"`
	// ReleaseGroup carries the primary type ("Album", "Single", "EP", ...).
	ReleaseGroup struct {
		PrimaryType string `json:"primary-type"`
	} `json:"release-group"`
}

// musicbrainzUserAgent returns the identifying User-Agent MusicBrainz requires.
// The settings entry may override it with a `user_agent` extra.
func musicbrainzUserAgent(cfg config.EngineConfig) string {
	if ua := strings.TrimSpace(cfg.ExtraStr("user_agent", "")); ua != "" {
		return ua
	}
	return musicbrainzDefaultUserAgent
}

func (m *musicbrainz) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := m.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	query := musicbrainzQuery(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("query", query)
	args.Set("fmt", "json")
	args.Set("limit", strconv.Itoa(musicbrainzPerPage))
	// The service pages with an offset, not an index, and defaults to 0, so
	// page one asks for nothing and the URL stays the canonical one.
	if page > 1 {
		args.Set("offset", strconv.Itoa((page-1)*musicbrainzPerPage))
	}

	req := netx.NewRequest(http.MethodGet, musicbrainzSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("User-Agent", musicbrainzUserAgent(m.Config()))
	return req, nil
}

// musicbrainzQuery prepares the text for the Lucene parser behind the endpoint.
// Whitespace is collapsed, the length is capped, and the two characters that
// can unbalance the expression are escaped: an unterminated quote turns the
// whole request into a syntax error, while a stray backslash swallows the
// character after it. Everything else (wildcards, boolean words) is left to
// the user, exactly as the MusicBrainz search page does.
func musicbrainzQuery(raw string) string {
	raw = engine.CleanSpace(raw)
	if raw == "" {
		return ""
	}
	if runes := []rune(raw); len(runes) > musicbrainzQueryRunes {
		raw = strings.TrimSpace(string(runes[:musicbrainzQueryRunes]))
	}

	var b strings.Builder
	b.Grow(len(raw) + 4)
	for _, r := range raw {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

func (m *musicbrainz) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer musicbrainzAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("musicbrainz: parse error: %w", err)
	}
	// A busy or malformed request is announced in the body; pass the reason on
	// instead of returning an empty result list.
	if len(answer.Recordings) == 0 && answer.Error != "" {
		return nil, fmt.Errorf("musicbrainz: %s", answer.Error)
	}

	out := &engine.Results{}
	for _, recording := range answer.Recordings {
		id := engine.CleanSpace(recording.ID)
		title := engine.CleanSpace(recording.Title)
		if id == "" || title == "" {
			continue
		}

		res := models.Result{
			URL:     musicbrainzRecordingURL + url.PathEscape(id),
			Title:   title,
			Content: musicbrainzClip(musicbrainzContent(recording), musicbrainzSnippetRunes),
		}
		if meta := musicbrainzMeta(recording); len(meta) > 0 {
			res.Metadata = meta
		}
		// first-release-date is the date the song first appeared anywhere,
		// which is the useful one for a recording; the release date is only a
		// fallback because a compilation republishes it decades later.
		published := musicbrainzDate(recording.FirstRelease)
		if published == nil && len(recording.Releases) > 0 {
			published = musicbrainzDate(recording.Releases[0].Date)
		}
		if published != nil {
			res.PublishedDate = published
		}
		out.Add(m.Info().Name, res)
	}

	return out, nil
}

// musicbrainzArtist reconstructs the printed credit from the credit list, so
// "Queen & David Bowie" does not collapse to "QueenDavid Bowie". A join phrase
// belongs to the credit it follows — the " & " of "Queen & David Bowie" sits on
// the Queen entry, not on the Bowie one — which is why it is written after the
// name, and the finished string is normalised once to drop the stray spacing.
func musicbrainzArtist(credits []musicbrainzCredit) string {
	var b strings.Builder
	for _, credit := range credits {
		name := engine.CleanSpace(credit.Name)
		if name == "" {
			continue
		}
		b.WriteString(name)
		b.WriteString(credit.JoinPhrase)
	}
	return engine.CleanSpace(b.String())
}

// musicbrainzContent renders "Queen · A Night at the Opera (1975) · Album ·
// 5:33".
func musicbrainzContent(recording musicbrainzRecording) string {
	parts := make([]string, 0, 4)
	if artist := musicbrainzArtist(recording.ArtistCredit); artist != "" {
		parts = append(parts, artist)
	}
	if len(recording.Releases) > 0 {
		release := recording.Releases[0]
		if title := engine.CleanSpace(release.Title); title != "" {
			if year := musicbrainzYear(release.Title, release.Date); year != "" {
				title += " (" + year + ")"
			}
			parts = append(parts, title)
		}
		if kind := engine.CleanSpace(release.ReleaseGroup.PrimaryType); kind != "" {
			parts = append(parts, kind)
		}
	}
	if length := musicbrainzLength(recording.Length); length != "" {
		parts = append(parts, length)
	}
	if len(parts) == 0 {
		return "recording in MusicBrainz"
	}
	return strings.Join(parts, " · ")
}

// musicbrainzDate parses the dates MusicBrainz publishes, which are only as
// precise as the catalogue knows them: "1975-10-31", "1975-10" or just "1975".
// A partial date is anchored at the earliest moment it can mean (1 January, the
// first of the month) so a year-only hit still carries its year into the UI
// instead of losing it.
func musicbrainzDate(value string) *time.Time {
	value = engine.CleanSpace(value)
	if value == "" {
		return nil
	}
	if date := engine.ParseDate(value); date != nil {
		return date
	}
	partial := []string{"2006-01", "2006"}
	for _, layout := range partial {
		if t, err := time.Parse(layout, value); err == nil {
			utc := t.UTC()
			return &utc
		}
	}
	return nil
}

// musicbrainzYear returns the four digit year of a release date.
func musicbrainzYear(title, date string) string {
	date = engine.CleanSpace(date)
	if len(date) < 4 {
		return ""
	}
	year := date[:4]
	if _, err := strconv.Atoi(year); err != nil {
		return ""
	}
	return year
}

// musicbrainzLength renders the millisecond length as m:ss. The field is
// optional, so 0 means "the catalogue does not know" rather than "empty track".
func musicbrainzLength(ms int64) string {
	if ms <= 0 {
		return ""
	}
	seconds := ms / 1000
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

// musicbrainzMeta keeps the fields the snippet abbreviates.
func musicbrainzMeta(recording musicbrainzRecording) map[string]string {
	meta := map[string]string{}
	if artist := musicbrainzArtist(recording.ArtistCredit); artist != "" {
		meta["artist"] = artist
	}
	if len(recording.Releases) > 0 {
		if title := engine.CleanSpace(recording.Releases[0].Title); title != "" {
			meta["album"] = title
		}
		if kind := engine.CleanSpace(recording.Releases[0].ReleaseGroup.PrimaryType); kind != "" {
			meta["type"] = kind
		}
	}
	if length := musicbrainzLength(recording.Length); length != "" {
		meta["length"] = length
	}
	if recording.Score > 0 {
		meta["score"] = strconv.Itoa(recording.Score)
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// musicbrainzClip truncates s to at most max runes, marking the cut.
func musicbrainzClip(s string, max int) string {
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
