package web

import (
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/i18n"
	"metasucherengine/internal/models"
	"metasucherengine/internal/prefs"
	"metasucherengine/internal/search"
	"metasucherengine/internal/version"
)

//go:embed templates/*.html
var templatesFS embed.FS

//go:embed static
var staticFS embed.FS

// tab is one category tab in the header.
type tab struct {
	Name   string
	Label  string
	URL    string
	Active bool
}

// choice is one option in a select (time range, language, safesearch).
type choice struct {
	Value    string
	Label    string
	Selected bool
	URL      string
}

// engineView is what the sidebar shows about an engine.
type engineView struct {
	Name       string
	Shortcut   string
	Categories []string
	Weight     float64
	Paging     bool
	TimeRange  bool
	Selected   bool
}

// pageData is the template context.
type pageData struct {
	Config       *config.Config
	InstanceName string
	Version      string

	Query        string
	SearchText   string
	ErrorMessage string

	Response   *models.Response
	Results    []models.Result
	HasResults bool
	// CappedResults is true when the per-page cap hid results the engines did
	// return, so the template can say "showing 100 of 334".
	CappedResults bool

	Category          string
	Tabs              []tab
	TimeRanges        []choice
	TimeRange         string
	SafeSearch        int
	SafeSearchChoices []choice
	Language          string
	Languages         []choice
	SelectedEngines   []string
	EngineList        []engineView

	Pageno    int
	MaxPage   int
	PrevURL   string
	NextURL   string
	ElapsedMs float64
	BaseURL   string
	Formats   []string
	Stats     map[string]any

	// Locale is the resolved UI language.
	Locale string
	// Dir is "rtl" for a right-to-left locale, "ltr" otherwise.
	Dir string
	// bundle renders the catalogue lookups behind T().
	bundle *i18n.Bundle

	// Preferences and theming.
	Prefs          prefs.Preferences
	Theme          string
	FormMethod     string
	Saved          bool
	PrefsNext      string
	PrefThemes     []choice
	PrefSafeSearch []choice
	PrefLanguages  []choice
	PrefCategories []choice
	PrefMethods    []choice

	// About page.
	GoVersion       string
	Uptime          string
	EngineCount     int
	EnabledEngines  int
	CategoryCount   int
	AboutCategories []choice
}

// dirOf is the text direction of a locale, for the html element.
func dirOf(locale string) string {
	if i18n.IsRTL(locale) {
		return "rtl"
	}
	return "ltr"
}

// T translates a catalogue key for this page. It is a method, not a field,
// because html/template can only invoke methods.
func (d *pageData) T(key string, args ...any) string {
	if d == nil || d.bundle == nil {
		return i18n.T(i18n.DefaultLocale, key, args...)
	}
	return d.bundle.T(key, args...)
}

// Plural picks the singular or plural form of a catalogue key.
func (d *pageData) Plural(n int, oneKey, otherKey string) string {
	if d == nil || d.bundle == nil {
		return i18n.New(i18n.DefaultLocale).Plural(n, oneKey, otherKey)
	}
	return d.bundle.Plural(n, oneKey, otherKey)
}

// Number formats a number for the page locale.
func (d *pageData) Number(v float64) string {
	if d == nil || d.bundle == nil {
		return i18n.New(i18n.DefaultLocale).Number(v)
	}
	return d.bundle.Number(v)
}

// Date formats a date for the page locale.
func (d *pageData) Date(t time.Time) string {
	if d == nil || d.bundle == nil {
		return i18n.New(i18n.DefaultLocale).Date(t)
	}
	return d.bundle.Date(t)
}

// templateFuncs are the helpers the templates use.
var templateFuncs = template.FuncMap{
	"host": func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil {
			return raw
		}
		return strings.TrimPrefix(u.Host, "www.")
	},
	"title": func(s string) string {
		if s == "" {
			return s
		}
		words := strings.Fields(s)
		for i, w := range words {
			r := []rune(w)
			r[0] = []rune(strings.ToUpper(string(r[0])))[0]
			words[i] = string(r)
		}
		return strings.Join(words, " ")
	},
	"join": strings.Join,
	"add":  func(a, b int) int { return a + b },
	"sub":  func(a, b int) int { return a - b },
	"date": func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.Format("2 Jan 2006")
	},
	"ago": func(t *time.Time) string {
		if t == nil {
			return ""
		}
		d := time.Since(*t)
		switch {
		case d < time.Hour:
			return fmt.Sprintf("%d min ago", int(d.Minutes()))
		case d < 24*time.Hour:
			return fmt.Sprintf("%d h ago", int(d.Hours()))
		default:
			return fmt.Sprintf("%d d ago", int(d.Hours()/24))
		}
	},
	"displayType": func(category string, res models.Result) string {
		return search.DisplayTypeFor(category, res)
	},
	"truncate": func(n int, s string) string {
		if len(s) <= n {
			return s
		}
		return strings.TrimSpace(s[:n]) + "…"
	},
	"severity": func(count int) string {
		switch {
		case count == 0:
			return "none"
		case count < 3:
			return "a-few"
		default:
			return "many"
		}
	},
}

// defaultLanguages is the language picker content when the settings do not
// restrict it: "all" plus every search locale SearXNG offers. The table lives in
// the i18n package because the same codes are what the engines understand, and
// because the picker labels need the language's own name.
func defaultLanguages() []string {
	return append([]string{"all"}, i18n.SearchLocaleCodes()...)
}

// uiLocale resolves the UI language for a request: a language the visitor asked
// for explicitly on this request (“?language=de“) wins, because that is the
// language they are reading the results in; otherwise the stored preference, and
// otherwise Accept-Language. A code that names a search language but has no
// catalogue ("ja" before its catalogue existed) is simply not a UI choice.
func (srv *Server) uiLocale(r *http.Request, stored prefs.Preferences) string {
	requested := strings.TrimSpace(r.FormValue("language"))
	if requested != "" && !strings.EqualFold(requested, "all") && !strings.EqualFold(requested, "auto") {
		if canonical := i18n.Canonical(requested); canonical != "" {
			return canonical
		}
	}
	return i18n.Detect(r.Header.Get("Accept-Language"), stored.Language)
}

// buildData assembles the template context for any page.
func (srv *Server) buildData(r *http.Request, resp *models.Response, errMsg string) *pageData {
	stored := srv.preferences(r)
	bundle := i18n.New(srv.uiLocale(r, stored))
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if r.Method == httpMethodPost {
		_ = r.ParseForm()
		if v := strings.TrimSpace(r.FormValue("q")); v != "" {
			q = v
		}
	}

	category := models.NormalizeCategory(r.URL.Query().Get("category"))
	if category == "" {
		category = models.CategoryGeneral
	}

	data := &pageData{
		Config:       srv.cfg,
		InstanceName: srv.cfg.General.InstanceName,
		Locale:       bundle.Locale(),
		Dir:          dirOf(bundle.Locale()),
		bundle:       bundle,
		Version:      version.Version,
		Query:        q,
		SearchText:   q,
		ErrorMessage: errMsg,
		Response:     resp,
		Category:     category,
		Pageno:       1,
		MaxPage:      srv.cfg.Search.MaxPage,
		BaseURL:      srv.baseURL(r),
		Formats:      srv.cfg.Search.Formats,
		Language:     firstNonEmpty(r.URL.Query().Get("language"), stored.Language, srv.cfg.Search.DefaultLang, "auto"),
		TimeRange:    r.URL.Query().Get("time_range"),
	}
	if resp != nil {
		data.Results = resp.Results
		data.HasResults = len(resp.Results) > 0
		data.CappedResults = resp.NumberOfResults > len(resp.Results)
	}

	if v := r.URL.Query().Get("pageno"); v != "" {
		if n, err := parseInt(v); err == nil && n > 0 {
			data.Pageno = n
		}
	}
	if v := r.URL.Query().Get("safesearch"); v != "" {
		if n, err := parseInt(v); err == nil && n >= 0 && n <= 2 {
			data.SafeSearch = n
		}
	} else {
		data.SafeSearch = srv.cfg.Search.SafeSearch
		if stored.SafeSearch >= 0 {
			data.SafeSearch = stored.SafeSearch
		}
	}

	// Tabs, with the current one highlighted. A category is only shown when
	// a compiled engine actually serves it, so no tab leads to an empty page.
	for _, cat := range srv.cfg.Categories() {
		if !srv.searcher.HasCategory(cat) {
			continue
		}
		data.Tabs = append(data.Tabs, tab{
			Name:   cat,
			Label:  titleCase(cat),
			URL:    srv.link(r, map[string]string{"category": cat, "pageno": ""}),
			Active: cat == category,
		})
	}

	// Time range filter, only when an engine in the current category supports it.
	if srv.categorySupportsTimeRange(category) {
		for _, tr := range []struct{ value, label string }{
			{"", "Any time"}, {"day", "Past day"}, {"week", "Past week"},
			{"month", "Past month"}, {"year", "Past year"},
		} {
			data.TimeRanges = append(data.TimeRanges, choice{
				Value:    tr.value,
				Label:    tr.label,
				Selected: data.TimeRange == tr.value,
				URL:      srv.link(r, map[string]string{"time_range": tr.value, "pageno": ""}),
			})
		}
	}

	// Safesearch choices.
	for _, c := range []struct {
		value int
		label string
	}{{0, "Off"}, {1, "Moderate"}, {2, "Strict"}} {
		data.SafeSearchChoices = append(data.SafeSearchChoices, choice{
			Value:    fmt.Sprint(c.value),
			Label:    c.label,
			Selected: data.SafeSearch == c.value,
			URL:      srv.link(r, map[string]string{"safesearch": fmt.Sprint(c.value), "pageno": ""}),
		})
	}

	// Languages.
	langs := srv.cfg.Search.Languages
	if len(langs) == 0 {
		langs = defaultLanguages()
	}
	for _, lang := range langs {
		label := i18n.SearchLocaleLabel(lang)
		if lang == "all" {
			label = bundle.T("language.any")
		}
		data.Languages = append(data.Languages, choice{
			Value:    lang,
			Label:    label,
			Selected: strings.EqualFold(data.Language, lang),
			URL:      srv.link(r, map[string]string{"language": lang, "pageno": ""}),
		})
	}

	// Engine list, with the shortcut and the categories it serves.
	selected := map[string]bool{}
	for _, name := range strings.Split(r.URL.Query().Get("engines"), ",") {
		name = strings.TrimSpace(name)
		if name != "" {
			selected[name] = true
			data.SelectedEngines = append(data.SelectedEngines, name)
		}
	}
	for _, e := range srv.searcher.Engines() {
		info := e.Info()
		data.EngineList = append(data.EngineList, engineView{
			Name:       info.Name,
			Shortcut:   info.Shortcut,
			Categories: info.Categories,
			Weight:     info.Weight,
			Paging:     info.Paging,
			TimeRange:  info.TimeRange,
			Selected:   selected[info.Name],
		})
	}
	sort.Slice(data.EngineList, func(i, j int) bool { return data.EngineList[i].Name < data.EngineList[j].Name })

	if resp != nil {
		data.Stats = map[string]any{
			"results":   len(resp.Results),
			"answers":   len(resp.Answers),
			"infoboxes": len(resp.Infoboxes),
		}
	}

	// Preferences: cookie first, instance defaults second.
	data.Prefs = stored
	data.Theme = string(stored.Normalized().Theme)
	if data.Theme == "" {
		data.Theme = string(prefs.ThemeAuto)
	}
	data.FormMethod = srv.effectiveMethod(stored)
	data.PrefsNext = safeNext(r.URL.Query().Get("next"))
	data.PrefThemes = themeChoices(stored)
	data.PrefSafeSearch = safesearchChoicesWith(stored, srv.cfg.Search.SafeSearch)
	data.PrefLanguages = srv.prefLanguages(stored)
	data.PrefCategories = srv.prefCategories(stored)
	data.PrefMethods = methodChoices(srv, stored)

	// About page facts.
	data.GoVersion = version.String()
	data.Uptime = srv.aboutFacts()["uptime"]
	data.EngineCount = len(srv.searcher.Engines())
	data.EnabledEngines = len(srv.searcher.Engines())
	data.CategoryCount = len(srv.cfg.Categories())
	for _, cat := range srv.cfg.Categories() {
		names := srv.searcher.EnginesByCategory(cat)
		if len(names) == 0 {
			continue
		}
		data.AboutCategories = append(data.AboutCategories, choice{
			Value: strings.Join(names, ", "),
			Label: titleCase(cat),
		})
	}
	return data
}

// finalizeData computes the pagination links once the resolved query is known.
func (srv *Server) finalizeData(r *http.Request, data *pageData, req *models.SearchQuery) {
	if req == nil {
		return
	}
	base := map[string]string{
		"q":          req.Raw,
		"category":   strings.Join(req.Categories, ","),
		"language":   req.Language,
		"time_range": req.TimeRange,
		"safesearch": fmt.Sprint(req.SafeSearch),
	}
	if len(req.Engines) > 0 {
		base["engines"] = strings.Join(req.Engines, ",")
	}
	if req.PageNo > 1 {
		next := map[string]string{"pageno": fmt.Sprint(req.PageNo - 1)}
		data.PrevURL = srv.linkValues(base, next)
	}
	if req.PageNo < srv.cfg.Search.MaxPage {
		next := map[string]string{"pageno": fmt.Sprint(req.PageNo + 1)}
		data.NextURL = srv.linkValues(base, next)
	}
}

// link rebuilds the current URL with the given parameters changed. An empty
// value removes the parameter.
func (srv *Server) link(r *http.Request, changes map[string]string) string {
	base := map[string]string{}
	for key, values := range r.URL.Query() {
		if len(values) > 0 {
			base[key] = values[0]
		}
	}
	return srv.linkValues(base, changes)
}

// linkValues merges base with changes and renders /search?...
func (srv *Server) linkValues(base, changes map[string]string) string {
	values := url.Values{}
	for key, value := range base {
		values.Set(key, value)
	}
	for key, value := range changes {
		if value == "" {
			values.Del(key)
			continue
		}
		values.Set(key, value)
	}
	return "/search?" + values.Encode()
}

// categorySupportsTimeRange reports whether any engine in the category has a
// working time range parameter.
func (srv *Server) categorySupportsTimeRange(category string) bool {
	for _, e := range srv.searcher.Engines() {
		info := e.Info()
		if !info.TimeRange {
			continue
		}
		for _, cat := range info.Categories {
			if models.NormalizeCategory(cat) == category {
				return true
			}
		}
	}
	return false
}

const httpMethodPost = "POST"

func titleCase(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		if w == "" {
			continue
		}
		r := []rune(w)
		words[i] = strings.ToUpper(string(r[0])) + string(r[1:])
	}
	return strings.Join(words, " ")
}

func parseInt(v string) (int, error) {
	var n int
	_, err := fmt.Sscanf(v, "%d", &n)
	return n, err
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
