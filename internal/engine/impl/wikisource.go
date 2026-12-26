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

// wikisource searches Wikisource, the library of transcribed and proofread
// texts (novels, poetry, legal documents, scripture) with a page per chapter.
//
// It keeps wikipedia.go's shape — action=query with generator=search plus
// prop=extracts|pageimages|info, so intros, thumbnails and absolute URLs arrive
// in one request — and adds prop=description, the Wikibase one-liner ("1813
// novel by Jane Austen"). That extra field matters here: Wikisource keeps most
// works as subpages whose intro expansion is empty, because the page starts
// with a header template rather than prose, so without it most hits would carry
// no snippet at all.
//
// The wiki is language-aware: the host is <lang>.wikisource.org, so `:de`
// searches the German library and an unknown language falls back to English
// instead of building a host that cannot resolve.
type wikisource struct{ *engine.Base }

const (
	// wikisourceUA is the identity Wikimedia's robot policy asks for. The
	// browser user agents netx rotates get HTTP 429 ("We suspect this request
	// is automated") from the Wikimedia edge; a descriptive agent with a version
	// is served normally (re-measured on 2026-12-27: browser 429, this 200).
	wikisourceUA = "metasucherengine/0.1 (metasearch)"
	// wikisourcePageSize is the number of hits requested per page.
	wikisourcePageSize = 10
	// wikisourceExtractChars is the intro length requested from the API. It is
	// allowed to overshoot slightly to close a sentence.
	wikisourceExtractChars = 300
	// wikisourceSnippetChars is the display budget: the API can return a few
	// characters more than exchars, so the parser clips.
	wikisourceSnippetChars = 320
)

func init() {
	engine.Register("wikisource", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newWikisourceEngine(cfg), nil
	})
}

// newWikisourceEngine builds the engine with its default metadata. The test
// calls it directly so it asserts the same Info the registry serves.
func newWikisourceEngine(cfg config.EngineConfig) *wikisource {
	return &wikisource{Base: engine.NewBase(cfg, engine.Info{
		Name:       "wikisource",
		Key:        "wikisource",
		Shortcut:   "ws",
		Categories: engine.JoinCategories(models.CategoryGeneral, models.CategoryFiles),
		Paging:     true,
		MaxPage:    10,
		Language:   true,
		Weight:     1.0,
	})}
}

// wikisourceHost resolves the query language to the Wikisource subdomain. It is
// deliberately a separate function from wikipedia.go's wikiHost(): engine files
// stay self-contained, and the tag rules here are the conservative ones — a
// region or script variant collapses to its base language ("en-GB" and
// "zh-hans" have no subdomain of their own), and anything that is not a plain
// 2–3 letter tag falls back to "en" rather than producing a host that cannot
// resolve. Long family codes such as "zh-min-nan" therefore land on their base
// wiki.
func wikisourceHost(language string) string {
	lang := strings.ToLower(strings.TrimSpace(language))
	lang = strings.ReplaceAll(lang, "_", "-")
	switch lang {
	case "", "auto", "all":
		return "en"
	}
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

// wikisourceAnswer is the subset of the MediaWiki answer the engine reads.
type wikisourceAnswer struct {
	Query struct {
		Pages []wikisourcePage `json:"pages"`
	} `json:"query"`
	// Error is how the API reports a refused search (HTTP 200 with an error
	// document), for instance cirrussearch-too-busy-error. Returning it as an
	// error keeps it in unresponsive_engines instead of looking like an empty
	// result list.
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
}

// wikisourcePage is one hit: the title, the intro, the Wikibase description,
// the canonical URL and the thumbnail when the page has an image.
type wikisourcePage struct {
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

// pinnedHost returns the wiki a `language: xx` entry pins, or "" when the
// settings leave the language to the query. Both carriers are honoured: the
// typed field, which is how settings.yml unmarshals a `language` key, and Extra,
// which is how wikipedia.go looks for it.
func (w *wikisource) pinnedHost() string {
	if lang := strings.TrimSpace(w.Config().Language); lang != "" {
		return wikisourceHost(lang)
	}
	if lang := strings.TrimSpace(w.Config().ExtraStr("language", "")); lang != "" {
		return wikisourceHost(lang)
	}
	return ""
}

// host resolves the wiki the engine talks to, honouring a pinned language
// before the query language.
func (w *wikisource) host(q *models.SearchQuery) string {
	if pinned := w.pinnedHost(); pinned != "" {
		return pinned
	}
	if q == nil {
		return wikisourceHost("")
	}
	return wikisourceHost(q.Language)
}

func (w *wikisource) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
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
	args.Set("gsrlimit", fmt.Sprint(wikisourcePageSize))
	args.Set("gsroffset", fmt.Sprint((page-1)*wikisourcePageSize))
	args.Set("prop", "extracts|pageimages|info|description")
	args.Set("inprop", "url")
	args.Set("exintro", "1")
	args.Set("explaintext", "1")
	args.Set("exchars", fmt.Sprint(wikisourceExtractChars))
	args.Set("piprop", "thumbnail")
	args.Set("pithumbsize", "300")
	args.Set("redirects", "1")

	u := fmt.Sprintf("https://%s.wikisource.org/w/api.php?%s", w.host(q), args.Encode())
	req := netx.NewRequest(http.MethodGet, u)
	req.SetHeader("User-Agent", wikisourceUA)
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (w *wikisource) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer wikisourceAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("wikisource: parse error: %w", err)
	}
	if answer.Error != nil {
		return nil, fmt.Errorf("wikisource: %s: %s", answer.Error.Code, engine.CleanSpace(answer.Error.Info))
	}

	pages := answer.Query.Pages
	// A generator does not guarantee the order of the pages it returns.
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].Index < pages[j].Index })

	host := w.host(q)
	out := &engine.Results{}
	for _, page := range pages {
		title := engine.CleanSpace(page.Title)
		if title == "" {
			continue
		}
		link := engine.FirstNonEmpty(wikimediaCleanURL(page.FullURL), wikisourcePageURL(host, title))
		if link == "" {
			continue
		}
		res := models.Result{
			URL:     link,
			Title:   title,
			Content: wikisourceSnippet(page),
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

// wikisourcePageURL builds the canonical wiki URL for a title. inprop=url
// normally supplies fullurl, so this is only the fallback that keeps a hit with
// a missing field instead of dropping it.
func wikisourcePageURL(host, title string) string {
	host = strings.TrimSpace(host)
	if host == "" || title == "" {
		return ""
	}
	u := url.URL{
		Scheme: "https",
		Host:   host + ".wikisource.org",
		Path:   "/wiki/" + strings.ReplaceAll(title, " ", "_"),
	}
	return u.String()
}

// wikisourceSnippet builds the line under a hit. The intro extract comes first;
// when it is empty the Wikibase description is used, and for a chapter subpage
// ("Pride and Prejudice (1817)/Chapter 1") a line derived from the title. None
// of these invent prose: every fallback is metadata the API returned or a
// literal rearrangement of the title.
func wikisourceSnippet(page wikisourcePage) string {
	if intro := wikimediaClip(engine.CleanSpace(page.Extract), wikisourceSnippetChars); intro != "" {
		return intro
	}
	if desc := wikimediaClip(engine.CleanSpace(page.Description), wikisourceSnippetChars); desc != "" {
		return desc
	}
	if parent, leaf, found := strings.Cut(page.Title, "/"); found {
		parent, leaf = engine.CleanSpace(parent), engine.CleanSpace(leaf)
		if parent != "" && leaf != "" {
			return leaf + " of " + parent
		}
	}
	return "Wikisource page"
}
