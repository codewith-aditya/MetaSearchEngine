package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
	"metasucherengine/internal/prefs"
	"metasucherengine/internal/search"
)

const prefsTestSecret = "preferences-test-secret"

// newPrefsHandler builds a Server with a fixed cookie secret and one fake
// engine, so cookie behaviour can be asserted without guessing the key.
func newPrefsHandler(t *testing.T) http.Handler {
	t.Helper()

	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "https://example.test/a|Alpha|first snippet\n")
	}))
	t.Cleanup(endpoint.Close)

	cfg := config.Default()
	cfg.Server.SecretKey = prefsTestSecret
	cfg.Engines = []config.EngineConfig{{
		Name:       "fake",
		Engine:     webFakeEngineKey,
		Shortcut:   "fk",
		Categories: []string{models.CategoryGeneral},
		Extra:      map[string]any{"url": endpoint.URL + "/results"},
	}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}

	searcher, err := search.New(cfg, nil)
	if err != nil {
		t.Fatalf("searcher: %v", err)
	}
	srv, err := New(cfg, searcher, nil)
	if err != nil {
		t.Fatalf("server: %v", err)
	}
	return srv.Handler()
}

// prefCookie encodes preferences the way the server does.
func prefCookie(t *testing.T, p prefs.Preferences) string {
	t.Helper()
	value, err := p.Encode(prefsTestSecret)
	if err != nil {
		t.Fatalf("encode prefs: %v", err)
	}
	return value
}

func TestPreferencesPageRenders(t *testing.T) {
	h := newPrefsHandler(t)
	rec := request(t, h, http.MethodGet, "/preferences", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"<form method=\"POST\" action=\"/preferences\"",
		"name=\"theme\"",
		"name=\"safesearch\"",
		"name=\"language\"",
		"name=\"category\"",
		"name=\"method\"",
		"Save preferences",
		"/clear_cookies",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("preferences page is missing %q", want)
		}
	}
}

func TestPreferencesSaveSetsSignedCookie(t *testing.T) {
	h := newPrefsHandler(t)

	form := url.Values{
		"theme":      {"dark"},
		"safesearch": {"2"},
		"language":   {"de"},
		"category":   {"general"},
		"method":     {"GET"},
		"next":       {"/search?q=golang"},
	}
	req := httptest.NewRequest(http.MethodPost, "/preferences", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/search?q=golang" {
		t.Fatalf("Location = %q, want the next target", loc)
	}

	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("no cookie was set")
	}
	var stored *http.Cookie
	for _, c := range cookies {
		if c.Name == prefs.CookieName {
			stored = c
		}
	}
	if stored == nil {
		t.Fatalf("no %s cookie in %v", prefs.CookieName, cookies)
	}
	if !stored.HttpOnly || stored.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie flags are not hardened: %+v", stored)
	}

	decoded, err := prefs.Decode(stored.Value, prefsTestSecret)
	if err != nil {
		t.Fatalf("cookie does not verify: %v", err)
	}
	if decoded.Theme != prefs.ThemeDark || decoded.SafeSearch != 2 || decoded.Language != "de" || decoded.Method != "GET" {
		t.Fatalf("stored preferences = %+v", decoded)
	}
}

func TestPreferencesRejectsInvalidChoice(t *testing.T) {
	h := newPrefsHandler(t)

	form := url.Values{"safesearch": {"42"}}
	req := httptest.NewRequest(http.MethodPost, "/preferences", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Fatal("an invalid submission must not store a cookie")
	}
	if !strings.Contains(rec.Body.String(), "safesearch must be") {
		t.Fatalf("error message missing from body")
	}
}

func TestPreferencesCookieDrivesSearchDefaults(t *testing.T) {
	h := newPrefsHandler(t)
	cookie := prefCookie(t, prefs.Preferences{
		Theme:      prefs.ThemeDark,
		SafeSearch: 2,
		Language:   "de",
		Method:     "GET",
	})

	rec := request(t, h, http.MethodGet, "/search?q=golang", map[string]string{
		"Cookie": prefs.CookieName + "=" + cookie,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	if !strings.Contains(body, `data-theme="dark"`) {
		t.Error("theme preference was not applied to the page")
	}
	if !strings.Contains(body, `safesearch=2" class="active"`) {
		t.Error("safesearch preference did not mark Strict active")
	}
	if !strings.Contains(body, `class="searchbar" method="GET"`) {
		t.Errorf("form method did not follow the preference")
	}
}

func TestExplicitParameterBeatsCookie(t *testing.T) {
	h := newPrefsHandler(t)
	cookie := prefCookie(t, prefs.Preferences{SafeSearch: 2})

	rec := request(t, h, http.MethodGet, "/search?q=golang&safesearch=0", map[string]string{
		"Cookie": prefs.CookieName + "=" + cookie,
	})
	body := rec.Body.String()
	if !strings.Contains(body, `safesearch=0" class="active"`) {
		t.Error("explicit safesearch=0 in the URL must win over the cookie")
	}
}

func TestClearCookiesExpiresPreferences(t *testing.T) {
	h := newPrefsHandler(t)
	rec := request(t, h, http.MethodGet, "/clear_cookies", nil)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "/preferences") {
		t.Fatalf("Location = %q, want /preferences", loc)
	}

	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("no clearing cookie was sent")
	}
	if cookies[0].MaxAge >= 0 || cookies[0].Value != "" {
		t.Fatalf("cookie was not expired: %+v", cookies[0])
	}
}

func TestAboutPage(t *testing.T) {
	h := newPrefsHandler(t)
	rec := request(t, h, http.MethodGet, "/about", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"AGPL-3.0-or-later", "Engines", "SearXNG", "metasucherengine"} {
		if !strings.Contains(body, want) {
			t.Errorf("about page is missing %q", want)
		}
	}
}

func TestTamperedCookieIsIgnored(t *testing.T) {
	h := newPrefsHandler(t)

	// A syntactically valid cookie with a broken signature must not fail the
	// request: it falls back to the defaults.
	rec := request(t, h, http.MethodGet, "/search?q=golang", map[string]string{
		"Cookie": prefs.CookieName + "=eyJ2IjoxfQ.AAAA",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if strings.Contains(rec.Body.String(), `data-theme="dark"`) {
		t.Fatal("a forged cookie changed the rendered theme")
	}

	// Garbage of any shape is equally harmless.
	rec = request(t, h, http.MethodGet, "/", map[string]string{
		"Cookie": prefs.CookieName + "=" + strings.Repeat("x", 5000),
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("oversized cookie status = %d, want 200", rec.Code)
	}
}

func TestPreferencesNextIsLocalOnly(t *testing.T) {
	h := newPrefsHandler(t)

	tests := []struct {
		next string
		want string
	}{
		{"/search?q=rust", "/search?q=rust"},
		{"", "/"},
		{"https://evil.example/", "/"},
		{"//evil.example/", "/"},
		{"/\\evil.example", "/\\evil.example"}, // still same host, harmless
	}

	for _, tc := range tests {
		form := url.Values{"theme": {"light"}, "next": {tc.next}}
		req := httptest.NewRequest(http.MethodPost, "/preferences", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if got := rec.Header().Get("Location"); got != tc.want {
			t.Errorf("next=%q redirect = %q, want %q", tc.next, got, tc.want)
		}
	}
}

func TestPreferencesSavedBanner(t *testing.T) {
	h := newPrefsHandler(t)
	rec := request(t, h, http.MethodGet, "/preferences?saved=1", nil)
	if !strings.Contains(rec.Body.String(), "Preferences saved") {
		t.Fatal("saved banner missing after a successful save")
	}
}
