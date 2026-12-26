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

// podcasts searches Apple's podcast directory through the same public iTunes
// Search API the itunes engine uses, with media=podcast. No key, one request,
// JSON. A hit is a show, not an episode: wrapperType "track", kind "podcast",
// with the publisher (artistName), the show page, the RSS feed, the artwork,
// the episode count (trackCount) and the date of the newest episode.
//
// media=podcast alone already implies entity=podcast: adding the parameter
// returns a byte identical payload (verified against the capture of
// testdata/podcasts.json on 2026-12-26), so the request stays minimal.
type podcasts struct{ *engine.Base }

const (
	// podcastsSearchURL is the public catalogue search endpoint.
	podcastsSearchURL = "https://itunes.apple.com/search"
	// podcastsPerPage is the number of shows asked for per page; the API pages
	// with an offset, so page N starts at (N-1)*podcastsPerPage.
	podcastsPerPage = 20
)

func init() {
	engine.Register("podcasts", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &podcasts{Base: engine.NewBase(cfg, engine.Info{
			Name:       "podcasts",
			Key:        "podcasts",
			Shortcut:   "pod",
			Categories: engine.JoinCategories("music"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// podcastsAnswer is the envelope. resultCount is informational only: paging is
// driven by the requested offset, not by counting hits.
type podcastsAnswer struct {
	ResultCount int            `json:"resultCount"`
	Results     []podcastsShow `json:"results"`
}

// podcastsShow is one show. The payload also carries price, explicitness and
// genreIds; decoding only what a result shows keeps the type readable when
// Apple adds fields.
type podcastsShow struct {
	Kind              string   `json:"kind"`
	CollectionName    string   `json:"collectionName"`
	TrackName         string   `json:"trackName"`
	ArtistName        string   `json:"artistName"`
	CollectionViewURL string   `json:"collectionViewUrl"`
	TrackViewURL      string   `json:"trackViewUrl"`
	FeedURL           string   `json:"feedUrl"`
	ArtworkURL100     string   `json:"artworkUrl100"`
	ArtworkURL600     string   `json:"artworkUrl600"`
	ReleaseDate       string   `json:"releaseDate"`
	TrackCount        int      `json:"trackCount"`
	PrimaryGenreName  string   `json:"primaryGenreName"`
	Genres            []string `json:"genres"`
	Country           string   `json:"country"`
}

func (p *podcasts) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := p.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("term", q.Query)
	args.Set("media", "podcast")
	args.Set("limit", strconv.Itoa(podcastsPerPage))
	args.Set("offset", strconv.Itoa((page-1)*podcastsPerPage))

	req := netx.NewRequest(http.MethodGet, podcastsSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (p *podcasts) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer podcastsAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("podcasts: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, show := range answer.Results {
		// collectionName is the show; trackName repeats it and is only used by
		// payloads that leave the collection fields empty.
		title := engine.FirstNonEmpty(
			engine.CleanSpace(show.CollectionName),
			engine.CleanSpace(show.TrackName),
			engine.CleanSpace(show.ArtistName),
		)
		link := engine.FirstNonEmpty(show.CollectionViewURL, show.TrackViewURL)
		if title == "" || link == "" {
			continue
		}

		artwork := engine.CleanSpace(engine.FirstNonEmpty(show.ArtworkURL600, show.ArtworkURL100))
		res := models.Result{
			URL:          engine.UnwrapSearchURL(link),
			Title:        title,
			Content:      podcastsContent(show),
			ThumbnailSrc: artwork,
			ImgSrc:       artwork,
		}
		if published := engine.ParseDate(show.ReleaseDate); published != nil {
			res.PublishedDate = published
		}
		if meta := podcastsMeta(show); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(p.Info().Name, res)
	}

	return out, nil
}

// podcastsContent renders "Real Python · Technology · 324 episodes".
func podcastsContent(show podcastsShow) string {
	parts := make([]string, 0, 3)
	if publisher := engine.CleanSpace(show.ArtistName); publisher != "" {
		parts = append(parts, publisher)
	}
	if genre := podcastsGenre(show); genre != "" {
		parts = append(parts, genre)
	}
	if show.TrackCount > 0 {
		parts = append(parts, strconv.Itoa(show.TrackCount)+" episodes")
	}
	return strings.Join(parts, " · ")
}

// podcastsGenre prefers the primary genre; the genres[] list usually carries
// it followed by the generic "Podcasts" bucket.
func podcastsGenre(show podcastsShow) string {
	if genre := engine.CleanSpace(show.PrimaryGenreName); genre != "" {
		return genre
	}
	for _, genre := range show.Genres {
		if genre = engine.CleanSpace(genre); genre != "" && !strings.EqualFold(genre, "Podcasts") {
			return genre
		}
	}
	return ""
}

// podcastsMeta keeps the structured fields the UI can show later; the feed URL
// is what makes a subscribed client possible.
func podcastsMeta(show podcastsShow) map[string]string {
	meta := map[string]string{}
	if publisher := engine.CleanSpace(show.ArtistName); publisher != "" {
		meta["publisher"] = publisher
	}
	if genre := podcastsGenre(show); genre != "" {
		meta["genre"] = genre
	}
	if show.TrackCount > 0 {
		meta["episodes"] = strconv.Itoa(show.TrackCount)
	}
	if feed := engine.CleanSpace(show.FeedURL); feed != "" {
		meta["feed"] = feed
	}
	if country := engine.CleanSpace(show.Country); country != "" {
		meta["country"] = country
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}
