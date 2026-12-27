package impl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// youtube searches youtube.com itself, without an API key. The results page is
// one HTML document with the whole answer embedded as JSON in a script tag:
//
//	GET https://www.youtube.com/results?search_query=json&hl=en
//	<script nonce="…">var ytInitialData = {"responseContext":{…},
//	  "contents":{"twoColumnSearchResultsRenderer":{"primaryContents":
//	    {"sectionListRenderer":{"contents":[{"itemSectionRenderer":{"contents":[
//	      {"videoRenderer":{"videoId":"whNFPBEI-wM",
//	        "title":{"runs":[{"text":"JSON Tutorial in Hindi 🔥🔥"}]},
//	        "longBylineText":{"runs":[{"text":"CodeWithHarry", …}]},
//	        "viewCountText":{"simpleText":"670,380 views"},
//	        "publishedTimeText":{"simpleText":"5y ago"},
//	        "lengthText":{"simpleText":"17:48"},
//	        "thumbnail":{"thumbnails":[{"url":"https://i.ytimg.com/…"}]},
//	        "detailedMetadataSnippets":[{"snippetText":{"runs":[…]}}]}}]}}]}}}};</script>
//
// The document is 1.4 MB, of which 583 kB are that JSON, so the parser decodes
// the value straight from the marker with encoding/json and lets the decoder
// stop at the closing brace - no brace counting, no regex. The tree is then
// walked for "videoRenderer" nodes; the page also carries channelRenderer,
// playlistRenderer and the ad slots, which this engine does not read, and the
// walk keeps only what it knows. Nothing else is scraped, so a page without
// ytInitialData (the consent wall or a bot check) is reported as an error
// instead of "no results".
//
// Videos only, page 1 only: a second results page is fetched by the site with
// a continuation token from /youtubei/v1/search, which this engine does not
// replay, so paging is off instead of handing out page 1 twice. Dates stay
// empty too: search results only carry a relative "5y ago", and turning that
// into a day would be a guess.
//
// Verified on 2026-12-27: 200 for "json" with an English locale (1 475 486
// bytes, 1.0 s, 14 videoRenderer entries), 0 occurrences of consent.youtube.com
// and a stable ytInitialData offset, so no cookie or consent token is required
// from this region.
type youtube struct{ *engine.Base }

const (
	// youtubeSearchURL is the results page.
	youtubeSearchURL = "https://www.youtube.com/results"
	// youtubeWatchURL renders the video page from a videoId.
	youtubeWatchURL = "https://www.youtube.com/watch?v="
	// youtubeDataMarker is the assignment the results JSON starts after.
	youtubeDataMarker = "ytInitialData = "
	// youtubeSnippet caps the description part of the content line.
	youtubeSnippet = 300
	// youtubeTimeout outlives the 4 s default: the page is 1.4 MB before
	// compression.
	youtubeTimeout = 10 * time.Second

	// youtubeUserAgent is pinned: the results page answers a coherent desktop
	// browser with the JSON payload, while a bare client is more likely to be
	// handed the bot check.
	youtubeUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

func init() {
	engine.Register("youtube", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &youtube{Base: engine.NewBase(cfg, engine.Info{
			Name:       "youtube",
			Key:        "youtube",
			Shortcut:   "yt",
			Categories: engine.JoinCategories(models.CategoryVideos),
			Paging:     false,
			MaxPage:    1,
			Weight:     1.0,
			Timeout:    youtubeTimeout,
		})}, nil
	})
}

func (y *youtube) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// Page 2 needs a continuation token from the previous answer, so anything
	// past page 1 is opted out of rather than served as a duplicate.
	if q.PageNo > 1 {
		return nil, nil
	}

	args := url.Values{}
	args.Set("search_query", q.Query)
	args.Set("hl", youtubeLanguage(q.Language))

	req := netx.NewRequest(http.MethodGet, youtubeSearchURL+"?"+args.Encode())
	req.SetHeader("User-Agent", youtubeUserAgent)
	req.SetHeader("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	return req, nil
}

// youtubeLanguage maps the query language to the two letter `hl` the results
// page understands, falling back to English.
func youtubeLanguage(language string) string {
	lang := strings.ToLower(strings.TrimSpace(language))
	if len(lang) != 2 {
		return "en"
	}
	for _, r := range lang {
		if r < 'a' || r > 'z' {
			return "en"
		}
	}
	return lang
}

func (y *youtube) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	renderers, err := youtubeRenderers(resp.Body)
	if err != nil {
		return nil, err
	}
	if len(renderers) == 0 {
		return nil, fmt.Errorf("youtube: the answer carries no videoRenderer (consent wall or bot check)")
	}

	out := &engine.Results{}
	for _, video := range renderers {
		id := youtubeText(video["videoId"])
		title := youtubeLabel(video["title"])
		if id == "" || title == "" {
			continue
		}

		out.Add(y.Info().Name, models.Result{
			URL:          youtubeWatchURL + id,
			Title:        title,
			Content:      youtubeContent(video),
			ThumbnailSrc: youtubeThumb(video),
			Metadata:     youtubeMetadata(video),
		})
	}

	return out, nil
}

// youtubeRenderers extracts ytInitialData and returns its videoRenderer nodes
// in page order. The map walk visits keys in sorted order so that a repeated
// parse of the same page always yields the same list; the videos themselves
// sit in one array, so their order is the page's order.
func youtubeRenderers(body []byte) ([]map[string]any, error) {
	data, err := youtubeInitialData(body)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, 20)
	youtubeCollect(data, &out)
	return out, nil
}

// youtubeInitialData decodes the JSON value that follows the ytInitialData
// assignment. json.Decoder stops after one value, so the "};" and the rest of
// the script tag are left alone.
func youtubeInitialData(body []byte) (any, error) {
	idx := bytes.Index(body, []byte(youtubeDataMarker))
	if idx < 0 {
		return nil, fmt.Errorf("youtube: no ytInitialData in the answer (consent wall or bot check)")
	}
	start := idx + len(youtubeDataMarker)
	for start < len(body) && (body[start] == ' ' || body[start] == '\n' || body[start] == '\r' || body[start] == '\t') {
		start++
	}
	if start >= len(body) || body[start] != '{' {
		return nil, fmt.Errorf("youtube: ytInitialData is not a JSON object")
	}

	dec := json.NewDecoder(bytes.NewReader(body[start:]))
	var data any
	if err := dec.Decode(&data); err != nil {
		return nil, fmt.Errorf("youtube: parse ytInitialData: %w", err)
	}
	return data, nil
}

// youtubeCollect appends every videoRenderer payload of the tree.
func youtubeCollect(node any, out *[]map[string]any) {
	switch n := node.(type) {
	case map[string]any:
		keys := make([]string, 0, len(n))
		for key := range n {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if key == "videoRenderer" {
				if video, ok := n[key].(map[string]any); ok {
					*out = append(*out, video)
					continue
				}
			}
			youtubeCollect(n[key], out)
		}
	case []any:
		for _, child := range n {
			youtubeCollect(child, out)
		}
	}
}

// youtubeText is the text of a YouTube text node: a bare string, a node with
// `simpleText`, or a node with `runs` carrying one string per formatting span.
func youtubeText(node any) string {
	switch n := node.(type) {
	case string:
		return engine.CleanSpace(n)
	case map[string]any:
		if simple, ok := n["simpleText"].(string); ok {
			return engine.CleanSpace(simple)
		}
		runs, ok := n["runs"].([]any)
		if !ok {
			return ""
		}
		var b strings.Builder
		for _, run := range runs {
			if m, ok := run.(map[string]any); ok {
				if text, ok := m["text"].(string); ok {
					b.WriteString(text)
				}
			}
		}
		return engine.CleanSpace(b.String())
	default:
		return ""
	}
}

// youtubeLabel is youtubeText with the HTML entities decoded: YouTube escapes
// "&" as "&amp;" and "'" as "&#39;" inside the JSON strings a reader sees,
// while the ids and the URLs are plain.
func youtubeLabel(node any) string { return engine.Unescape(youtubeText(node)) }

// youtubeDig walks nested maps, returning nil as soon as a step is missing.
func youtubeDig(node any, path ...string) any {
	for _, key := range path {
		m, ok := node.(map[string]any)
		if !ok {
			return nil
		}
		node = m[key]
	}
	return node
}

// youtubeThumb picks the largest still of the thumbnails array, which the page
// orders from small to large.
func youtubeThumb(video map[string]any) string {
	sizes, ok := youtubeDig(video, "thumbnail", "thumbnails").([]any)
	if !ok {
		return ""
	}
	best := ""
	for _, size := range sizes {
		raw := youtubeText(youtubeDig(size, "url"))
		switch {
		case strings.HasPrefix(raw, "https://"):
			best = raw
		case strings.HasPrefix(raw, "//"):
			best = "https:" + raw
		}
	}
	return best
}

// youtubeChannel is the uploader: longBylineText on a search hit, ownerText on
// a row rendered from a different template.
func youtubeChannel(video map[string]any) string {
	return engine.FirstNonEmpty(
		youtubeLabel(video["longBylineText"]),
		youtubeLabel(video["ownerText"]),
		youtubeLabel(video["shortBylineText"]),
	)
}

// youtubeDescription is the grey description under a search hit. It is a list
// because a hit can carry more than one snippet; the first is the one the page
// shows.
func youtubeDescription(video map[string]any) string {
	if list, ok := video["detailedMetadataSnippets"].([]any); ok && len(list) > 0 {
		if text := youtubeLabel(youtubeDig(list[0], "snippetText")); text != "" {
			return text
		}
	}
	return youtubeLabel(video["descriptionSnippet"])
}

// youtubeContent renders "CodeWithHarry · 670,380 views · 5y ago · snippet".
func youtubeContent(video map[string]any) string {
	parts := make([]string, 0, 4)
	if v := youtubeChannel(video); v != "" {
		parts = append(parts, v)
	}
	if v := youtubeLabel(video["viewCountText"]); v != "" {
		parts = append(parts, v)
	}
	if v := youtubeLabel(video["publishedTimeText"]); v != "" {
		parts = append(parts, v)
	}
	if v := youtubeDescription(video); v != "" {
		parts = append(parts, youtubeClip(v, youtubeSnippet))
	}
	return youtubeClip(strings.Join(parts, " · "), youtubeSnippet)
}

// youtubeMetadata keeps the structured fields a video card can show. There is
// no published date: a search hit only says "5y ago".
func youtubeMetadata(video map[string]any) map[string]string {
	meta := map[string]string{}
	if v := youtubeChannel(video); v != "" {
		meta["channel"] = v
	}
	if v := youtubeLabel(video["lengthText"]); v != "" {
		meta["length"] = v
	}
	if v := youtubeLabel(video["viewCountText"]); v != "" {
		meta["views"] = v
	}
	if v := youtubeLabel(video["publishedTimeText"]); v != "" {
		meta["published"] = v
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// youtubeClip bounds a content line to a whole number of runes, cutting at a
// word boundary when one is close.
func youtubeClip(text string, limit int) string {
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
