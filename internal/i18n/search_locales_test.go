package i18n

import (
	"strings"
	"testing"
)

// The search-language table is data ported from SearXNG, so these tests guard
// its shape rather than its wording: 116 entries, unique codes, a native name for
// every one of them, and a lookup that tolerates the spellings clients send.

func TestSearchLocaleTableShape(t *testing.T) {
	locales := SearchLocales()
	if len(locales) != 110 {
		t.Fatalf("table has %d entries, want the 110 SearXNG offers", len(locales))
	}
	seen := make(map[string]bool, len(locales))
	bare := 0
	for _, l := range locales {
		if l.Code == "" || l.Native == "" || l.English == "" {
			t.Errorf("incomplete entry: %+v", l)
		}
		if seen[strings.ToLower(l.Code)] {
			t.Errorf("duplicate code %q", l.Code)
		}
		seen[strings.ToLower(l.Code)] = true
		if !strings.Contains(l.Code, "-") {
			bare++
		}
		if l.Region == "" && l.Flag == "" {
			t.Errorf("%q has neither a region nor a flag", l.Code)
		}
	}
	if bare != 43 {
		t.Errorf("%d bare language codes, want 43", bare)
	}
	if got := len(locales) - bare; got != 67 {
		t.Errorf("%d regional codes, want 67", got)
	}
}

func TestSearchLocaleLookupIsLenient(t *testing.T) {
	for _, code := range []string{"de-AT", "DE-at", "de_at", " de-AT "} {
		l, ok := FindSearchLocale(code)
		if !ok || l.Code != "de-AT" {
			t.Fatalf("%q did not resolve to de-AT: %+v %v", code, l, ok)
		}
	}
	if _, ok := FindSearchLocale("tlh"); ok {
		t.Error("Klingon resolved to an entry")
	}
	if got := SearchLocaleLabel("tlh"); got != "tlh" {
		t.Errorf("unknown code label = %q, want the code back", got)
	}
	if got := SearchLocaleLabel("de-AT"); got != "Deutsch (Österreich)" {
		t.Errorf("de-AT label = %q", got)
	}
	if got := SearchLocaleLabel("de"); got != "Deutsch" {
		t.Errorf("de label = %q", got)
	}
}

func TestSearchLocaleCodesAreCopies(t *testing.T) {
	codes := SearchLocaleCodes()
	codes[0] = "mutated"
	if SearchLocaleCodes()[0] == "mutated" {
		t.Fatal("SearchLocaleCodes handed out the package slice")
	}
	list := SearchLocales()
	list[0].Code = "mutated"
	if SearchLocales()[0].Code == "mutated" {
		t.Fatal("SearchLocales handed out the package slice")
	}
}

func TestIsRTL(t *testing.T) {
	for _, locale := range []string{"ar", "fa", "he", "dv", "ar-SA", "FA-ir"} {
		if !IsRTL(locale) {
			t.Errorf("%q is not reported as right-to-left", locale)
		}
	}
	for _, locale := range []string{"en", "de", "ja", "", "unknown"} {
		if IsRTL(locale) {
			t.Errorf("%q is reported as right-to-left", locale)
		}
	}
}
