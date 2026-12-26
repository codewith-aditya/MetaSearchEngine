package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// wikinews searches Wikinews, the free news source: one wiki page per
// published article, written in the same "inverted pyramid" style a newspaper
// uses. It serves the news category and is the only news source in the
// catalogue that answers from a documented JSON API instead of scraped markup.
//
// It keeps wikisource.go's shape — action=query with generator=search, so one
// request returns the hits in relevance order — but reads the article intro
// differently: the first line of a Wikinews intro is the dateline
// ("Thursday, July 28, 2005"), which is the publication date. The engine lifts
// it into PublishedDate and drops it from the snippet, so the line under the
// hit is the article's own opening sentence rather than a date the UI already
// shows.
//
// The wiki is pinned to en.wikinews.org: Wikinews exists in about thirty
// languages, but deciding which subdomains resolve needs a verified table, and
// a wrong host answers NXDOMAIN and fails the whole query. A `language` entry
// in the settings is honoured, so an operator can point it at de.wikinews.org
// deliberately.
type wikinews struct{ *engine.Base }

const (
	// wikinewsUA is the identity Wikimedia's robot policy asks for. The
	// browser user agents netx rotates get HTTP 429 ("We suspect this request
	// is automated") from the Wikimedia edge; a descriptive agent with a
	// version is served normally (measured on 2026-12-27: browser 429, this
	// 200, and a burst of ~60 API calls hit 429 even with this agent, so one
	// request per query is the budget the engine sticks to).
	wikinewsUA = "metasucherengine/0.1 (metasearch)"
	// wikinewsPageSize is the number of hits requested per page.
	wikinewsPageSize = 10
	// wikinewsExtractChars is the intro length requested from the API. It
	// overshoots the display budget slightly, so the parser can cut the
	// snippet on a word boundary instead of mid-word.
	wikinewsExtractChars = 320
	// wikinewsSnippetChars is the display budget: the API can answer with a
	// few characters more than exchars, so the parser clips.
	wikinewsSnippetChars = 300
)

func init() {
	engine.Register("wikinews", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newWikinewsEngine(cfg), nil
	})
}

// newWikinewsEngine builds the engine with its default metadata. The test calls
// it directly so it asserts the same Info the registry serves.
func newWikinewsEngine(cfg config.EngineConfig) *wikinews {
	return &wikinews{Base: engine.NewBase(cfg, engine.Info{
		Name:       "wikinews",
		Key:        "wikinews",
		Shortcut:   "wk",
		Categories: engine.JoinCategories(models.CategoryNews),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

// wikinewsAnswer is the subset of the MediaWiki answer the engine reads.
type wikinewsAnswer struct {
	Query struct {
		Pages []wikinewsPage `json:"pages"`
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

// wikinewsPage is one hit: the headline, the intro, the canonical URL and the
// lead image when the article has one.
type wikinewsPage struct {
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

// host is the wiki the engine talks to. Wikinews' language editions are not
// compiled in (see the type comment), so this is English unless the settings
// pin another edition.
func (w *wikinews) host() string {
	if lang := strings.TrimSpace(w.Config().Language); lang != "" {
		return wikinewsHost(lang)
	}
	if lang := strings.TrimSpace(w.Config().ExtraStr("language", "")); lang != "" {
		return wikinewsHost(lang)
	}
	return "en"
}

// wikinewsHost turns a `language: xx` entry into a subdomain, or "" when the
// value cannot be one. Only a plain 2–3 letter tag quoted at the operator is
// accepted: everything else falls back to the English wiki rather than building
// a host that cannot resolve.
func wikinewsHost(language string) string {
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

func (w *wikinews) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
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
	args.Set("gsrlimit", fmt.Sprint(wikinewsPageSize))
	args.Set("gsroffset", fmt.Sprint((page-1)*wikinewsPageSize))
	args.Set("prop", "extracts|pageimages|info|description")
	args.Set("inprop", "url")
	args.Set("exintro", "1")
	args.Set("explaintext", "1")
	args.Set("exchars", fmt.Sprint(wikinewsExtractChars))
	args.Set("piprop", "thumbnail")
	args.Set("pithumbsize", "300")
	args.Set("redirects", "1")

	u := fmt.Sprintf("https://%s.wikinews.org/w/api.php?%s", w.host(), args.Encode())
	req := netx.NewRequest(http.MethodGet, u)
	req.SetHeader("User-Agent", wikinewsUA)
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (w *wikinews) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer wikinewsAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("wikinews: parse error: %w", err)
	}
	if answer.Error != nil {
		return nil, fmt.Errorf("wikinews: %s: %s", answer.Error.Code, engine.CleanSpace(answer.Error.Info))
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
		link := engine.FirstNonEmpty(wikimediaCleanURL(page.FullURL), wikinewsPageURL(host, title))
		if link == "" {
			continue
		}
		content, published := wikinewsSnippet(page)
		res := models.Result{
			URL:           link,
			Title:         title,
			Content:       content,
			PublishedDate: published,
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

// wikinewsPageURL builds the canonical wiki URL for a headline. inprop=url
// normally supplies fullurl, so this is only the fallback that keeps a hit with
// a missing field instead of dropping it.
func wikinewsPageURL(host, title string) string {
	host = strings.TrimSpace(host)
	if host == "" || title == "" {
		return ""
	}
	u := url.URL{
		Scheme: "https",
		Host:   host + ".wikinews.org",
		Path:   "/wiki/" + strings.ReplaceAll(title, " ", "_"),
	}
	return u.String()
}

// wikinewsSnippet builds the line under a hit: the intro with its dateline
// removed, then the Wikibase description, then a literal label. The dateline is
// also returned, because it is the article's publication date and the only date
// the API exposes.
func wikinewsSnippet(page wikinewsPage) (string, *time.Time) {
	intro, published := wikinewsIntro(page.Extract)
	if content := wikinewsClip(engine.CleanSpace(intro), wikinewsSnippetChars); content != "" {
		return content, published
	}
	if desc := wikinewsClip(engine.CleanSpace(page.Description), wikinewsSnippetChars); desc != "" {
		return desc, published
	}
	return "Wikinews article", published
}

// wikinewsIntro splits the dateline off a Wikinews intro. The API returns the
// rendered first paragraph, so the date is the first line and the article's
// opening sentence follows it:
//
//	"Thursday, July 28, 2005\n \nThe United States, China, ..."
//
// A page whose intro starts with anything else (an image, a template, plain
// prose) is returned unchanged and without a date; nothing is invented.
func wikinewsIntro(extract string) (string, *time.Time) {
	if head, rest, found := strings.Cut(extract, "\n"); found {
		if published := wikinewsParseDateline(head); published != nil {
			return strings.TrimSpace(rest), published
		}
		return extract, nil
	}
	// A page whose whole intro is the dateline still carries its date.
	if published := wikinewsParseDateline(extract); published != nil {
		return "", published
	}
	return extract, nil
}

// wikinewsDatelineLayouts are the dateline shapes Wikinews publishes. The
// weekday form is what the site renders; the short form appears on stories
// imported from other editions.
var wikinewsDatelineLayouts = []string{
	"Monday, January 2, 2006",
	"January 2, 2006",
}

// wikinewsParseDateline turns a dateline into a date, or nil when the line is
// not one.
func wikinewsParseDateline(line string) *time.Time {
	line = engine.CleanSpace(line)
	if line == "" {
		return nil
	}
	for _, layout := range wikinewsDatelineLayouts {
		if t, err := time.Parse(layout, line); err == nil {
			utc := t.UTC()
			return &utc
		}
	}
	return nil
}

// wikinewsClip trims s to at most max runes, marking the cut with an ellipsis.
// The ellipsis is counted, so the result never exceeds max. Counting runes
// keeps the cut on a character boundary, which byte slicing breaks for the
// non-Latin scripts Wikinews serves.
func wikinewsClip(s string, max int) string {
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
