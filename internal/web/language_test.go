package web

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// The UI language follows the search language when the visitor names one that
// has a catalogue, and the direction follows the language. These tests pin the
// three cases that used to be wrong or missing: language= sets the UI, an RTL
// language flips the document, and a code with no catalogue does not.

var htmlLangRe = regexp.MustCompile(`<html lang="([^"]+)" dir="([^"]+)"`)

func htmlLangDir(t *testing.T, body string) (lang, dir string) {
	t.Helper()
	m := htmlLangRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("the page has no <html lang= dir=> element: %s", firstLine(body))
	}
	return m[1], m[2]
}

func firstLine(body string) string {
	if i := strings.IndexByte(body, '\n'); i > 0 {
		return body[:i]
	}
	return body
}

func TestUILanguageFollowsSearchLanguage(t *testing.T) {
	h := newTestHandler(t)

	rec := request(t, h, http.MethodGet, "/search?q=golang&language=de", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	lang, dir := htmlLangDir(t, rec.Body.String())
	if lang != "de" {
		t.Errorf("html lang = %q, want de: ?language=de is the language the visitor reads", lang)
	}
	if dir != "ltr" {
		t.Errorf("html dir = %q, want ltr", dir)
	}
	if got := rec.Header().Get("Content-Language"); got != "de" {
		t.Errorf("Content-Language = %q, want de", got)
	}
	// A German page must actually be German, not only labelled German.
	if !strings.Contains(rec.Body.String(), "Ergebnisse") {
		t.Error("the German page does not contain a German results label")
	}
}

func TestRightToLeftLocale(t *testing.T) {
	h := newTestHandler(t)
	rec := request(t, h, http.MethodGet, "/search?q=golang&language=ar", nil)
	lang, dir := htmlLangDir(t, rec.Body.String())
	if lang != "ar" {
		t.Errorf("html lang = %q, want ar", lang)
	}
	if dir != "rtl" {
		t.Errorf("html dir = %q, want rtl", dir)
	}
}

func TestSearchLanguageWithoutCatalogueKeepsUILanguage(t *testing.T) {
	h := newTestHandler(t)
	// "xx" is a valid search language (the engines ignore it) but has no
	// catalogue, so the UI stays English rather than falling back to a blank
	// page.
	rec := request(t, h, http.MethodGet, "/search?q=golang&language=xx", nil)
	lang, _ := htmlLangDir(t, rec.Body.String())
	if lang != "en" {
		t.Errorf("html lang = %q, want en", lang)
	}
}

func TestLanguagePickerListsTheFullTable(t *testing.T) {
	h := newTestHandler(t)
	rec := request(t, h, http.MethodGet, "/search?q=golang", nil)
	body := rec.Body.String()
	// The picker carries every search locale, labelled with its own name.
	for _, want := range []string{`>Deutsch<`, `>Français<`, `>Українська<`, `>हिन्दी<`, `>日本語<`} {
		if !strings.Contains(body, want) {
			t.Errorf("the language picker is missing %s", want)
		}
	}
	// 111 entries in an unscrolled list would push the engine list off the
	// screen, so the picker keeps the scrollable filter style.
	if !strings.Contains(body, `class="filters scroll"`) {
		t.Error("the language list is not scrollable: 110 entries would push the engines off the sidebar")
	}
}
