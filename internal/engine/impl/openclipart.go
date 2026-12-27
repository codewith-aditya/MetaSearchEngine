package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// openclipart searches Openclipart, the public-domain clip art library: every
// asset is CC0, so results can be reused without attribution. The search page
// is server rendered, one card per clip:
//
//	<div class="artwork" data-ocal-clip-id="265980"
//	     data-ocal-clip-link="eltz-castle" data-ocal-type="static">
//	  <a href="/detail/265980/eltz-castle">
//	    <picture class="artwork-still">
//	      <img src="/image/200px/265980" alt="Eltz Castle"/>
//	  <span class="artwork-chip-btn artwork-chip-views" aria-label="142 views">
//	    <span class="artwork-chip-count">142</span>
//	  <a class="artwork-chip-download" href="/download/265980"> …
//
// The card id builds a larger render at /image/800px/<id> (verified 200
// 2026-12-27); `#` sizes like 500px answer 302, so 800px is the variant to use
// for ImgSrc while the card's own 200px image stays the thumbnail.
//
// Paging is off: `?query=cat&page=2` returns the first page again byte for byte
// (verified 2026-12-27). The gallery loads more through a signed feed URL that
// only the page's JavaScript has, so the engine stays on page one.
type openclipart struct{ *engine.Base }

const (
	// openclipartSearchURL is the search route.
	openclipartSearchURL = "https://openclipart.org/search/"
	// openclipartSiteURL is the site root.
	openclipartSiteURL = "https://openclipart.org"
	// openclipartImageURL renders a clip at a given pixel size.
	openclipartImageURL = "https://openclipart.org/image/800px/"
	// openclipartSnippetRunes is the display budget, ellipsis included.
	openclipartSnippetRunes = 300
	// openclipartCardXPath selects one clip card; the class is matched as a
	// token so a future "artwork-foo" class cannot be picked up.
	openclipartCardXPath = `//div[contains(concat(" ", normalize-space(@class), " "), " artwork ")][@data-ocal-clip-id]`
)

func init() {
	engine.Register("openclipart", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newOpenclipartEngine(cfg), nil
	})
}

// newOpenclipartEngine builds the engine with its default metadata.
func newOpenclipartEngine(cfg config.EngineConfig) *openclipart {
	return &openclipart{Base: engine.NewBase(cfg, engine.Info{
		Name:       "openclipart",
		Key:        "openclipart",
		Shortcut:   "ocl",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

func (o *openclipart) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	args := url.Values{}
	args.Set("query", q.Query)

	req := netx.NewRequest(http.MethodGet, openclipartSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (o *openclipart) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("openclipart: parse error, empty document")
	}

	out := &engine.Results{}
	for _, card := range engine.Find(doc, openclipartCardXPath) {
		id := engine.CleanSpace(engine.Attr(card, "data-ocal-clip-id"))
		slug := engine.CleanSpace(engine.Attr(card, "data-ocal-clip-link"))
		kind := engine.CleanSpace(engine.Attr(card, "data-ocal-type"))

		img := engine.FindOne(card, `.//img`)
		pageURL := engine.AbsURL(openclipartSiteURL, engine.FindAttr(card, `(.//a[@href])[1]/@href`))
		thumb := engine.AbsURL(openclipartSiteURL, engine.Attr(img, "src"))
		title := engine.CleanSpace(engine.FirstNonEmpty(engine.Attr(img, "alt"), openclipartHumanize(slug)))
		if pageURL == "" || id == "" || title == "" {
			continue
		}

		views := engine.FindText(card, `.//span[contains(concat(" ", normalize-space(@class), " "), " artwork-chip-views ")]//span[contains(concat(" ", normalize-space(@class), " "), " artwork-chip-count ")]`)
		downloads := engine.FindText(card, `.//a[contains(concat(" ", normalize-space(@class), " "), " artwork-chip-download ")]//span[contains(concat(" ", normalize-space(@class), " "), " artwork-chip-count ")]`)

		out.Add(o.Info().Name, models.Result{
			URL:          pageURL,
			Title:        title,
			Content:      openclipartClip(openclipartContent(kind, views, downloads), openclipartSnippetRunes),
			ImgSrc:       openclipartImageURL + url.PathEscape(id),
			ThumbnailSrc: thumb,
			Metadata:     openclipartMetaFields(id, kind, views, downloads),
		})
	}

	return out, nil
}

// openclipartContent builds "CC0 clipart · SVG · 142 views · 1,617 downloads".
func openclipartContent(kind, views, downloads string) string {
	parts := []string{"CC0 clipart", "SVG"}
	if strings.EqualFold(kind, "animation") {
		parts = append(parts, "animation")
	}
	if views != "" {
		parts = append(parts, views+" views")
	}
	if downloads != "" {
		parts = append(parts, downloads+" downloads")
	}
	return strings.Join(parts, " · ")
}

// openclipartHumanize turns the clip slug ("eltz-castle") into a title for the
// rare card whose image has no alt text.
func openclipartHumanize(slug string) string {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return ""
	}
	words := strings.Split(strings.ReplaceAll(slug, "-", " "), " ")
	for i, word := range words {
		if word == "" {
			continue
		}
		words[i] = strings.ToUpper(word[:1]) + word[1:]
	}
	return strings.Join(words, " ")
}

// openclipartMetaFields carries the library facts into the JSON payload.
func openclipartMetaFields(id, kind, views, downloads string) map[string]string {
	meta := map[string]string{"license": "CC0", "format": "SVG"}
	if id != "" {
		meta["clip_id"] = id
	}
	if kind != "" {
		meta["type"] = kind
	}
	if views != "" {
		meta["views"] = views
	}
	if downloads != "" {
		meta["downloads"] = downloads
	}
	return meta
}

// openclipartClip caps a snippet at max runes, ellipsis included.
func openclipartClip(s string, max int) string {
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
