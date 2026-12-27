package web

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"metasucherengine/internal/i18n"
	"metasucherengine/internal/models"
	"metasucherengine/internal/prefs"
	"metasucherengine/internal/version"
)

// preferences returns the visitor's stored preferences, or the defaults when
// the cookie is missing or cannot be verified.
func (srv *Server) preferences(r *http.Request) prefs.Preferences {
	return prefs.FromRequest(r, srv.secret)
}

// cookieSecure reports whether the preferences cookie should carry the Secure
// flag: TLS in front of us, or an https base URL in the settings.
func (srv *Server) cookieSecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return true
	}
	return strings.HasPrefix(srv.cfg.BaseURL(), "https://")
}

// safeNext keeps a post-save redirect on this host.
func safeNext(next string) string {
	next = strings.TrimSpace(next)
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") {
		return "/"
	}
	return next
}

// handlePreferences renders and stores the preferences form.
func (srv *Server) handlePreferences(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		data := srv.buildData(r, nil, "")
		data.Saved = strings.TrimSpace(r.URL.Query().Get("saved")) != ""
		srv.renderNamed(w, r, "preferences.html", data, http.StatusOK)
		return
	}

	if err := r.ParseForm(); err != nil {
		srv.renderError(w, r, "Malformed form submission", http.StatusBadRequest)
		return
	}

	updated, err := prefs.FromValues(r.PostForm)
	if err != nil {
		data := srv.buildData(r, nil, err.Error())
		srv.renderNamed(w, r, "preferences.html", data, http.StatusBadRequest)
		return
	}

	cookie, err := updated.Cookie(srv.secret, srv.cookieSecure(r))
	if err != nil {
		srv.log.Error("encode preferences", "error", err)
		srv.renderError(w, r, "Could not store the preferences", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, cookie)

	srv.log.Debug("preferences saved",
		"theme", updated.Theme, "safesearch", updated.SafeSearch,
		"language", updated.Language, "method", updated.Method)

	http.Redirect(w, r, safeNext(r.FormValue("next")), http.StatusSeeOther)
}

// handleClearCookies forgets the stored preferences.
func (srv *Server) handleClearCookies(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, prefs.ClearCookie(srv.cookieSecure(r)))
	http.Redirect(w, r, "/preferences?cleared=1", http.StatusSeeOther)
}

// handleAbout describes this instance: version, engine coverage, licence.
func (srv *Server) handleAbout(w http.ResponseWriter, r *http.Request) {
	data := srv.buildData(r, nil, "")
	srv.renderNamed(w, r, "about.html", data, http.StatusOK)
}

// prefLanguages builds the language picker for the preferences page, marking
// the stored value.
func (srv *Server) prefLanguages(stored prefs.Preferences) []choice {
	langs := srv.cfg.Search.Languages
	if len(langs) == 0 {
		langs = defaultLanguages()
	}
	out := make([]choice, 0, len(langs)+1)
	out = append(out, choice{
		Value:    "",
		Label:    "Instance default",
		Selected: stored.Language == "",
	})
	for _, lang := range langs {
		label := i18n.SearchLocaleLabel(lang)
		if lang == "all" {
			label = i18n.T(stored.Language, "language.any")
		}
		out = append(out, choice{
			Value:    lang,
			Label:    label,
			Selected: strings.EqualFold(stored.Language, lang),
		})
	}
	return out
}

// prefCategories builds the default-category picker.
func (srv *Server) prefCategories(stored prefs.Preferences) []choice {
	current := stored.DefaultCategory
	if current == "" {
		current = models.CategoryGeneral
	}
	out := make([]choice, 0, len(srv.cfg.Categories()))
	for _, cat := range srv.cfg.Categories() {
		if !srv.searcher.HasCategory(cat) {
			continue
		}
		out = append(out, choice{
			Value:    cat,
			Label:    titleCase(cat),
			Selected: cat == current,
		})
	}
	return out
}

// themeChoices lists the colour schemes.
func themeChoices(stored prefs.Preferences) []choice {
	current := stored.Normalized().Theme
	if current == "" {
		current = prefs.ThemeAuto
	}
	return []choice{
		{Value: string(prefs.ThemeAuto), Label: "Match the system", Selected: current == prefs.ThemeAuto},
		{Value: string(prefs.ThemeLight), Label: "Light", Selected: current == prefs.ThemeLight},
		{Value: string(prefs.ThemeDark), Label: "Dark", Selected: current == prefs.ThemeDark},
	}
}

// methodChoices lists the search form methods.
func methodChoices(srv *Server, stored prefs.Preferences) []choice {
	current := stored.Method
	if current == "" {
		current = strings.ToUpper(firstNonEmpty(srv.cfg.Server.Method, "GET"))
	}
	if current != "POST" {
		current = "GET"
	}
	return []choice{
		{Value: "GET", Label: "GET — shareable URLs", Selected: current == "GET"},
		{Value: "POST", Label: "POST — keeps queries out of URLs and logs", Selected: current == "POST"},
	}
}

// safesearchChoicesWith marks the stored safesearch level.
func safesearchChoicesWith(stored prefs.Preferences, fallback int) []choice {
	current := stored.SafeSearch
	if current == prefs.UnsetSafeSearch {
		current = fallback
	}
	return []choice{
		{Value: "0", Label: "Off", Selected: current == 0},
		{Value: "1", Label: "Moderate", Selected: current == 1},
		{Value: "2", Label: "Strict", Selected: current == 2},
	}
}

// effectiveMethod is the form method to render: the visitor's choice wins over
// the instance setting, because the server accepts both.
func (srv *Server) effectiveMethod(stored prefs.Preferences) string {
	if stored.Method == "POST" {
		return "POST"
	}
	if strings.EqualFold(srv.cfg.Server.Method, "POST") && stored.Method == "" {
		return "POST"
	}
	return "GET"
}

// aboutFacts is what the about page shows about the running instance.
func (srv *Server) aboutFacts() map[string]string {
	uptime := time.Since(srv.started).Round(time.Second)
	return map[string]string{
		"version":    version.Version,
		"go":         version.String(),
		"uptime":     uptime.String(),
		"engines":    fmt.Sprint(len(srv.searcher.Engines())),
		"categories": fmt.Sprint(len(srv.cfg.Categories())),
	}
}
