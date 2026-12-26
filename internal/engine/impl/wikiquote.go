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

// wikiquote searches Wikiquote, the collection of sourced quotations: a page
// per author, work, film or theme, with one quotable line each.
//
// The request is wikipedia.go's shape — action=query with generator=search plus
// prop=extracts|pageimages|info, which returns the intro, the thumbnail and the
// absolute page URL in one round trip — with prop=description added for the
// Wikibase one-liner ("English playwright and poet (1564–1616)"). Quote pages
// often start with an infobox or a list rather than prose, so the description
// is the fallback snippet that keeps the result list readable.
//
// The wiki is language-aware: the host is <lang>.wikiquote.org, so `:fr`
// searches the French collection and an unknown language falls back to English
// instead of building a host that cannot resolve.
type wikiquote struct{ *engine.Base }

const (
	// wikiquoteUA is the identity Wikimedia's robot policy asks for. The
	// browser user agents netx rotates get HTTP 429 ("We suspect this request
	// is automated") from the Wikimedia edge; a descriptive agent with a version
	// is served normally (measured on this endpoint on 2026-12-27).
	wikiquoteUA = "metasucherengine/0.1 (metasearch)"
	// wikiquotePageSize is the number of hits requested per page.
	wikiquotePageSize = 10
	// wikiquoteExtractChars is the intro length requested from the API. It is
	// allowed to overshoot slightly to close a sentence.
	wikiquoteExtractChars = 300
	// wikiquoteSnippetChars is the display budget: the API can return a few
	// characters more than exchars, so the parser clips.
	wikiquoteSnippetChars = 320
)

func init() {
	engine.Register("wikiquote", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newWikiquoteEngine(cfg), nil
	})
}

// newWikiquoteEngine builds the engine with its default metadata. The test
// calls it directly so it asserts the same Info the registry serves.
func newWikiquoteEngine(cfg config.EngineConfig) *wikiquote {
	return &wikiquote{Base: engine.NewBase(cfg, engine.Info{
		Name:       "wikiquote",
		Key:        "wikiquote",
		Shortcut:   "wq",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Language:   true,
		Weight:     1.0,
	})}
}

// wikiquoteHost resolves the query language to the Wikiquote subdomain. It is
// deliberately a separate function from wikipedia.go's wikiHost(): engine files
// stay self-contained, and the tag rules here are the conservative ones — a
// region or script variant collapses to its base language ("pt-BR" and
// "zh-hans" have no subdomain of their own), and anything that is not a plain
// 2–3 letter tag falls back to "en" rather than producing a host that cannot
// resolve. Long family codes such as "zh-min-nan" therefore land on their base
// wiki.
func wikiquoteHost(language string) string {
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

// wikiquoteAnswer is the subset of the MediaWiki answer the engine reads.
type wikiquoteAnswer struct {
	Query struct {
		Pages []wikiquotePage `json:"pages"`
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

// wikiquotePage is one hit: the title, the intro, the Wikibase description, the
// canonical URL and the thumbnail when the page has an image.
type wikiquotePage struct {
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
func (w *wikiquote) pinnedHost() string {
	if lang := strings.TrimSpace(w.Config().Language); lang != "" {
		return wikiquoteHost(lang)
	}
	if lang := strings.TrimSpace(w.Config().ExtraStr("language", "")); lang != "" {
		return wikiquoteHost(lang)
	}
	return ""
}

// host resolves the wiki the engine talks to, honouring a pinned language
// before the query language.
func (w *wikiquote) host(q *models.SearchQuery) string {
	if pinned := w.pinnedHost(); pinned != "" {
		return pinned
	}
	if q == nil {
		return wikiquoteHost("")
	}
	return wikiquoteHost(q.Language)
}

func (w *wikiquote) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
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
	args.Set("gsrlimit", fmt.Sprint(wikiquotePageSize))
	args.Set("gsroffset", fmt.Sprint((page-1)*wikiquotePageSize))
	args.Set("prop", "extracts|pageimages|info|description")
	args.Set("inprop", "url")
	args.Set("exintro", "1")
	args.Set("explaintext", "1")
	args.Set("exchars", fmt.Sprint(wikiquoteExtractChars))
	args.Set("piprop", "thumbnail")
	args.Set("pithumbsize", "300")
	args.Set("redirects", "1")

	u := fmt.Sprintf("https://%s.wikiquote.org/w/api.php?%s", w.host(q), args.Encode())
	req := netx.NewRequest(http.MethodGet, u)
	req.SetHeader("User-Agent", wikiquoteUA)
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (w *wikiquote) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer wikiquoteAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("wikiquote: parse error: %w", err)
	}
	if answer.Error != nil {
		return nil, fmt.Errorf("wikiquote: %s: %s", answer.Error.Code, engine.CleanSpace(answer.Error.Info))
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
		link := engine.FirstNonEmpty(wikimediaCleanURL(page.FullURL), wikiquotePageURL(host, title))
		if link == "" {
			continue
		}
		res := models.Result{
			URL:     link,
			Title:   title,
			Content: wikiquoteSnippet(page),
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

// wikiquotePageURL builds the canonical wiki URL for a title. inprop=url
// normally supplies fullurl, so this is only the fallback that keeps a hit with
// a missing field instead of dropping it.
func wikiquotePageURL(host, title string) string {
	host = strings.TrimSpace(host)
	if host == "" || title == "" {
		return ""
	}
	u := url.URL{
		Scheme: "https",
		Host:   host + ".wikiquote.org",
		Path:   "/wiki/" + strings.ReplaceAll(title, " ", "_"),
	}
	return u.String()
}

// wikiquoteSnippet builds the line under a hit. The intro extract comes first;
// when it is empty the Wikibase description is used, then a subpage line
// derived from the title ("Hamlet/Act 1" -> "Act 1 of Hamlet"). None of these
// invent prose: every fallback is metadata the API returned or a literal
// rearrangement of the title.
func wikiquoteSnippet(page wikiquotePage) string {
	if intro := wikimediaClip(engine.CleanSpace(page.Extract), wikiquoteSnippetChars); intro != "" {
		return intro
	}
	if desc := wikimediaClip(engine.CleanSpace(page.Description), wikiquoteSnippetChars); desc != "" {
		return desc
	}
	if parent, leaf, found := strings.Cut(page.Title, "/"); found {
		parent, leaf = engine.CleanSpace(parent), engine.CleanSpace(leaf)
		if parent != "" && leaf != "" {
			return leaf + " of " + parent
		}
	}
	return "Wikiquote page"
}
