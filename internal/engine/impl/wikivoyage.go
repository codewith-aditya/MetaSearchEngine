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

// wikivoyage searches Wikivoyage, the free travel guide: one page per
// destination, district or phrasebook, each opening with a summary of what the
// place is and why a traveller would go there.
//
// It keeps wikipedia.go's shape — action=query with generator=search plus
// prop=extracts|pageimages|info|description, so intros, lead images and
// absolute URLs arrive in one request — and the language rule of
// wikisource.go: the host is <lang>.wikivoyage.org, a region or script tag
// collapses to its base language and anything that cannot be a subdomain falls
// back to English.
type wikivoyage struct{ *engine.Base }

const (
	// wikivoyageUA is the identity Wikimedia's robot policy asks for. The
	// browser user agents netx rotates get HTTP 429 from the Wikimedia edge; a
	// descriptive agent with a version is served normally.
	wikivoyageUA = "metasucherengine/0.1 (metasearch)"
	// wikivoyagePageSize is the number of hits requested per page.
	wikivoyagePageSize = 10
	// wikivoyageExtractChars is the intro length requested from the API.
	wikivoyageExtractChars = 300
	// wikivoyageSnippetRunes is the display budget, ellipsis included.
	wikivoyageSnippetRunes = 300
)

func init() {
	engine.Register("wikivoyage", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newWikivoyageEngine(cfg), nil
	})
}

// newWikivoyageEngine builds the engine with its default metadata. The test
// calls it directly so it asserts the same Info the registry serves.
func newWikivoyageEngine(cfg config.EngineConfig) *wikivoyage {
	return &wikivoyage{Base: engine.NewBase(cfg, engine.Info{
		Name:       "wikivoyage",
		Key:        "wikivoyage",
		Shortcut:   "wvoy",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Language:   true,
		Weight:     1.0,
	})}
}

// wikivoyageAnswer is the subset of the MediaWiki answer this engine reads.
type wikivoyageAnswer struct {
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
	Query struct {
		Pages []wikivoyagePage `json:"pages"`
	} `json:"query"`
}

// wikivoyagePage is one hit.
type wikivoyagePage struct {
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

// wikivoyageHost resolves the query language to the Wikivoyage subdomain.
// Region and script variants collapse to their base language, and anything that
// is not a plain 2–3 letter tag falls back to "en" rather than producing a host
// that cannot resolve.
func wikivoyageHost(language string) string {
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

// pinnedHost returns the wiki a `language: xx` settings entry pins, or "" when
// the settings leave the language to the query.
func (w *wikivoyage) pinnedHost() string {
	if lang := strings.TrimSpace(w.Config().Language); lang != "" {
		return wikivoyageHost(lang)
	}
	if lang := strings.TrimSpace(w.Config().ExtraStr("language", "")); lang != "" {
		return wikivoyageHost(lang)
	}
	return ""
}

// host resolves the wiki the engine talks to, honouring a pinned language
// before the query language.
func (w *wikivoyage) host(q *models.SearchQuery) string {
	if pinned := w.pinnedHost(); pinned != "" {
		return pinned
	}
	if q == nil {
		return wikivoyageHost("")
	}
	return wikivoyageHost(q.Language)
}

func (w *wikivoyage) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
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
	args.Set("gsrlimit", fmt.Sprint(wikivoyagePageSize))
	args.Set("gsroffset", fmt.Sprint((page-1)*wikivoyagePageSize))
	args.Set("prop", "extracts|pageimages|info|description")
	args.Set("inprop", "url")
	args.Set("exintro", "1")
	args.Set("explaintext", "1")
	args.Set("exchars", fmt.Sprint(wikivoyageExtractChars))
	args.Set("piprop", "thumbnail")
	args.Set("pithumbsize", "300")
	args.Set("redirects", "1")

	u := fmt.Sprintf("https://%s.wikivoyage.org/w/api.php?%s", w.host(q), args.Encode())
	req := netx.NewRequest(http.MethodGet, u)
	req.SetHeader("User-Agent", wikivoyageUA)
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (w *wikivoyage) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer wikivoyageAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("wikivoyage: parse error: %w", err)
	}
	if answer.Error != nil {
		return nil, fmt.Errorf("wikivoyage: %s: %s", answer.Error.Code, engine.CleanSpace(answer.Error.Info))
	}

	pages := answer.Query.Pages
	// A generator does not guarantee the order of the pages it returns.
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].Index < pages[j].Index })

	host := w.host(q)
	out := &engine.Results{}
	for _, page := range pages {
		title := engine.CleanSpace(page.Title)
		snippet := wikivoyageSnippet(page)
		if title == "" || snippet == "" {
			continue
		}
		link := engine.FirstNonEmpty(wikimediaCleanURL(page.FullURL), wikivoyagePageURL(host, title))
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

// wikivoyagePageURL builds the canonical wiki URL for a title. inprop=url
// normally supplies fullurl, so this is only the fallback that keeps a hit with
// a missing field instead of dropping it.
func wikivoyagePageURL(host, title string) string {
	host = strings.TrimSpace(host)
	if host == "" || title == "" {
		return ""
	}
	u := url.URL{
		Scheme: "https",
		Host:   host + ".wikivoyage.org",
		Path:   "/wiki/" + strings.ReplaceAll(title, " ", "_"),
	}
	return u.String()
}

// wikivoyageSnippet is the line under a hit: the intro extract first, then the
// Wikibase description. Both are text the API returned; nothing is invented.
func wikivoyageSnippet(page wikivoyagePage) string {
	if intro := wikivoyageClip(page.Extract); intro != "" {
		return intro
	}
	return wikivoyageClip(page.Description)
}

// wikivoyageClip truncates s to the display budget, marking the cut.
func wikivoyageClip(s string) string {
	s = engine.CleanSpace(s)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= wikivoyageSnippetRunes {
		return s
	}
	// The ellipsis counts against the budget, so a snippet never exceeds it.
	return strings.TrimSpace(string(runes[:wikivoyageSnippetRunes-1])) + "…"
}
