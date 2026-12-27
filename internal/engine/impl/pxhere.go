package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// pxhere searches PxHere, a CC0 stock photo library: the whole catalogue may be
// used commercially without attribution. The search page is server rendered,
// one tile per photo:
//
//	<div class="item">
//	  <div class="item-container">
//	    <a href="/en/photo/506915" class="current-item-photo">
//	      <img alt="beach,sky,sand,building,summer,statue"
//	           src="https://c.pxhere.com/photos/19/36/sandburg_…-506915.jpg!s1"
//	           data-src="https://c.pxhere.com/photos/19/36/sandburg_…-506915.jpg!s2"/>
//	    <div class="item-footer"><span class="item-action">
//	      <a class="ajax-like ml5" href="javascript:" data-id="506915"><em>36</em></a>
//
// The tile carries no caption: the alt text is the comma separated keyword list
// the uploader tagged, which is also what the site itself shows on hover, so it
// becomes the title. `!s1` is the inline render and `!s2` the 2x render, which
// makes ImgSrc the larger of the two without a second request.
//
// Paging works through `?page=<n>`: page 2 answers 200 with a disjoint set
// (verified 2026-12-27), so paging is on.
type pxhere struct{ *engine.Base }

const (
	// pxhereSearchURL is the search route.
	pxhereSearchURL = "https://pxhere.com/en/photos"
	// pxhereSiteURL is the site root.
	pxhereSiteURL = "https://pxhere.com"
	// pxhereMaxPage caps paging at the depth where the grid keeps answering.
	pxhereMaxPage = 10
	// pxhereSnippetRunes is the display budget, ellipsis included.
	pxhereSnippetRunes = 300
	// pxhereCardXPath selects one tile; the anchor inside carries the link and
	// the image.
	pxhereCardXPath = `//div[contains(concat(" ", normalize-space(@class), " "), " item-container ")]`
	// pxhereLinkXPath selects the photo anchor of a tile.
	pxhereLinkXPath = `.//a[contains(concat(" ", normalize-space(@class), " "), " current-item-photo ")]`
)

func init() {
	engine.Register("pxhere", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newPxhereEngine(cfg), nil
	})
}

// newPxhereEngine builds the engine with its default metadata.
func newPxhereEngine(cfg config.EngineConfig) *pxhere {
	return &pxhere{Base: engine.NewBase(cfg, engine.Info{
		Name:       "pxhere",
		Key:        "pxhere",
		Shortcut:   "pxh",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     true,
		MaxPage:    pxhereMaxPage,
		Weight:     1.0,
	})}
}

func (p *pxhere) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := p.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, pxhereSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (p *pxhere) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("pxhere: parse error, empty document")
	}

	out := &engine.Results{}
	for _, card := range engine.Find(doc, pxhereCardXPath) {
		link := engine.FindOne(card, pxhereLinkXPath)
		href := engine.Attr(link, "href")
		if !strings.HasPrefix(href, "/en/photo/") {
			continue
		}
		img := engine.FindOne(link, `.//img`)
		pageURL := engine.AbsURL(pxhereSiteURL, href)
		thumb := engine.AbsURL(pxhereSiteURL, engine.Attr(img, "src"))
		imgSrc := engine.FirstNonEmpty(
			engine.AbsURL(pxhereSiteURL, engine.Attr(img, "data-src")),
			thumb,
		)
		title := engine.CleanSpace(engine.FirstNonEmpty(
			pxhereKeywords(engine.Attr(img, "alt")),
			pxhereHumanize(imgSrc),
		))
		if pageURL == "" || imgSrc == "" || title == "" {
			continue
		}

		likes := engine.FindText(card, `.//a[contains(concat(" ", normalize-space(@class), " "), " ajax-like ")]/em`)
		saves := engine.FindText(card, `.//button[contains(concat(" ", normalize-space(@class), " "), " ajax-collection ")]/em`)

		out.Add(p.Info().Name, models.Result{
			URL:          pageURL,
			Title:        title,
			Content:      pxhereClip(pxhereContent(likes, saves), pxhereSnippetRunes),
			ImgSrc:       imgSrc,
			ThumbnailSrc: thumb,
			Metadata:     pxhereMetaFields(href, likes, saves),
		})
	}

	return out, nil
}

// pxhereKeywords turns the tag list into readable text: "beach,sand,summer"
// becomes "beach, sand, summer".
func pxhereKeywords(alt string) string {
	alt = engine.CleanSpace(alt)
	if alt == "" {
		return ""
	}
	words := strings.Split(alt, ",")
	clean := make([]string, 0, len(words))
	for _, word := range words {
		if word = engine.CleanSpace(word); word != "" {
			clean = append(clean, word)
		}
	}
	return strings.Join(clean, ", ")
}

// pxhereHumanize derives a title from the file name for tiles without alt
// text: "sandburg_art_sand_sculpture-506915.jpg!s2" becomes
// "Sandburg art sand sculpture".
func pxhereHumanize(imgURL string) string {
	if imgURL == "" {
		return ""
	}
	base := path.Base(strings.SplitN(imgURL, "!", 2)[0])
	base = strings.TrimSuffix(base, path.Ext(base))
	if i := strings.LastIndex(base, "-"); i > 0 {
		base = base[:i]
	}
	words := strings.Fields(strings.ReplaceAll(base, "_", " "))
	for i, word := range words {
		words[i] = strings.ToUpper(word[:1]) + word[1:]
	}
	return strings.Join(words, " ")
}

// pxhereContent builds "CC0 photo · 36 likes · 34 saves".
func pxhereContent(likes, saves string) string {
	parts := []string{"CC0 photo"}
	if likes != "" {
		parts = append(parts, likes+" likes")
	}
	if saves != "" {
		parts = append(parts, saves+" saves")
	}
	return strings.Join(parts, " · ")
}

// pxhereMetaFields exposes the photo id and its counters.
func pxhereMetaFields(href, likes, saves string) map[string]string {
	meta := map[string]string{"license": "CC0"}
	if id := strings.TrimPrefix(href, "/en/photo/"); id != "" {
		meta["photo_id"] = id
	}
	if likes != "" {
		meta["likes"] = likes
	}
	if saves != "" {
		meta["saves"] = saves
	}
	return meta
}

// pxhereClip caps a snippet at max runes, ellipsis included.
func pxhereClip(s string, max int) string {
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
