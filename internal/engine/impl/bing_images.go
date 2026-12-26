package impl

import (
	"context"
	"encoding/json"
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

// bingImages is Bing's image engine.
//
// It talks to /images/async, the fragment endpoint the image grid scrolls in.
// Every result card is an `a.iusc` anchor whose `m` attribute carries a JSON
// blob: `murl` (full image), `turl` (bing thumbnail), `purl` (page the image
// was found on), `t` (title) and `desc`. If that markup ever changes, the
// parser falls back to the rendered `img.mimg` cards, whose detail link keeps
// the full image in the `mediaurl` parameter.
type bingImages struct{ *engine.Base }

const (
	// bingImagesCount is the number of cards the endpoint returns per page and
	// the paging stride of the `first` offset.
	bingImagesCount = 35

	// bingImagesCardXPath selects the anchors that carry the JSON payload.
	// Class tokens are matched with surrounding spaces so a future "iusc-foo"
	// class cannot be picked up by accident.
	bingImagesCardXPath = `//a[contains(concat(" ", normalize-space(@class), " "), " iusc ")][@m]`

	// bingImagesMimgXPath selects the rendered image of a card, used by the
	// fallback parser.
	bingImagesMimgXPath = `.//img[contains(concat(" ", normalize-space(@class), " "), " mimg ")]`

	// bingImagesFallbackXPath selects the result list items of the rendered
	// grid (one image per item).
	bingImagesFallbackXPath = `//li[.//img[contains(concat(" ", normalize-space(@class), " "), " mimg ")]]`
)

func init() {
	engine.Register("bing_images", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &bingImages{Base: engine.NewBase(cfg, engine.Info{
			Name:       "bing_images",
			Key:        "bing_images",
			Shortcut:   "bii",
			Categories: engine.JoinCategories("images"),
			Paging:     true,
			MaxPage:    10,
			TimeRange:  true,
			Weight:     1.0,
		})}, nil
	})
}

// bingImagesTimeRange maps the generic range onto Bing's age filter, which is
// expressed in minutes: qft=+filterui:age-lt10080 means "past 7 days".
var bingImagesTimeRange = map[string]string{
	"day":   "1440",
	"week":  "10080",
	"month": "43200",
	"year":  "525600",
}

func (b *bingImages) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := b.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("first", fmt.Sprint((page-1)*bingImagesCount))
	args.Set("count", fmt.Sprint(bingImagesCount))
	args.Set("mmasync", "1")
	if age := engine.TimeRangeParam(q.TimeRange, bingImagesTimeRange); age != "" {
		args.Set("qft", "+filterui:age-lt"+age)
	}

	req := netx.NewRequest(http.MethodGet, "https://www.bing.com/images/async?"+args.Encode())
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	req.SetHeader("Referer", "https://www.bing.com/images/search?q="+url.QueryEscape(q.Query))
	return req, nil
}

// bingImageMeta is the payload of the `m` attribute of an `a.iusc` card.
type bingImageMeta struct {
	Murl string `json:"murl"`
	Turl string `json:"turl"`
	Purl string `json:"purl"`
	T    string `json:"t"`
	Desc string `json:"desc"`
}

func (b *bingImages) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("bing_images: parse error, empty document")
	}
	out := &engine.Results{}

	for _, card := range engine.Find(doc, bingImagesCardXPath) {
		meta, ok := bingImagePayload(engine.Attr(card, "m"))
		if !ok {
			continue
		}
		img := engine.FindOne(card, bingImagesMimgXPath)

		imgSrc := engine.AbsURL("https://www.bing.com", meta.Murl)
		thumbnail := engine.FirstNonEmpty(
			engine.AbsURL("https://www.bing.com", meta.Turl),
			engine.AbsURL("https://www.bing.com", engine.Attr(img, "src")),
		)
		pageURL := engine.UnwrapBingURL(engine.AbsURL("https://www.bing.com", meta.Purl))
		title := engine.FirstNonEmpty(meta.T, meta.Desc, engine.Attr(img, "alt"))
		if pageURL == "" || imgSrc == "" || title == "" {
			continue
		}

		out.Add(b.Info().Name, models.Result{
			URL:          pageURL,
			Title:        engine.CleanSpace(title),
			Content:      engine.CleanSpace(meta.Desc),
			ImgSrc:       imgSrc,
			ThumbnailSrc: thumbnail,
		})
	}

	if len(out.Results) == 0 {
		b.parseImageCards(doc, out)
	}

	return out, nil
}

// parseImageCards is the fallback for responses without the `m` payload. The
// rendered grid still exposes the thumbnail, the title and, through the detail
// link, the full image as the mediaurl parameter.
func (b *bingImages) parseImageCards(doc *html.Node, out *engine.Results) {
	for _, card := range engine.Find(doc, bingImagesFallbackXPath) {
		img := engine.FindOne(card, bingImagesMimgXPath)
		thumbnail := engine.AbsURL("https://www.bing.com", engine.Attr(img, "src"))

		detail := engine.FindAttr(card, `.//a[contains(concat(" ", normalize-space(@class), " "), " inflnk ")]/@href`)
		if detail == "" {
			detail = engine.FindAttr(card, `(.//a[@href])[1]/@href`)
		}
		detail = engine.AbsURL("https://www.bing.com", detail)

		// The detail page carries the original image as a query parameter.
		imgSrc := ""
		if u, err := url.Parse(detail); err == nil {
			imgSrc = u.Query().Get("mediaurl")
		}
		imgSrc = engine.FirstNonEmpty(imgSrc, engine.Attr(img, "data-src"), thumbnail)

		title := engine.FirstNonEmpty(
			engine.FindAttr(card, `(.//a[@title])[1]/@title`),
			engine.Attr(img, "alt"),
		)
		if detail == "" || imgSrc == "" || title == "" {
			continue
		}

		out.Add(b.Info().Name, models.Result{
			URL:          detail,
			Title:        engine.CleanSpace(title),
			ImgSrc:       imgSrc,
			ThumbnailSrc: thumbnail,
		})
	}
}

// bingImagePayload decodes the JSON blob of a card. net/html has already
// decoded the entities of the attribute, but some responses double escape the
// payload, so the decode is retried on the unescaped value.
func bingImagePayload(raw string) (bingImageMeta, bool) {
	var meta bingImageMeta
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return meta, false
	}
	if err := json.Unmarshal([]byte(raw), &meta); err == nil {
		return meta, true
	}
	if err := json.Unmarshal([]byte(engine.Unescape(raw)), &meta); err != nil {
		return meta, false
	}
	return meta, true
}
