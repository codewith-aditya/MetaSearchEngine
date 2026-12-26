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

// radioBrowser searches the radio-browser community index of internet radio
// stations: about fifty thousand streams, maintained by listeners, with the
// genre tags, country, codec and bitrate in the same JSON answer. It fills the
// music category with something the streaming engines (deezer, itunes) cannot
// offer — live radio — and answers from a documented API without a key.
//
// The API is served by a pool of equal hosts (de1, de2, at1, …); the engine
// talks to de1 unless a `base_url` setting names another. Stations are ranked
// by click count, so the order is the one listeners actually choose.
type radioBrowser struct{ *engine.Base }

const (
	// radioBrowserBaseURL is the default API host; `base_url` overrides it.
	radioBrowserBaseURL = "https://de1.api.radio-browser.info"
	// radioBrowserSearchPath is the station search endpoint.
	radioBrowserSearchPath = "/json/stations/search"
	// radioBrowserPerPage is the number of stations requested per page.
	radioBrowserPerPage = 20
	// radioBrowserDefaultMaxPage caps the page number: beyond a few pages the
	// name match gets loose enough to be noise.
	radioBrowserDefaultMaxPage = 5
	// radioBrowserSnippetChars is the display budget, ellipsis included.
	radioBrowserSnippetChars = 300
	// radioBrowserUA identifies the client; the project asks API users to send
	// a descriptive agent instead of the default of their HTTP library.
	radioBrowserUA = "metasucherengine/0.1 (metasearch)"
)

func init() {
	engine.Register("radio_browser", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newRadioBrowserEngine(cfg), nil
	})
}

// newRadioBrowserEngine builds the engine with its default metadata. The test
// calls it directly so it asserts the same Info the registry serves.
func newRadioBrowserEngine(cfg config.EngineConfig) *radioBrowser {
	return &radioBrowser{Base: engine.NewBase(cfg, engine.Info{
		Name:       "radio browser",
		Key:        "radio_browser",
		Shortcut:   "rb",
		Categories: engine.JoinCategories(models.CategoryMusic),
		Paging:     true,
		MaxPage:    radioBrowserDefaultMaxPage,
		Weight:     1.0,
	})}
}

// radioBrowserStation is one hit. The API returns more (uuids, click trends,
// check timestamps, geo coordinates); decoding only what the result shows keeps
// the parser readable when new fields appear.
type radioBrowserStation struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	URLResolved string `json:"url_resolved"`
	Homepage    string `json:"homepage"`
	Favicon     string `json:"favicon"`
	Tags        string `json:"tags"`
	Country     string `json:"country"`
	State       string `json:"state"`
	Codec       string `json:"codec"`
	Bitrate     int    `json:"bitrate"`
}

// baseURL is the API host, honouring a `base_url` setting so another member of
// the host pool can be used.
func (r *radioBrowser) baseURL() string {
	return strings.TrimSuffix(strings.TrimSpace(r.Config().ExtraStr("base_url", radioBrowserBaseURL)), "/")
}

func (r *radioBrowser) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := r.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	// name= matches the station name, which is what a listener searches for:
	// tags are browsed, names are typed.
	args.Set("name", q.Query)
	args.Set("limit", strconv.Itoa(radioBrowserPerPage))
	if page > 1 {
		args.Set("offset", strconv.Itoa((page-1)*radioBrowserPerPage))
	}
	args.Set("hidebroken", "true")
	args.Set("order", "clickcount")
	args.Set("reverse", "true")

	req := netx.NewRequest(http.MethodGet, r.baseURL()+radioBrowserSearchPath+"?"+args.Encode())
	req.SetHeader("User-Agent", radioBrowserUA)
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (r *radioBrowser) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var stations []radioBrowserStation
	if err := json.Unmarshal(resp.Body, &stations); err != nil {
		return nil, fmt.Errorf("radio_browser: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, station := range stations {
		name := engine.CleanSpace(station.Name)
		if name == "" {
			continue
		}
		link := radioBrowserLink(station)
		if link == "" {
			continue
		}
		res := models.Result{
			URL:     link,
			Title:   name,
			Content: radioBrowserSnippet(station),
		}
		// The favicon is a station logo, not a photo; only https is kept so a
		// secure page never has to load a mixed-content image.
		if favicon := strings.TrimSpace(station.Favicon); strings.HasPrefix(favicon, "https://") {
			res.ThumbnailSrc = favicon
			res.ImgSrc = favicon
		}
		out.Add(r.Info().Name, res)
	}

	return out, nil
}

// radioBrowserLink picks the URL a hit should open: the station's own site
// first, because a listener wants the programme, not a playlist file. The
// stream is the fallback for the many stations that publish no homepage.
func radioBrowserLink(station radioBrowserStation) string {
	for _, candidate := range []string{station.Homepage, station.URLResolved, station.URL} {
		if link := strings.TrimSpace(candidate); strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://") {
			return link
		}
	}
	return ""
}

// radioBrowserSnippet builds the line under a hit from the metadata the index
// carries: the genre tags, the country and the stream format.
func radioBrowserSnippet(station radioBrowserStation) string {
	parts := make([]string, 0, 4)
	if tags := radioBrowserTags(station.Tags); tags != "" {
		parts = append(parts, tags)
	}
	// The country name is long and repeats the code; the name alone reads
	// better under a hit, so the code is only used when the name is missing.
	country := engine.CleanSpace(station.Country)
	if country == "" {
		country = engine.CleanSpace(station.State)
	}
	if country != "" {
		parts = append(parts, country)
	}
	if format := radioBrowserFormat(station); format != "" {
		parts = append(parts, format)
	}
	if len(parts) == 0 {
		return "Internet radio station"
	}
	return radioBrowserClip(strings.Join(parts, " · "), radioBrowserSnippetChars)
}

// radioBrowserTags renders the genre list. The index stores it comma separated
// without spaces ("easy listening,jazz,smooth jazz"), so the commas are spaced
// before the whitespace is collapsed.
func radioBrowserTags(tags string) string {
	tags = strings.TrimSpace(tags)
	if tags == "" {
		return ""
	}
	return engine.CleanSpace(strings.ReplaceAll(tags, ",", ", "))
}

// radioBrowserFormat renders the stream format: "MP3 192 kbps", "AAC 128
// kbps", or the bare codec when the index has no bitrate for the station.
func radioBrowserFormat(station radioBrowserStation) string {
	codec := strings.ToUpper(engine.CleanSpace(station.Codec))
	if codec == "" {
		return ""
	}
	if station.Bitrate > 0 {
		return codec + " " + strconv.Itoa(station.Bitrate) + " kbps"
	}
	return codec
}

// radioBrowserClip trims s to at most max runes, marking the cut with an
// ellipsis. The ellipsis is counted, so the result never exceeds max.
func radioBrowserClip(s string, max int) string {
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
