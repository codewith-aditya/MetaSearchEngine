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

// pixiv searches Pixiv, the Japanese illustration platform where most fan and
// original art of the last decade was published. The results grid is a React
// component, but the data comes from a JSON endpoint the site calls on every
// keystroke:
//
//	GET /ajax/search/artworks/<word>?word=<word>&p=<n>&order=date_d&mode=all&s_mode=s_tag_full&type=all&lang=en
//
// It answers 200 with {error, message, body:{illustManga:{data[], total,
// lastPage}, popular, relatedTags, ...}} and needs a Referer from the site —
// without one the request is treated as a hotlink (verified 2026-12-27). The
// word is repeated in the path and in the `word` parameter; `p` is the 1-based
// page and `lastPage` says how deep the query goes (10 for "castle").
//
// Every record already carries the title, the artist, the tags, the thumbnail
// URL (i.pximg.net) and the id needed to build the artwork link, so no HTML is
// scraped. Records flagged `xRestrict` are dropped: the images category is
// served to every client.
type pixiv struct{ *engine.Base }

const (
	// pixivSearchURL is the search endpoint; the query is appended as a path
	// segment.
	pixivSearchURL = "https://www.pixiv.net/ajax/search/artworks/"
	// pixivSiteURL is the site root, used for the Referer and the result links.
	pixivSiteURL = "https://www.pixiv.net"
	// pixivMaxPage caps paging at the depth the endpoint exposes.
	pixivMaxPage = 10
	// pixivSnippetRunes is the display budget, ellipsis included.
	pixivSnippetRunes = 300
)

func init() {
	engine.Register("pixiv", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newPixivEngine(cfg), nil
	})
}

// newPixivEngine builds the engine with its default metadata.
func newPixivEngine(cfg config.EngineConfig) *pixiv {
	return &pixiv{Base: engine.NewBase(cfg, engine.Info{
		Name:       "pixiv",
		Key:        "pixiv",
		Shortcut:   "px",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     true,
		MaxPage:    pixivMaxPage,
		Weight:     1.0,
	})}
}

// pixivSearch is the response envelope. `error` is a boolean even though the
// HTTP status is 200 for a rejected query.
type pixivSearch struct {
	Error   bool      `json:"error"`
	Message string    `json:"message"`
	Body    pixivBody `json:"body"`
}

// pixivBody groups the three result lists; only illustManga is read, because
// it holds both illustrations and manga.
type pixivBody struct {
	IllustManga pixivIllustManga `json:"illustManga"`
}

// pixivIllustManga is the illustration list plus its paging envelope.
type pixivIllustManga struct {
	Data     []pixivArtwork `json:"data"`
	Total    int            `json:"total"`
	LastPage int            `json:"lastPage"`
}

// pixivArtwork is one illustration. `xRestrict` is 1 for R-18 and 2 for R-18G;
// `illustType` is 0 for an illustration, 1 for manga and 2 for an ugoira
// animation.
type pixivArtwork struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	URL         string   `json:"url"`
	Alt         string   `json:"alt"`
	Tags        []string `json:"tags"`
	UserID      string   `json:"userId"`
	UserName    string   `json:"userName"`
	IllustType  int      `json:"illustType"`
	XRestrict   int      `json:"xRestrict"`
	PageCount   int      `json:"pageCount"`
	Width       int      `json:"width"`
	Height      int      `json:"height"`
}

func (p *pixiv) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := p.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("word", q.Query)
	// Newest first keeps the list stable and recent; the relevance order is
	// the `popular` block, which is a different (fixed) list.
	args.Set("order", "date_d")
	args.Set("mode", "all")
	args.Set("p", strconv.Itoa(page))
	args.Set("s_mode", "s_tag_full")
	args.Set("type", "all")
	args.Set("lang", "en")

	req := netx.NewRequest(http.MethodGet, pixivSearchURL+url.PathEscape(q.Query)+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	// The endpoint rejects requests without a site Referer.
	req.SetHeader("Referer", pixivSiteURL+"/tags/"+url.PathEscape(q.Query))
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	return req, nil
}

func (p *pixiv) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var payload pixivSearch
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("pixiv: decode response: %w", err)
	}
	if payload.Error {
		return nil, fmt.Errorf("pixiv: %s", engine.CleanSpace(payload.Message))
	}

	out := &engine.Results{}
	for _, artwork := range payload.Body.IllustManga.Data {
		if artwork.XRestrict > 0 {
			continue
		}
		id := engine.CleanSpace(artwork.ID)
		title := engine.CleanSpace(artwork.Title)
		imgSrc := engine.AbsURL(pixivSiteURL, artwork.URL)
		if id == "" || title == "" || imgSrc == "" {
			continue
		}

		out.Add(p.Info().Name, models.Result{
			URL:          pixivSiteURL + "/artworks/" + id,
			Title:        title,
			Content:      pixivClip(pixivContent(artwork), pixivSnippetRunes),
			ImgSrc:       imgSrc,
			ThumbnailSrc: imgSrc,
			Metadata:     pixivMetaFields(artwork),
		})
	}

	return out, nil
}

// pixivContent prefers the caption and falls back to the tag list, which the
// site also shows above the artwork.
func pixivContent(a pixivArtwork) string {
	parts := make([]string, 0, 4)
	if description := engine.CleanSpace(a.Description); description != "" {
		parts = append(parts, description)
	} else if tags := pixivTags(a.Tags); tags != "" {
		parts = append(parts, tags)
	}
	if author := engine.CleanSpace(a.UserName); author != "" {
		parts = append(parts, "by "+author)
	}
	if kind := pixivKind(a.IllustType); kind != "" {
		parts = append(parts, kind)
	}
	if a.PageCount > 1 {
		parts = append(parts, strconv.Itoa(a.PageCount)+" pages")
	}
	return strings.Join(parts, " · ")
}

// pixivTags joins the tag list, newest limit kept small so the snippet stays
// readable.
func pixivTags(tags []string) string {
	clean := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = engine.CleanSpace(tag)
		if tag == "" || containsString(clean, tag) {
			continue
		}
		clean = append(clean, tag)
		if len(clean) == 6 {
			break
		}
	}
	return strings.Join(clean, ", ")
}

// pixivKind maps illustType onto a word.
func pixivKind(illustType int) string {
	switch illustType {
	case 0:
		return "illustration"
	case 1:
		return "manga"
	case 2:
		return "ugoira animation"
	}
	return ""
}

// pixivMetaFields exposes the artist and the media kind.
func pixivMetaFields(a pixivArtwork) map[string]string {
	meta := map[string]string{}
	if author := engine.CleanSpace(a.UserName); author != "" {
		meta["author"] = author
	}
	if id := engine.CleanSpace(a.UserID); id != "" {
		meta["author_id"] = id
	}
	if kind := pixivKind(a.IllustType); kind != "" {
		meta["kind"] = kind
	}
	if tags := pixivTags(a.Tags); tags != "" {
		meta["tags"] = tags
	}
	return meta
}

// pixivClip caps a snippet at max runes, ellipsis included.
func pixivClip(s string, max int) string {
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
