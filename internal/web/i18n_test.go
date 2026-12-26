package web

import (
	"net/http"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/i18n"
	"metasucherengine/internal/prefs"
)

// TestHomePageNegotiatesLanguage proves the UI follows Accept-Language.
func TestHomePageNegotiatesLanguage(t *testing.T) {
	h := newPrefsHandler(t)

	rec := request(t, h, http.MethodGet, "/", map[string]string{"Accept-Language": "de-DE,de;q=0.9,en;q=0.5"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()

	if got := rec.Header().Get("Content-Language"); got != "de" {
		t.Fatalf("Content-Language = %q, want de", got)
	}
	if !strings.Contains(rec.Header().Get("Vary"), "Accept-Language") {
		t.Fatalf("Vary = %q, want it to include Accept-Language", rec.Header().Get("Vary"))
	}
	if !strings.Contains(body, `lang="de"`) {
		t.Error("html lang attribute not set to de")
	}
	// The placeholder is the most visible translated string.
	placeholder := i18n.T("de", "index.placeholder")
	if !strings.Contains(body, placeholder) {
		t.Errorf("German placeholder %q missing from the page", placeholder)
	}
}

// TestStoredLanguageWinsOverHeader covers the cookie precedence.
func TestStoredLanguageWinsOverHeader(t *testing.T) {
	h := newPrefsHandler(t)
	cookie := prefCookie(t, prefs.Preferences{Language: "fr", SafeSearch: prefs.UnsetSafeSearch})

	rec := request(t, h, http.MethodGet, "/", map[string]string{
		"Accept-Language": "de-DE,de;q=0.9",
		"Cookie":          "metasucherengine_prefs=" + cookie,
	})
	if got := rec.Header().Get("Content-Language"); got != "fr" {
		t.Fatalf("Content-Language = %q, want fr from the cookie", got)
	}
}

// TestUnsupportedLanguageFallsBack proves a hostile header cannot break the page.
func TestUnsupportedLanguageFallsBack(t *testing.T) {
	h := newPrefsHandler(t)

	rec := request(t, h, http.MethodGet, "/", map[string]string{
		"Accept-Language": "xx-YY,zz;q=0.9,*;q=0.1",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Language"); got != "en" {
		t.Fatalf("Content-Language = %q, want en", got)
	}
}

// TestJSONIsNotLocalised keeps the API stable: only HTML follows the locale.
func TestJSONIsNotLocalised(t *testing.T) {
	h := newPrefsHandler(t)

	rec := request(t, h, http.MethodGet, "/search?q=golang&format=json",
		map[string]string{"Accept-Language": "de-DE"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "Ergebnis") {
		t.Fatal("JSON payload was localised")
	}
}

// TestPreferencesPageIsLocalised covers a second template.
func TestPreferencesPageIsLocalised(t *testing.T) {
	h := newLimiterHandler(t, func(cfg *config.Config) {})

	rec := request(t, h, http.MethodGet, "/preferences", map[string]string{"Accept-Language": "de"})
	if got := rec.Header().Get("Content-Language"); got != "de" {
		t.Fatalf("Content-Language = %q", got)
	}
	if !strings.Contains(rec.Body.String(), i18n.T("de", "preferences.save")) {
		t.Errorf("German save button missing")
	}
}
