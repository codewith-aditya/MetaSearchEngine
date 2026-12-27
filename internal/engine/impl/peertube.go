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

// peertube searches one PeerTube instance. PeerTube is the federated video
// platform: every instance runs its own catalogue and answers
// /api/v1/search/videos with plain JSON, no key and no cookie:
//
//	{"total": 257, "data": [{"uuid": "...", "shortUUID": "abc",
//	  "url": "https://phpc.tv/videos/watch/c4fa0160-...",
//	  "name": "JSON comments and trailing commas in PHP? Maybe. #PHP",
//	  "description": "...", "duration": 40, "views": 1,
//	  "publishedAt": "2026-11-28T18:43:10.697Z",
//	  "thumbnailPath": "/lazy-static/thumbnails/b1b216c4-....jpg",
//	  "thumbnails": [{"height": 480, "fileUrl": "https://makertube.net/..."}],
//	  "channel": {"displayName": "Artisan Build"},
//	  "account": {"displayName": "Len Woodward"},
//	  "language": {"label": "English"}, "isLive": false}]}
//
// Two details matter. `url` is the video page on the instance that hosts the
// video, which is not necessarily the instance being searched, so results keep
// the link the API gives. `thumbnailPath` is relative to that hosting instance
// while `thumbnails[].fileUrl` is absolute and already resolved by the API, so
// the still comes from thumbnails[] and never needs a host join.
//
// The instance is a setting: PeerTube has no global index, and a small instance
// makes the videos tab thin. makertube.net was picked on 2026-12-27 because it
// answered both probe queries with relevant videos (257 hits for "json", 11696
// for "linux", 20 per page in 83 kB) while framatube.org returned 17 hits for
// "json" and a single unrelated one for "golang". Set `base_url:` to any
// instance.
type peertube struct{ *engine.Base }

const (
	// peerTubeDefaultBase is the instance verified on 2026-12-27.
	peerTubeDefaultBase = "https://makertube.net"
	// peerTubePageSize is the count the API accepts per page and the paging
	// stride of the `start` offset.
	peerTubePageSize = 20
	// peerTubeContentLimit caps the description, which is often a whole
	// abstract, and the whole snippet.
	peerTubeContentLimit = 300
	// peerTubeTimeout outlives the 4 s default: a page of 20 videos with their
	// descriptions is ~83 kB.
	peerTubeTimeout = 10 * time.Second
)

func init() {
	engine.Register("peertube", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &peertube{Base: engine.NewBase(cfg, engine.Info{
			Name:       "peertube",
			Key:        "peertube",
			Shortcut:   "pt",
			Categories: engine.JoinCategories(models.CategoryVideos),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
			Timeout:    peerTubeTimeout,
		})}, nil
	})
}

// peerTubeAnswer is the envelope of /api/v1/search/videos. sepiasearch.go reads
// the same shape: SepiaSearch is a PeerTube instance whose catalogue is the
// global index, so the two engines share the payload and the mapping below.
type peerTubeAnswer struct {
	Total int             `json:"total"`
	Data  []peerTubeVideo `json:"data"`
}

// peerTubeVideo is one hit. The payload carries more (privacy, licence,
// category, nsfw flags, likes, downloads, embedPath, previewPath); decoding
// what a result row shows keeps the parser readable when PeerTube adds fields.
type peerTubeVideo struct {
	UUID          string `json:"uuid"`
	ShortUUID     string `json:"shortUUID"`
	URL           string `json:"url"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	Duration      int    `json:"duration"`
	Views         int64  `json:"views"`
	PublishedAt   string `json:"publishedAt"`
	ThumbnailPath string `json:"thumbnailPath"`
	IsLive        bool   `json:"isLive"`
	Channel       struct {
		DisplayName string `json:"displayName"`
	} `json:"channel"`
	Account struct {
		DisplayName string `json:"displayName"`
	} `json:"account"`
	Language struct {
		Label string `json:"label"`
	} `json:"language"`
	Thumbnails []peerTubeStill `json:"thumbnails"`
}

// peerTubeStill is one entry of thumbnails[]: the same still in several sizes,
// with the fileUrl already resolved to an absolute URL by the API.
type peerTubeStill struct {
	Height  int    `json:"height"`
	Width   int    `json:"width"`
	FileURL string `json:"fileUrl"`
}

func (p *peertube) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	req, err := peerTubeRequest(p.Config(), peerTubeDefaultBase, q, p.Info().MaxPage)
	if err != nil {
		return nil, err
	}
	return req, nil
}

func (p *peertube) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	return peerTubeResponse(resp, p.Info().Name)
}

// peerTubeRequest builds the search call shared by the instance engine and the
// global index. defaultBase is the fallback of the `base_url` setting; a bare
// host is accepted and gets the scheme it needs.
func peerTubeRequest(cfg config.EngineConfig, defaultBase string, q *models.SearchQuery, maxPage int) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if maxPage > 0 && page > maxPage {
		return nil, nil
	}

	args := url.Values{}
	args.Set("search", q.Query)
	args.Set("count", strconv.Itoa(peerTubePageSize))
	args.Set("start", strconv.Itoa((page-1)*peerTubePageSize))

	req := netx.NewRequest(http.MethodGet, peerTubeBase(cfg, defaultBase)+"/api/v1/search/videos?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

// peerTubeBase normalises the instance root.
func peerTubeBase(cfg config.EngineConfig, defaultBase string) string {
	base := strings.TrimSuffix(strings.TrimSpace(cfg.ExtraStr("base_url", defaultBase)), "/")
	if base == "" {
		return defaultBase
	}
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		base = "https://" + base
	}
	return base
}

// peerTubeResponse turns a PeerTube answer into results. Both engines call it
// with their own display name.
func peerTubeResponse(resp *netx.Response, engineName string) (*engine.Results, error) {
	var api peerTubeAnswer
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("peertube: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, video := range api.Data {
		title := engine.CleanSpace(video.Name)
		link := peerTubeLink(video.URL)
		if title == "" || link == "" {
			continue
		}
		out.Add(engineName, models.Result{
			URL:           link,
			Title:         title,
			Content:       peerTubeContent(video),
			ThumbnailSrc:  peerTubeThumbnail(video),
			PublishedDate: peerTubeDate(video.PublishedAt),
			Metadata:      peerTubeMetadata(video),
		})
	}

	return out, nil
}

// peerTubeLink keeps the absolute video page the API reports. A relative or
// missing link is dropped instead of guessed: the hosting instance is unknown.
func peerTubeLink(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return ""
	}
	return raw
}

// peerTubeThumbnail picks the still closest to 480 px high from the absolute
// fileUrl list, which is what a result row renders.
func peerTubeThumbnail(video peerTubeVideo) string {
	best := ""
	bestDelta := 0
	for _, thumb := range video.Thumbnails {
		if thumb.FileURL == "" {
			continue
		}
		delta := thumb.Height - 480
		if delta < 0 {
			delta = -delta
		}
		if best == "" || delta < bestDelta {
			best, bestDelta = thumb.FileURL, delta
		}
	}
	return best
}

// peerTubeContent renders "channel · 1:02:40 · 72 views · language · snippet".
func peerTubeContent(video peerTubeVideo) string {
	parts := make([]string, 0, 5)
	if v := engine.CleanSpace(video.Channel.DisplayName); v != "" {
		parts = append(parts, v)
	}
	if v := peerTubeLength(video.Duration); v != "" {
		parts = append(parts, v)
	}
	if video.Views > 0 {
		parts = append(parts, strconv.FormatInt(video.Views, 10)+" views")
	}
	if v := engine.CleanSpace(video.Language.Label); v != "" {
		parts = append(parts, v)
	}
	if v := peerTubeClip(engine.CleanSpace(video.Description), peerTubeContentLimit); v != "" {
		parts = append(parts, v)
	}
	return peerTubeClip(strings.Join(parts, " · "), peerTubeContentLimit)
}

// peerTubeMetadata keeps the structured fields a video card can show.
func peerTubeMetadata(video peerTubeVideo) map[string]string {
	meta := map[string]string{}
	if v := engine.CleanSpace(video.Channel.DisplayName); v != "" {
		meta["channel"] = v
	}
	if v := peerTubeLength(video.Duration); v != "" {
		meta["length"] = v
	}
	if video.Views > 0 {
		meta["views"] = strconv.FormatInt(video.Views, 10)
	}
	if video.IsLive {
		meta["live"] = "true"
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// peerTubeDate parses publishedAt. The timestamps carry milliseconds
// ("2026-11-28T18:43:10.697Z"), which is why the shared date parser is not
// enough: its layouts stop at whole seconds.
func peerTubeDate(value string) *time.Time {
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

// peerTubeLength renders a duration as "m:ss" or "h:mm:ss".
func peerTubeLength(seconds int) string {
	if seconds <= 0 {
		return ""
	}
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, (seconds%3600)/60, seconds%60)
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

// peerTubeClip bounds a description to a whole number of runes, cutting at a
// word boundary when one is close.
func peerTubeClip(text string, limit int) string {
	runes := []rune(text)
	if limit <= 0 || len(runes) <= limit {
		return text
	}
	cut := runes[:limit]
	for i := len(cut) - 1; i > limit-40 && i > 0; i-- {
		if cut[i] == ' ' {
			cut = cut[:i]
			break
		}
	}
	return strings.TrimSpace(string(cut)) + "…"
}
