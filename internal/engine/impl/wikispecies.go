package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// wikispecies searches Wikispecies, the taxonomic directory of every kingdom of
// life: one page per taxon, from Panthera down to a subspecies.
//
// It keeps wikipedia.go's shape — action=query with generator=search plus
// prop=extracts|pageimages|info|description — with one difference that matters:
// a taxon page opens with a template (taxobox, navbox) rather than prose, so
// TextExtracts returns nothing and prop=extracts is always empty here. The
// Wikibase one-liner the same request asks for ("genus of mammals", "species of
// ginkgo tree") is what carries the snippet, and prop=pageimages supplies the
// taxon's lead photograph. A page with neither is dropped instead of being
// shown as a bare Latin name.
//
// Unlike the other Wikimedia engines in this package there is no language
// subdomain to pick: species.wikimedia.org is a single wiki.
type wikispecies struct{ *engine.Base }

const (
	// wikispeciesUA is the identity Wikimedia's robot policy asks for. The
	// browser user agents netx rotates get HTTP 429 from the Wikimedia edge; a
	// descriptive agent with a version is served normally.
	wikispeciesUA = "metasucherengine/0.1 (metasearch)"
	// wikispeciesAPI is the single MediaWiki endpoint of the project; it is not
	// language dependent.
	wikispeciesAPI = "https://species.wikimedia.org/w/api.php"
	// wikispeciesPageSize is the number of hits requested per page.
	wikispeciesPageSize = 10
	// wikispeciesExtractChars is the intro length requested from the API. It is
	// kept even though taxa rarely have one: a page that does start with prose
	// should show it.
	wikispeciesExtractChars = 300
	// wikispeciesSnippetRunes is the display budget, ellipsis included.
	wikispeciesSnippetRunes = 300
)

func init() {
	engine.Register("wikispecies", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newWikispeciesEngine(cfg), nil
	})
}

// newWikispeciesEngine builds the engine with its default metadata. The test
// calls it directly so it asserts the same Info the registry serves.
func newWikispeciesEngine(cfg config.EngineConfig) *wikispecies {
	return &wikispecies{Base: engine.NewBase(cfg, engine.Info{
		Name:       "wikispecies",
		Key:        "wikispecies",
		Shortcut:   "wsp",
		Categories: engine.JoinCategories(models.CategoryGeneral, models.CategoryScience),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

// wikispeciesAnswer is the subset of the MediaWiki answer this engine reads.
type wikispeciesAnswer struct {
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
	Query struct {
		Pages []wikispeciesPage `json:"pages"`
	} `json:"query"`
}

// wikispeciesPage is one taxon.
type wikispeciesPage struct {
	Title       string `json:"title"`
	Index       int    `json:"index"`
	Extract     string `json:"extract"`
	Description string `json:"description"`
	FullURL     string `json:"fullurl"`
	Thumbnail   *struct {
		Source string `json:"source"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	} `json:"thumbnail"`
}

func (w *wikispecies) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}

	args := url.Values{}
	args.Set("action", "query")
	args.Set("format", "json")
	args.Set("formatversion", "2")
	args.Set("generator", "search")
	args.Set("gsrsearch", q.Query)
	args.Set("gsrlimit", fmt.Sprint(wikispeciesPageSize))
	args.Set("gsroffset", fmt.Sprint((page-1)*wikispeciesPageSize))
	args.Set("prop", "extracts|pageimages|info|description")
	args.Set("inprop", "url")
	args.Set("exintro", "1")
	args.Set("explaintext", "1")
	args.Set("exchars", fmt.Sprint(wikispeciesExtractChars))
	args.Set("piprop", "thumbnail")
	args.Set("pithumbsize", "300")
	args.Set("redirects", "1")

	req := netx.NewRequest(http.MethodGet, wikispeciesAPI+"?"+args.Encode())
	req.SetHeader("User-Agent", wikispeciesUA)
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (w *wikispecies) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer wikispeciesAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("wikispecies: parse error: %w", err)
	}
	if answer.Error != nil {
		return nil, fmt.Errorf("wikispecies: %s: %s", answer.Error.Code, engine.CleanSpace(answer.Error.Info))
	}

	pages := answer.Query.Pages
	// A generator does not guarantee the order of the pages it returns.
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].Index < pages[j].Index })

	out := &engine.Results{}
	for _, page := range pages {
		title := engine.CleanSpace(page.Title)
		snippet := wikispeciesSnippet(page)
		if title == "" || snippet == "" {
			continue
		}
		link := engine.FirstNonEmpty(wikimediaCleanURL(page.FullURL), wikispeciesPageURL(title))
		if link == "" {
			continue
		}

		res := models.Result{URL: link, Title: title, Content: snippet}
		if page.Thumbnail != nil {
			if thumb := wikimediaCleanURL(page.Thumbnail.Source); thumb != "" {
				res.ThumbnailSrc = thumb
				res.ImgSrc = thumb
			}
		}
		out.Add(w.Info().Name, res)
	}

	return out, nil
}

// wikispeciesPageURL builds the canonical wiki URL for a taxon. inprop=url
// normally supplies fullurl, so this is only the fallback that keeps a hit with
// a missing field instead of dropping it.
func wikispeciesPageURL(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	u := url.URL{
		Scheme: "https",
		Host:   "species.wikimedia.org",
		Path:   "/wiki/" + strings.ReplaceAll(title, " ", "_"),
	}
	return u.String()
}

// wikispeciesSnippet is the line under a taxon: the intro extract when a page
// has one, otherwise the Wikibase description. Both are text the API returned.
func wikispeciesSnippet(page wikispeciesPage) string {
	if intro := wikispeciesClip(page.Extract); intro != "" {
		return intro
	}
	return wikispeciesClip(page.Description)
}

// wikispeciesClip truncates s to the display budget, marking the cut.
func wikispeciesClip(s string) string {
	s = engine.CleanSpace(s)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= wikispeciesSnippetRunes {
		return s
	}
	// The ellipsis counts against the budget, so a snippet never exceeds it.
	return strings.TrimSpace(string(runes[:wikispeciesSnippetRunes-1])) + "…"
}
