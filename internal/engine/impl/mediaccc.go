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

// mediaccc searches media.ccc.de, the Chaos Computer Club's conference video
// archive, through its public JSON API: no key, one request, 25 events per
// page. A hit is a recorded talk:
//
//	{"guid": "import-106c6a69092efb9c66", "title": "JSON RPC",
//	 "subtitle": "Cross Site Scripting and Client Side Web Services",
//	 "slug": "23C3-1568-en-json_rpc", "description": "JSON RPC is a ...",
//	 "persons": ["(mesch) Steffen Meschkat"], "tags": ["23c3", "Science"],
//	 "date": "2006-12-28T01:00:00.000+01:00", "length": 3760,
//	 "view_count": 50, "thumb_url": "https://static.media.ccc.de/...jpg",
//	 "frontend_link": "https://media.ccc.de/v/23C3-1568-en-json_rpc",
//	 "conference_title": "23C3: Who can you trust?"}
//
// frontend_link is the page a viewer wants; the slug builds the same URL when
// an import carries no link. The timestamps carry milliseconds and a numeric
// offset, which is why the date parser falls back to RFC3339Nano. The API pages
// with page=1..N and answers a different set of events per page (verified on
// 2026-12-26).
type mediaccc struct{ *engine.Base }

const (
	// mediacccSearchURL is the public event search endpoint.
	mediacccSearchURL = "https://api.media.ccc.de/public/events/search"
	// mediacccBase renders /v/<slug> for events without a frontend_link.
	mediacccBase = "https://media.ccc.de/v/"
	// mediacccSnippet caps the description; the archive writes whole
	// abstracts, which are too long for a result row.
	mediacccSnippet = 240
	// mediacccTimeout outlives the 4 s default: one page of 25 events with
	// their abstracts is ~160 kB (0.95 s during the live check).
	mediacccTimeout = 8 * time.Second
)

func init() {
	engine.Register("mediaccc", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &mediaccc{Base: engine.NewBase(cfg, engine.Info{
			Name:       "mediaccc",
			Key:        "mediaccc",
			Shortcut:   "ccc",
			Categories: engine.JoinCategories("videos"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
			Timeout:    mediacccTimeout,
		})}, nil
	})
}

// mediacccAnswer is the envelope: the API returns {"events": []} and no total,
// so paging is driven by the requested page number.
type mediacccAnswer struct {
	Events []mediacccEvent `json:"events"`
}

// mediacccEvent is one recorded talk. The payload also carries recordings[],
// related[], poster_url, timeline_url and updated_at; only what a result shows
// is decoded.
type mediacccEvent struct {
	GUID            string   `json:"guid"`
	Title           string   `json:"title"`
	Subtitle        string   `json:"subtitle"`
	Slug            string   `json:"slug"`
	Description     string   `json:"description"`
	Persons         []string `json:"persons"`
	Tags            []string `json:"tags"`
	Date            string   `json:"date"`
	Length          int      `json:"length"`
	ViewCount       int      `json:"view_count"`
	ThumbURL        string   `json:"thumb_url"`
	PosterURL       string   `json:"poster_url"`
	FrontendLink    string   `json:"frontend_link"`
	ConferenceTitle string   `json:"conference_title"`
}

func (m *mediaccc) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := m.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, mediacccSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (m *mediaccc) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer mediacccAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("media.ccc.de: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, event := range answer.Events {
		title := engine.CleanSpace(event.Title)
		if title == "" {
			continue
		}
		link := engine.FirstNonEmpty(
			engine.CleanSpace(event.FrontendLink),
			mediacccBase+engine.CleanSpace(event.Slug),
		)
		if !strings.HasPrefix(link, "http") {
			continue
		}

		res := models.Result{
			URL:          engine.UnwrapSearchURL(link),
			Title:        title,
			Content:      mediacccContent(event),
			ThumbnailSrc: engine.CleanSpace(event.ThumbURL),
			ImgSrc:       engine.CleanSpace(engine.FirstNonEmpty(event.PosterURL, event.ThumbURL)),
		}
		if published := mediacccDate(event.Date); published != nil {
			res.PublishedDate = published
		}
		if meta := mediacccMeta(event); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(m.Info().Name, res)
	}

	return out, nil
}

// mediacccContent renders "abstract · speakers · conference · 1:02:40".
func mediacccContent(event mediacccEvent) string {
	parts := make([]string, 0, 4)
	// The abstract is the best snippet; the subtitle is the fallback for the
	// imports that have none.
	if abstract := mediacccClip(event.Description, mediacccSnippet); abstract != "" {
		parts = append(parts, abstract)
	} else if subtitle := engine.CleanSpace(event.Subtitle); subtitle != "" {
		parts = append(parts, subtitle)
	}
	if speakers := mediacccSpeakers(event.Persons, 2); speakers != "" {
		parts = append(parts, speakers)
	}
	if conference := engine.CleanSpace(event.ConferenceTitle); conference != "" {
		parts = append(parts, conference)
	}
	if event.Length > 0 {
		parts = append(parts, mediacccLength(event.Length))
	}
	if len(parts) == 0 {
		return "talk in the media.ccc.de archive"
	}
	return strings.Join(parts, " · ")
}

// mediacccClip collapses the whitespace of a multi-line abstract and cuts it
// at a word boundary, marking the cut with an ellipsis.
func mediacccClip(text string, limit int) string {
	text = engine.CleanSpace(text)
	if limit <= 0 || len([]rune(text)) <= limit {
		return text
	}
	runes := []rune(text)[:limit]
	// Cut on the last space so a word is not split in half.
	if idx := strings.LastIndex(string(runes), " "); idx > 0 {
		runes = []rune(string(runes)[:idx])
	}
	return strings.TrimSpace(string(runes)) + "…"
}

// mediacccSpeakers joins the first limit speakers and marks the rest.
func mediacccSpeakers(persons []string, limit int) string {
	speakers := make([]string, 0, len(persons))
	for _, person := range persons {
		if person = engine.CleanSpace(person); person != "" {
			speakers = append(speakers, person)
		}
	}
	if len(speakers) == 0 {
		return ""
	}
	if limit > 0 && len(speakers) > limit {
		return strings.Join(speakers[:limit], ", ") + " et al."
	}
	return strings.Join(speakers, ", ")
}

// mediacccLength renders the duration the API reports in seconds as h:mm:ss,
// or m:ss below an hour.
func mediacccLength(seconds int) string {
	duration := time.Duration(seconds) * time.Second
	if duration >= time.Hour {
		return fmt.Sprintf("%d:%02d:%02d", int(duration.Hours()), int(duration.Minutes())%60, int(duration.Seconds())%60)
	}
	return fmt.Sprintf("%d:%02d", int(duration.Minutes()), int(duration.Seconds())%60)
}

// mediacccMeta keeps the fields the snippet abbreviates, plus the subtitle and
// the conference, which no other field carries.
func mediacccMeta(event mediacccEvent) map[string]string {
	meta := map[string]string{}
	if subtitle := engine.CleanSpace(event.Subtitle); subtitle != "" {
		meta["subtitle"] = subtitle
	}
	if conference := engine.CleanSpace(event.ConferenceTitle); conference != "" {
		meta["conference"] = conference
	}
	if speakers := mediacccSpeakers(event.Persons, 0); speakers != "" {
		meta["speakers"] = speakers
	}
	if event.Length > 0 {
		meta["length"] = mediacccLength(event.Length)
	}
	if tags := mediacccTags(event.Tags, 3); tags != "" {
		meta["tags"] = tags
	}
	if event.ViewCount > 0 {
		meta["views"] = strconv.Itoa(event.ViewCount)
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// mediacccTags joins the first limit tags.
func mediacccTags(tags []string, limit int) string {
	kept := make([]string, 0, limit)
	for _, tag := range tags {
		if tag = engine.CleanSpace(tag); tag != "" {
			kept = append(kept, tag)
		}
		if len(kept) == limit {
			break
		}
	}
	return strings.Join(kept, ", ")
}

// mediacccDate parses the archive timestamps
// ("2006-12-28T01:00:00.000+01:00"). The milliseconds are why
// engine.ParseDate alone is not enough: its layouts stop at whole seconds.
func mediacccDate(value string) *time.Time {
	value = engine.CleanSpace(value)
	if value == "" {
		return nil
	}
	if date := engine.ParseDate(value); date != nil {
		return date
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		utc := t.UTC()
		return &utc
	}
	return nil
}
