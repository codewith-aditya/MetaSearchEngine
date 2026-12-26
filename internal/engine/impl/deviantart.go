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

// deviantart searches DeviantArt, the largest gallery of fan art, illustration
// and photography on the web. It extends the images category past stock
// photography: what comes back here is signed artwork with an artist attached.
//
// The search page is a React application, but the first page of results is
// server rendered as plain anchors with the metadata in the accessible label:
//
//	<a href="https://www.deviantart.com/liliiasokolova/art/Sunset-791299122"
//	   aria-label="Sunset by LiliiaSokolova, visual art">
//	  <div data-testid="thumb" typeof="ImageObject" vocab="https://schema.org/">
//	    <img alt="Sunset" src="https://images-wixmp-ed30a86b8c4ca887773594c2.wixmp.com/f/.../w_375,h_280,.../sunset_by_liliiasokolova_dd34ab6-375w.jpg?token=..."/>
//	  </div>
//	</a>
//
// The label is "title by author, kind", which is where the author comes from;
// the image carries the title and the signed thumbnail. Paging is unavailable:
// `?page=2` answers 403 from the CloudFront front end while `?q=` alone
// answers 200, so the engine stays on the first page and says so in Info.
type deviantart struct{ *engine.Base }

const (
	// deviantartBaseURL is the site root; a `base_url` setting overrides it.
	deviantartBaseURL = "https://www.deviantart.com"
	// deviantartSearchPath is the search route.
	deviantartSearchPath = "/search"
	// deviantartSnippetChars is the display budget, ellipsis included.
	deviantartSnippetChars = 300
)

func init() {
	engine.Register("deviantart", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newDeviantArtEngine(cfg), nil
	})
}

// newDeviantArtEngine builds the engine with its default metadata; the test
// calls it directly so it asserts the same Info the registry serves.
func newDeviantArtEngine(cfg config.EngineConfig) *deviantart {
	return &deviantart{Base: engine.NewBase(cfg, engine.Info{
		Name:       "deviantart",
		Key:        "deviantart",
		Shortcut:   "da",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

// baseURL is the site root, honouring a `base_url` setting.
func (d *deviantart) baseURL() string {
	return strings.TrimSuffix(strings.TrimSpace(d.Config().ExtraStr("base_url", deviantartBaseURL)), "/")
}

func (d *deviantart) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	args := url.Values{}
	args.Set("q", q.Query)

	req := netx.NewRequest(http.MethodGet, d.baseURL()+deviantartSearchPath+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (d *deviantart) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("deviantart: parse error, empty document")
	}
	out := &engine.Results{}
	seen := map[string]bool{}

	// Every result is an anchor into /<user>/art/<slug> with the label the page
	// prints for screen readers. The class names next to it are generated, so
	// they are not used.
	for _, anchor := range engine.Find(doc, `//a[@aria-label][contains(@href, "/art/")]`) {
		link := deviantartLink(engine.Attr(anchor, "href"))
		if link == "" || seen[link] {
			continue
		}
		seen[link] = true

		image := engine.FindOne(anchor, `.//img[@src]`)
		title, author, kind := deviantartLabel(engine.Attr(anchor, "aria-label"))
		if alt := engine.CleanSpace(engine.Attr(image, "alt")); alt != "" {
			title = alt
		}
		if title == "" {
			continue
		}

		res := models.Result{
			URL:      link,
			Title:    title,
			Content:  deviantartContent(author, kind),
			Metadata: deviantartMetadata(author, kind),
		}
		if thumb := deviantartImage(engine.Attr(image, "src")); thumb != "" {
			res.ThumbnailSrc = thumb
			res.ImgSrc = thumb
		}
		out.Add(d.Info().Name, res)
	}

	return out, nil
}

// deviantartLink keeps only absolute deviations. The page also links whole
// galleries (https://www.deviantart.com/<user>/art/), which carry no artwork, so
// the path must name something after /art/; and every deviation prints a second
// anchor to its comment thread (/art/<slug>#comments), which is not a deviation
// of its own.
func deviantartLink(raw string) string {
	raw = engine.CleanSpace(raw)
	if !strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "http://") {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.Fragment != "" {
		return ""
	}
	idx := strings.LastIndex(parsed.Path, "/art/")
	if idx < 0 || strings.TrimSpace(parsed.Path[idx+len("/art/"):]) == "" {
		return ""
	}
	return parsed.String()
}

// deviantartImage accepts the signed wixmp thumbnail the page embeds. The token
// in the query string is part of the URL and is kept verbatim.
func deviantartImage(raw string) string {
	raw = strings.TrimSpace(engine.Unescape(raw))
	if strings.HasPrefix(raw, "//") {
		return "https:" + raw
	}
	if strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") {
		return raw
	}
	return ""
}

// deviantartLabel splits the accessible label "title by author, kind" into its
// three parts. Both separators are optional: a label without them still yields
// a title.
func deviantartLabel(label string) (title, author, kind string) {
	rest := engine.CleanSpace(label)
	if idx := strings.LastIndex(rest, ", "); idx > 0 {
		kind = engine.CleanSpace(rest[idx+2:])
		rest = engine.CleanSpace(rest[:idx])
	}
	if idx := strings.LastIndex(rest, " by "); idx > 0 {
		author = engine.CleanSpace(rest[idx+4:])
		rest = engine.CleanSpace(rest[:idx])
	}
	return rest, author, kind
}

// deviantartContent renders "LiliiaSokolova · visual art" for the line under a
// hit.
func deviantartContent(author, kind string) string {
	parts := make([]string, 0, 2)
	if author != "" {
		parts = append(parts, author)
	}
	if kind != "" {
		parts = append(parts, kind)
	}
	if len(parts) == 0 {
		return "DeviantArt artwork"
	}
	return deviantartClip(strings.Join(parts, " · "), deviantartSnippetChars)
}

// deviantartMetadata keeps the structured fields the UI can show later.
func deviantartMetadata(author, kind string) map[string]string {
	meta := map[string]string{}
	if author != "" {
		meta["artist"] = author
	}
	if kind != "" {
		meta["kind"] = kind
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// deviantartClip trims s to at most max runes, marking the cut with an
// ellipsis. The ellipsis is counted, so the result never exceeds max.
func deviantartClip(s string, max int) string {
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
