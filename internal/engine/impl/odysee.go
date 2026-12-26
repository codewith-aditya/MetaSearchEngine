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

// odysee searches Odysee (the LBRY front end) through its public lighthouse
// search API, which is the same index the site's own search box uses. The
// endpoint needs no key and answers with a bare JSON array.
//
// The array is sparse unless the caller names what it wants: the include
// parameter is what adds title, description, duration, release_time, the
// channel and the thumbnail, and mediaType=video keeps non-video claims out.
// Paging is offset based (from) rather than page based.
//
// Claim URLs carry the claim name and the claim id - "name:claimid" - and are
// the canonical watch pages; the embed URL is the same pair under /$/embed/.
type odysee struct{ *engine.Base }

const (
	// odyseeEndpoint is the lighthouse search API.
	odyseeEndpoint = "https://lighthouse.odysee.tv/search"
	// odyseeWatchBase is where a claim plays.
	odyseeWatchBase = "https://odysee.com/"
	// odyseeEmbedBase is the iframe player for a claim.
	odyseeEmbedBase = "https://odysee.com/$/embed/"
	// odyseeThumbnailBase is the image resizer the front end uses.
	odyseeThumbnailBase = "https://thumbnails.odycdn.com/optimize/s:390:0/quality:85/plain/"
	// odyseePageSize is the number of hits requested per page.
	odyseePageSize = 20
	// odyseeInclude names the members the parser reads.
	odyseeInclude = "channel,thumbnail_url,title,description,duration,release_time"
)

func init() {
	engine.Register("odysee", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newOdyseeEngine(cfg), nil
	})
}

// newOdyseeEngine builds the engine with its default metadata; the test calls
// it directly so it asserts against the same Info the registry sees.
func newOdyseeEngine(cfg config.EngineConfig) *odysee {
	return &odysee{Base: engine.NewBase(cfg, engine.Info{
		Name:       "odysee",
		Key:        "odysee",
		Shortcut:   "od",
		Categories: engine.JoinCategories(models.CategoryVideos),
		Paging:     true,
		MaxPage:    10,
		TimeRange:  true,
		SafeSearch: true,
		Weight:     1.0,
	})}
}

// odyseeTimeRange maps the generic time range onto lighthouse's time_filter.
var odyseeTimeRange = map[string]string{
	"day":   "today",
	"week":  "thisweek",
	"month": "thismonth",
	"year":  "thisyear",
}

// odyseeHit is one element of the search answer.
type odyseeHit struct {
	Channel      string        `json:"channel"`
	ChannelID    string        `json:"channel_claim_id"`
	ClaimID      string        `json:"claimId"`
	Name         string        `json:"name"`
	Title        string        `json:"title"`
	Description  string        `json:"description"`
	Duration     odyseeSeconds `json:"duration"`
	ReleaseTime  string        `json:"release_time"`
	ThumbnailURL string        `json:"thumbnail_url"`
}

// odyseeSeconds is a duration that arrives as a JSON number on some requests
// and as a quoted number on others (the include variant quotes it). Junk is
// tolerated rather than failing the whole answer.
type odyseeSeconds int64

func (s *odyseeSeconds) UnmarshalJSON(data []byte) error {
	raw := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if raw == "" || raw == "null" {
		*s = 0
		return nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		*s = 0
		return nil
	}
	*s = odyseeSeconds(v)
	return nil
}

func (o *odysee) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := 1
	if o.Info().Paging && q.PageNo > 1 {
		page = q.PageNo
	}

	args := url.Values{}
	args.Set("s", q.Query)
	args.Set("size", fmt.Sprint(odyseePageSize))
	args.Set("from", fmt.Sprint((page-1)*odyseePageSize))
	args.Set("include", odyseeInclude)
	args.Set("mediaType", "video")
	// nsfw is an opt-in switch on this API: safesearch off is the only level
	// that asks for unfiltered hits.
	args.Set("nsfw", strconv.FormatBool(q.SafeSearch == 0))
	if tf := engine.TimeRangeParam(q.TimeRange, odyseeTimeRange); tf != "" {
		args.Set("time_filter", tf)
	}

	req := netx.NewRequest(http.MethodGet, odyseeEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (o *odysee) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var hits []odyseeHit
	if err := json.Unmarshal(resp.Body, &hits); err != nil {
		return nil, fmt.Errorf("odysee: parse error: %w", err)
	}
	out := &engine.Results{}

	for _, hit := range hits {
		claim := odyseeClaim(hit.Name, hit.ClaimID)
		if claim == "" {
			continue
		}
		// Untitled claims are rare but exist; the slug is the only label left.
		title := engine.FirstNonEmpty(engine.CleanSpace(hit.Title), engine.CleanSpace(hit.Name))
		if title == "" {
			continue
		}

		// thumbnail_url is an absolute image URL; the front end always serves
		// it through the resizer, which is what the card renders.
		full := odyseeURL(hit.ThumbnailURL)
		thumbnail := ""
		if full != "" {
			thumbnail = odyseeThumbnailBase + full
		}

		res := models.Result{
			URL:           odyseeWatchBase + claim,
			IFrameSrc:     odyseeEmbedBase + claim,
			Title:         title,
			Content:       odyseeContent(hit.Channel, hit.Duration, hit.Description),
			ThumbnailSrc:  thumbnail,
			ImgSrc:        full,
			PublishedDate: engine.ParseDate(hit.ReleaseTime),
			Metadata:      odyseeMetadata(hit.Channel, hit.Duration),
		}
		out.Add(o.Info().Name, res)
	}

	return out, nil
}

// odyseeClaim builds the "name:claimid" pair every claim URL needs.
func odyseeClaim(name, claimID string) string {
	name = strings.TrimSpace(name)
	claimID = strings.TrimSpace(claimID)
	if name == "" || claimID == "" {
		return ""
	}
	return name + ":" + claimID
}

// odyseeURL normalises an absolute thumbnail URL and drops anything unusable.
func odyseeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return ""
	}
	return raw
}

// odyseeContent renders "channel · 12:34 · description".
func odyseeContent(channel string, duration odyseeSeconds, description string) string {
	parts := make([]string, 0, 3)
	if v := engine.CleanSpace(channel); v != "" {
		parts = append(parts, v)
	}
	if v := odyseeLength(duration); v != "" {
		parts = append(parts, v)
	}
	if v := odyseeSnippet(engine.CleanSpace(description)); v != "" {
		parts = append(parts, v)
	}
	return strings.Join(parts, " · ")
}

// odyseeSnippet bounds a description so a hashtag-stuffed blurb cannot fill the
// result list. The text is already whitespace-normalised here, so a space is
// the only break character; a cut is moved back to one when one is close.
func odyseeSnippet(text string) string {
	const limit = 300
	runes := []rune(text)
	if len(runes) <= limit {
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

// odyseeMetadata keeps the structured fields the UI can show later.
func odyseeMetadata(channel string, duration odyseeSeconds) map[string]string {
	meta := map[string]string{}
	if v := engine.CleanSpace(channel); v != "" {
		meta["channel"] = v
	}
	if v := odyseeLength(duration); v != "" {
		meta["length"] = v
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// odyseeLength renders a duration as "m:ss" or "h:mm:ss".
func odyseeLength(duration odyseeSeconds) string {
	seconds := int64(duration)
	if seconds <= 0 {
		return ""
	}
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, (seconds%3600)/60, seconds%60)
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}
