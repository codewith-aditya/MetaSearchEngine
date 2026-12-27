package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// bingVideos is Bing's video vertical. /videos/search answers with server
// rendered cards, one per video, and every card is a `div.mc_vtvc` whose
// `mmeta` attribute is a JSON blob with the target:
//
//	<div id="mc_vtvc_video_82" class="mc_vtvc b_canvas emb ..."
//	     mmeta="{&quot;mid&quot;:&quot;FCB5...&quot;,
//	            &quot;murl&quot;:&quot;https://www.youtube.com/watch?v=GpOO5iKzOmY&quot;,
//	            &quot;pgurl&quot;:&quot;https://www.youtube.com/watch?v=GpOO5iKzOmY&quot;,
//	            &quot;turl&quot;:&quot;https://ts3.mm.bing.net/th?id=OVP...&quot;}">
//	  <a class="mc_vtvc_link" href="/videos/riverview/relatedvideo?...">
//	    <div class="mc_vtvc_con_rc" ourl="https://www.youtube.com/watch?v=GpOO5iKzOmY">
//	      <div class="mc_vtvc_th"><img data-src-hq="https://tse4.mm.bing.net/...">
//	        <div class="mc_bc_rc items">11:44</div></div>
//	      <div class="mc_vtvc_meta_w"><div class="mc_vtvc_meta">
//	        <div class="mc_vtvc_title b_promtxt" title="Learn JSON ...">
//	          <strong>Learn JSON - Full Crash Course for Beginners</strong></div>
//	        <div class="mc_vtvc_meta_row"><span class="meta_vc_content">229.2K views</span>
//	          <span class="meta_pd_content">Dec 3, 2018</span></div>
//	        <div class="mc_vtvc_meta_row"><span>YouTube</span>
//	          <span class="mc_vtvc_meta_row_channel">freeCodeCamp.org</span></div>
//	      </div></div>
//	    </div>
//	  </a>
//	</div>
//
// mmeta is the only attribute every card carries and the sidebar tiles of the
// "related searches" strip do not, so the card selector is `div[@mmeta]`; the
// link inside the card is Bing's own click tracker, which is why the target
// comes from mmeta.murl (or the `ourl` attribute) and never from @href.
//
// Paging is `first` in steps of 10 (page 2 is first=11) and the page answered a
// disjoint set of videos when verified on 2026-12-27: 30 cards for "json" in
// 342 kB. Bing answers any query, so this engine is the one that keeps the
// videos tab populated when the platform specific engines are out of quota.
type bingVideos struct{ *engine.Base }

const (
	// bingVideosURL is the video vertical.
	bingVideosURL = "https://www.bing.com/videos/search"
	// bingVideosCount is the paging stride of the `first` offset.
	bingVideosCount = 10
	// bingVideosCardXPath selects the result cards: every video card carries
	// the mmeta payload.
	bingVideosCardXPath = `//div[@mmeta]`
	// bingVideosTitleXPath is the headline block.
	bingVideosTitleXPath = `.//div[contains(@class, "mc_vtvc_title")]`
	// bingVideosDurationXPath is the badge on the thumbnail.
	bingVideosDurationXPath = `.//div[contains(@class, "mc_bc_rc") and contains(@class, "items")]`
	// bingVideosViewsXPath is the view count in the first metadata row.
	bingVideosViewsXPath = `.//span[contains(@class, "meta_vc_content")]`
	// bingVideosDateXPath is the publication date next to it.
	bingVideosDateXPath = `.//span[contains(@class, "meta_pd_content")]`
	// bingVideosChannelXPath is the uploader in the second metadata row.
	bingVideosChannelXPath = `.//span[contains(@class, "mc_vtvc_meta_row_channel")]`
	// bingVideosSourceXPath is the platform ("YouTube", "Dailymotion") in the
	// same row, before the channel.
	bingVideosSourceXPath = `(.//div[contains(@class, "mc_vtvc_meta_row")])[2]//span[1]`
	// bingVideosContentLimit caps the metadata line a result row shows.
	bingVideosContentLimit = 300
)

func init() {
	engine.Register("bing_videos", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &bingVideos{Base: engine.NewBase(cfg, engine.Info{
			Name:       "bing_videos",
			Key:        "bing_videos",
			Shortcut:   "biv",
			Categories: engine.JoinCategories(models.CategoryVideos),
			Paging:     true,
			MaxPage:    10,
			SafeSearch: true,
			Weight:     1.0,
		})}, nil
	})
}

func (b *bingVideos) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := b.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("form", "VRFLTR")
	// Bing numbers video results from 1 and pages in tens.
	args.Set("first", strconv.Itoa((page-1)*bingVideosCount+1))
	if adult := bingVideosAdultParam(q.SafeSearch); adult != "" {
		args.Set("adlt", adult)
	}

	req := netx.NewRequest(http.MethodGet, bingVideosURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	return req, nil
}

// bingVideosAdultParam maps the 0/1/2 safe search level onto the adlt filter.
func bingVideosAdultParam(level int) string {
	switch {
	case level <= 0:
		return "off"
	case level == 1:
		return "moderate"
	default:
		return "strict"
	}
}

// bingVideoMeta is the mmeta payload of a card.
type bingVideoMeta struct {
	Murl  string `json:"murl"`
	Pgurl string `json:"pgurl"`
	Turl  string `json:"turl"`
}

func (b *bingVideos) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("bing_videos: parse error, empty document")
	}

	out := &engine.Results{}
	seen := map[string]bool{}
	for _, card := range engine.Find(doc, bingVideosCardXPath) {
		link := bingVideosLink(card)
		title := engine.FirstNonEmpty(
			engine.FindText(card, bingVideosTitleXPath),
			engine.CleanSpace(engine.FindAttr(card, `.//img/@alt`)),
		)
		if link == "" || title == "" || seen[link] {
			continue
		}
		seen[link] = true

		views := engine.FindText(card, bingVideosViewsXPath)
		date := engine.FindText(card, bingVideosDateXPath)
		out.Add(b.Info().Name, models.Result{
			URL:           link,
			Title:         title,
			Content:       bingVideosContent(card, views, date),
			ThumbnailSrc:  bingVideosThumbnail(card),
			PublishedDate: engine.ParseDate(date),
			Metadata:      bingVideosMetadata(card, views),
		})
	}

	return out, nil
}

// bingVideosLink reads the target from the card payload, falling back to the
// `ourl` attribute the player wrapper carries.
func bingVideosLink(card *html.Node) string {
	var meta bingVideoMeta
	if raw := engine.Attr(card, "mmeta"); raw != "" {
		// A malformed payload is not fatal: the card may still carry ourl.
		_ = json.Unmarshal([]byte(raw), &meta)
	}
	for _, candidate := range []string{meta.Murl, meta.Pgurl, engine.FindAttr(card, `.//div[@ourl]/@ourl`)} {
		candidate = strings.TrimSpace(candidate)
		if strings.HasPrefix(candidate, "http://") || strings.HasPrefix(candidate, "https://") {
			return candidate
		}
	}
	return ""
}

// bingVideosThumbnail prefers the sized still Bing keeps in data-src-hq.
func bingVideosThumbnail(card *html.Node) string {
	for _, expr := range []string{`.//img/@data-src-hq`, `.//img/@data-src`, `.//img/@src`} {
		raw := strings.TrimSpace(engine.FindAttr(card, expr))
		if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
			return raw
		}
	}
	return ""
}

// bingVideosContent renders "YouTube · freeCodeCamp.org · 229.2K views · Dec 3, 2018".
func bingVideosContent(card *html.Node, views, date string) string {
	parts := make([]string, 0, 4)
	for _, value := range []string{
		engine.FindText(card, bingVideosSourceXPath),
		engine.FindText(card, bingVideosChannelXPath),
		views,
		date,
	} {
		if v := engine.CleanSpace(value); v != "" && !containsString(parts, v) {
			parts = append(parts, v)
		}
	}
	return bingVideosClip(strings.Join(parts, " · "), bingVideosContentLimit)
}

// bingVideosMetadata keeps the structured fields a video card can show.
func bingVideosMetadata(card *html.Node, views string) map[string]string {
	meta := map[string]string{}
	if v := engine.FindText(card, bingVideosSourceXPath); v != "" {
		meta["source"] = v
	}
	if v := engine.FindText(card, bingVideosChannelXPath); v != "" {
		meta["channel"] = v
	}
	if v := engine.FindText(card, bingVideosDurationXPath); v != "" {
		meta["length"] = v
	}
	if v := engine.CleanSpace(views); v != "" {
		meta["views"] = v
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// containsString reports whether list already holds value; the source and the
// channel are often the same word ("YouTube").
func containsString(list []string, value string) bool {
	for _, v := range list {
		if v == value {
			return true
		}
	}
	return false
}

// bingVideosClip bounds a snippet to a whole number of runes, cutting at a word
// boundary when one is close.
func bingVideosClip(text string, limit int) string {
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
