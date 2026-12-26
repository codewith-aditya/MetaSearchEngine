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

// wikiversity searches Wikiversity, the Wikimedia project for learning
// resources: course outlines, lecture notes, exercises, research projects.
//
// It keeps wikisource.go's request shape — action=query with generator=search
// plus prop=extracts|pageimages|info|description, so intros, thumbnails and
// absolute URLs arrive in one call — but its fallback chain differs, because a
// Wikiversity page is usually a subpage of a course ("Machine
// learning/Unsupervised Learning") rather than a standalone work: the intro
// extract comes first, then the Wikibase description, then a line built from
// the title path ("Unsupervised Learning, part of Machine learning"), and only
// then a bare label. Many learning-resource pages start with a navigation
// template, so the extract is empty far more often than on Wikipedia.
//
// The wiki is pinned to en.wikiversity.org: the project exists in about twenty
// languages, but a wrong host is an NXDOMAIN and fails the whole query, so a
// verified edition table is a separate change. A `language` entry in the
// settings is honoured for operators who want de.wikiversity.org.
type wikiversity struct{ *engine.Base }

const (
	// wikiversityUA is the descriptive identity Wikimedia's robot policy asks
	// for; browser user agents get HTTP 429 from the Wikimedia edge.
	wikiversityUA = "metasucherengine/0.1 (metasearch)"
	// wikiversityPageSize is the number of hits requested per page.
	wikiversityPageSize = 10
	// wikiversityExtractChars is the intro length requested from the API. It
	// overshoots the display budget so the parser can cut on a word boundary.
	wikiversityExtractChars = 320
	// wikiversitySnippetChars is the display budget, ellipsis included.
	wikiversitySnippetChars = 300
)

func init() {
	engine.Register("wikiversity", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newWikiversityEngine(cfg), nil
	})
}

// newWikiversityEngine builds the engine with its default metadata. The test
// calls it directly so it asserts the same Info the registry serves.
func newWikiversityEngine(cfg config.EngineConfig) *wikiversity {
	return &wikiversity{Base: engine.NewBase(cfg, engine.Info{
		Name:       "wikiversity",
		Key:        "wikiversity",
		Shortcut:   "wv",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

// wikiversityAnswer is the subset of the MediaWiki answer the engine reads.
type wikiversityAnswer struct {
	Query struct {
		Pages []wikiversityPage `json:"pages"`
	} `json:"query"`
	// Error is how the API reports a refused search (HTTP 200 with an error
	// document); returning it as an error keeps it in unresponsive_engines.
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
}

// wikiversityPage is one hit: the title, the intro, the Wikibase description,
// the canonical URL and the thumbnail when the page has an image.
type wikiversityPage struct {
	PageID      int    `json:"pageid"`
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

// host is the wiki the engine talks to: English unless the settings pin
// another edition.
func (w *wikiversity) host() string {
	if lang := strings.TrimSpace(w.Config().Language); lang != "" {
		return wikiversityHost(lang)
	}
	if lang := strings.TrimSpace(w.Config().ExtraStr("language", "")); lang != "" {
		return wikiversityHost(lang)
	}
	return "en"
}

// wikiversityHost turns a `language: xx` entry into a subdomain, or "en" when
// the value cannot be one. Only a plain 2–3 letter tag quoted at the operator
// is accepted, so a region or script variant collapses to its base language and
// anything else falls back instead of building a host that will not resolve.
func wikiversityHost(language string) string {
	lang := strings.ToLower(strings.TrimSpace(language))
	lang = strings.ReplaceAll(lang, "_", "-")
	if base, _, found := strings.Cut(lang, "-"); found {
		lang = base
	}
	if len(lang) < 2 || len(lang) > 3 {
		return "en"
	}
	for _, r := range lang {
		if r < 'a' || r > 'z' {
			return "en"
		}
	}
	return lang
}

func (w *wikiversity) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := w.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("action", "query")
	args.Set("format", "json")
	args.Set("formatversion", "2")
	args.Set("generator", "search")
	args.Set("gsrsearch", q.Query)
	args.Set("gsrlimit", fmt.Sprint(wikiversityPageSize))
	args.Set("gsroffset", fmt.Sprint((page-1)*wikiversityPageSize))
	args.Set("prop", "extracts|pageimages|info|description")
	args.Set("inprop", "url")
	args.Set("exintro", "1")
	args.Set("explaintext", "1")
	args.Set("exchars", fmt.Sprint(wikiversityExtractChars))
	args.Set("piprop", "thumbnail")
	args.Set("pithumbsize", "300")
	args.Set("redirects", "1")

	u := fmt.Sprintf("https://%s.wikiversity.org/w/api.php?%s", w.host(), args.Encode())
	req := netx.NewRequest(http.MethodGet, u)
	req.SetHeader("User-Agent", wikiversityUA)
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (w *wikiversity) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer wikiversityAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("wikiversity: parse error: %w", err)
	}
	if answer.Error != nil {
		return nil, fmt.Errorf("wikiversity: %s: %s", answer.Error.Code, engine.CleanSpace(answer.Error.Info))
	}

	pages := answer.Query.Pages
	// A generator does not guarantee the order of the pages it returns.
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].Index < pages[j].Index })

	host := w.host()
	out := &engine.Results{}
	for _, page := range pages {
		title := engine.CleanSpace(page.Title)
		if title == "" {
			continue
		}
		link := engine.FirstNonEmpty(wikimediaCleanURL(page.FullURL), wikiversityPageURL(host, title))
		if link == "" {
			continue
		}
		res := models.Result{
			URL:     link,
			Title:   title,
			Content: wikiversitySnippet(page),
		}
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

// wikiversityPageURL builds the canonical wiki URL for a title. inprop=url
// normally supplies fullurl, so this is only the fallback that keeps a hit with
// a missing field instead of dropping it.
func wikiversityPageURL(host, title string) string {
	host = strings.TrimSpace(host)
	if host == "" || title == "" {
		return ""
	}
	u := url.URL{
		Scheme: "https",
		Host:   host + ".wikiversity.org",
		Path:   "/wiki/" + strings.ReplaceAll(title, " ", "_"),
	}
	return u.String()
}

// wikiversitySnippet builds the line under a hit. Every fallback is metadata
// the API returned or a literal rearrangement of the title — no prose is
// invented.
func wikiversitySnippet(page wikiversityPage) string {
	for _, candidate := range []string{page.Extract, page.Description} {
		if text := wikiversityClip(engine.CleanSpace(candidate), wikiversitySnippetChars); text != "" {
			return text
		}
	}
	if line := wikiversitySubpage(page.Title); line != "" {
		return line
	}
	return "Wikiversity page"
}

// wikiversitySubpage turns a course subpage title into a line: "Machine
// learning/Unsupervised Learning" becomes "Unsupervised Learning, part of
// Machine learning". A title without a path returns "".
func wikiversitySubpage(title string) string {
	title = engine.CleanSpace(title)
	parent, leaf, found := strings.Cut(title, "/")
	if !found {
		return ""
	}
	parent, leaf = engine.CleanSpace(parent), engine.CleanSpace(leaf)
	if parent == "" || leaf == "" {
		return ""
	}
	return wikiversityClip(leaf+", part of "+parent, wikiversitySnippetChars)
}

// wikiversityClip trims s to at most max runes, marking the cut with an
// ellipsis. The ellipsis is counted, so the result never exceeds max.
func wikiversityClip(s string, max int) string {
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
