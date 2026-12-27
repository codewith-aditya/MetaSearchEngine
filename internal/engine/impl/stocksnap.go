package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// stocksnap searches StockSnap, a CC0 stock photo library: the whole catalogue
// may be used commercially without attribution. The search page is server
// rendered, one card per photo:
//
//	<div class="photo-grid-item">
//	  <a href="/photo/architecture-stone-BZABQRQQRX" class="photo-grid-preview">
//	    <img src="https://cdn.stocksnap.io/img-thumbs/280h/architecture-stone_BZABQRQQRX.jpg"
//	         alt="Free architecture stone stock photo"/>
//	  <div class="photo-grid-details">
//	    <span class="related-keywords"><a href="/search/architecture">architecture</a> …
//	    <ul class="stats"><li class="views"><i class="fa fa-eye"></i>1.6k</li> …
//
// Two card shapes share the class: the editorial photos are `div` cards and the
// Shutterstock placements are `a` cards with an extra `sponsored` class. The
// parser selects `div` cards only, so the ads never reach the results.
//
// The card image is the 280px-high render and the CDN also serves a 960px-wide
// variant under the same name — the pattern the photo page itself puts in
// og:image. ImgSrc therefore points at /img-thumbs/960w/ while the card's own
// render stays the thumbnail (both verified 200 on 2026-12-27).
//
// Paging is off: `?page=2` returns the same 40 cards as page one (verified
// 2026-12-27), so the engine stays on the first page.
type stocksnap struct{ *engine.Base }

const (
	// stocksnapSearchURL is the search route; the query is a path segment.
	stocksnapSearchURL = "https://stocksnap.io/search/"
	// stocksnapSiteURL is the site root, used to resolve the card links.
	stocksnapSiteURL = "https://stocksnap.io"
	// stocksnapThumbSegment and stocksnapLargeSegment are the CDN size
	// segments; swapping the first for the second yields the 960px render.
	stocksnapThumbSegment = "/img-thumbs/280h/"
	stocksnapLargeSegment = "/img-thumbs/960w/"
	// stocksnapPhotoPrefix is the link prefix of a real photo card.
	stocksnapPhotoPrefix = "/photo/"
	// stocksnapIDLen is the length of the trailing CDN id in a photo slug
	// ("architecture-stone-BZABQRQQRX").
	stocksnapIDLen = 10
	// stocksnapSnippetRunes is the display budget, ellipsis included.
	stocksnapSnippetRunes = 300
	// stocksnapCardXPath selects the editorial cards only; the sponsored ones
	// are anchors, not divs.
	stocksnapCardXPath = `//div[contains(concat(" ", normalize-space(@class), " "), " photo-grid-item ")]`
)

func init() {
	engine.Register("stocksnap", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newStocksnapEngine(cfg), nil
	})
}

// newStocksnapEngine builds the engine with its default metadata.
func newStocksnapEngine(cfg config.EngineConfig) *stocksnap {
	return &stocksnap{Base: engine.NewBase(cfg, engine.Info{
		Name:       "stocksnap",
		Key:        "stocksnap",
		Shortcut:   "snp",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

func (s *stocksnap) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	req := netx.NewRequest(http.MethodGet, stocksnapSearchURL+url.PathEscape(q.Query))
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (s *stocksnap) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("stocksnap: parse error, empty document")
	}

	out := &engine.Results{}
	for _, card := range engine.Find(doc, stocksnapCardXPath) {
		link := engine.FindOne(card, `.//a[contains(concat(" ", normalize-space(@class), " "), " photo-grid-preview ")]`)
		href := engine.Attr(link, "href")
		if !strings.HasPrefix(href, stocksnapPhotoPrefix) {
			continue
		}
		img := engine.FindOne(card, `.//img`)
		pageURL := engine.AbsURL(stocksnapSiteURL, href)
		thumb := engine.AbsURL(stocksnapSiteURL, engine.Attr(img, "src"))
		title := engine.CleanSpace(engine.FirstNonEmpty(
			stocksnapTitle(engine.Attr(img, "alt")),
			stocksnapHumanize(stocksnapSlug(href)),
		))
		if pageURL == "" || title == "" {
			continue
		}

		keywords := stocksnapKeywords(card)
		views := engine.FindText(card, `.//li[contains(concat(" ", normalize-space(@class), " "), " views ")]`)
		downloads := engine.FindText(card, `.//li[contains(concat(" ", normalize-space(@class), " "), " downloads ")]`)

		out.Add(s.Info().Name, models.Result{
			URL:          pageURL,
			Title:        title,
			Content:      stocksnapClip(stocksnapContent(keywords, views, downloads), stocksnapSnippetRunes),
			ImgSrc:       stocksnapLargeURL(thumb),
			ThumbnailSrc: thumb,
			Metadata:     stocksnapMetaFields(href, keywords, views, downloads),
		})
	}

	return out, nil
}

// stocksnapTitle strips the site's alt boilerplate: "Free <words> stock photo"
// becomes "<words>".
func stocksnapTitle(alt string) string {
	alt = engine.CleanSpace(alt)
	alt = strings.TrimPrefix(alt, "Free ")
	alt = strings.TrimSuffix(alt, " stock photo")
	return engine.CleanSpace(alt)
}

// stocksnapSlug turns "/photo/sunset-water-ILVHGCGCL8" into "sunset water".
// The CDN id is separated by either a hyphen or an underscore depending on the
// card, so both are tried.
func stocksnapSlug(href string) string {
	slug := stocksnapSlugOnly(href)
	return strings.ReplaceAll(slug, "-", " ")
}

// stocksnapSlugOnly strips the "/photo/" prefix and the trailing CDN id.
func stocksnapSlugOnly(href string) string {
	slug := strings.TrimPrefix(href, stocksnapPhotoPrefix)
	if i := stocksnapIDSeparator(slug); i > 0 {
		slug = slug[:i]
	}
	return slug
}

// stocksnapIDSeparator returns the index of the separator that starts the
// trailing CDN id, or -1.
func stocksnapIDSeparator(slug string) int {
	i := strings.LastIndexAny(slug, "-_")
	if i <= 0 {
		return -1
	}
	if id := slug[i+1:]; len(id) == stocksnapIDLen && stocksnapIsID(id) {
		return i
	}
	return -1
}

// stocksnapIsID reports whether s looks like the trailing CDN id (uppercase
// letters and digits).
func stocksnapIsID(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}

// stocksnapHumanize title-cases a space separated slug.
func stocksnapHumanize(slug string) string {
	words := strings.Fields(slug)
	for i, word := range words {
		words[i] = strings.ToUpper(word[:1]) + word[1:]
	}
	return strings.Join(words, " ")
}

// stocksnapKeywords collects the related keywords shown under the card.
func stocksnapKeywords(card *html.Node) string {
	tags := make([]string, 0, 4)
	for _, node := range engine.Find(card, `.//span[contains(concat(" ", normalize-space(@class), " "), " related-keywords ")]/a`) {
		if tag := engine.Text(node); tag != "" {
			tags = append(tags, tag)
		}
	}
	return strings.Join(tags, ", ")
}

// stocksnapContent builds "<keywords> · CC0 · 1.6k views · 75 downloads".
func stocksnapContent(keywords, views, downloads string) string {
	parts := make([]string, 0, 4)
	if keywords != "" {
		parts = append(parts, keywords)
	}
	parts = append(parts, "CC0")
	if views != "" {
		parts = append(parts, views+" views")
	}
	if downloads != "" {
		parts = append(parts, downloads+" downloads")
	}
	return strings.Join(parts, " · ")
}

// stocksnapLargeURL swaps the thumbnail segment for the 960px one. It returns
// the input unchanged when the URL does not carry the segment.
func stocksnapLargeURL(thumb string) string {
	if thumb == "" || !strings.Contains(thumb, stocksnapThumbSegment) {
		return thumb
	}
	return strings.Replace(thumb, stocksnapThumbSegment, stocksnapLargeSegment, 1)
}

// stocksnapMetaFields exposes the CDN id and the license.
func stocksnapMetaFields(href, keywords, views, downloads string) map[string]string {
	meta := map[string]string{"license": "CC0"}
	if id := stocksnapPhotoID(href); id != "" {
		meta["photo_id"] = id
	}
	if keywords != "" {
		meta["keywords"] = keywords
	}
	if views != "" {
		meta["views"] = views
	}
	if downloads != "" {
		meta["downloads"] = downloads
	}
	return meta
}

// stocksnapPhotoID returns the trailing CDN id of a photo link.
func stocksnapPhotoID(href string) string {
	slug := strings.TrimPrefix(href, stocksnapPhotoPrefix)
	i := stocksnapIDSeparator(slug)
	if i <= 0 {
		return ""
	}
	return slug[i+1:]
}

// stocksnapClip caps a snippet at max runes, ellipsis included.
func stocksnapClip(s string, max int) string {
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
