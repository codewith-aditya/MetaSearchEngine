package i18n

import (
	"bytes"
	"html/template"
	"strings"
	"testing"
)

// The tests in this file also police the catalogue: they fail when a locale is
// missing a key, adds a key English does not know, loses a placeholder or ships
// an empty string. That is deliberate — a half-translated UI is worse than an
// English one, and a missing key must break the build, not a page.

func TestLocales(t *testing.T) {
	want := []string{
		"en", "de", "fr", "es", "hi", "zh", "pt", "it", "ru", "tr",
		"id", "nl", "ja", "ko", "ar", "fa", "pl", "sv", "cs", "el",
		"af", "bg", "bn", "bo", "ca", "cy", "da", "dv", "eo", "et",
		"eu", "fi", "fil", "ga", "gl", "he", "hr", "hu", "ia", "lt",
		"lv", "ml", "ms", "nb", "oc", "pa", "pap", "ro", "si", "sk",
		"sl", "sr", "szl", "ta", "te", "th", "tt", "uk", "vi",
		"pt-br", "zh-hant",
	}

	got := Locales()
	if len(got) != len(want) {
		t.Fatalf("Locales() = %v, want %v", got, want)
	}
	for i, locale := range want {
		if got[i] != locale {
			t.Fatalf("Locales()[%d] = %q, want %q", i, got[i], locale)
		}
		if _, ok := catalogues[locale]; !ok {
			t.Errorf("locale %q is advertised but has no catalogue", locale)
		}
	}
	for locale := range catalogues {
		if !contains(want, locale) {
			t.Errorf("catalogue %q is not listed by Locales()", locale)
		}
	}

	// The returned slice is a copy: a caller sorting it must not reorder the
	// package's own list.
	got[0] = "xx"
	if Locales()[0] != "en" {
		t.Fatal("Locales() returns the package slice, not a copy")
	}
}

func TestDetectAcceptLanguage(t *testing.T) {
	tests := []struct {
		name   string
		header string
		want   string
	}{
		{"empty", "", "en"},
		{"whitespace", "   \t ", "en"},
		{"plain english", "en", "en"},
		{"browser english", "en-US,en;q=0.9", "en"},
		{"german browser", "de-DE,de;q=0.9,en-US;q=0.8,en;q=0.7", "de"},
		{"french browser with wildcard", "fr-CH,fr;q=0.9,en;q=0.8,de;q=0.7,*;q=0.5", "fr"},
		{"chinese browser", "zh-CN,zh;q=0.9,en;q=0.8", "zh"},
		{"hindi browser", "hi-IN,hi;q=0.9,en-US;q=0.8,en;q=0.7", "hi"},
		{"spanish browser", "es-ES,es;q=0.9,en;q=0.8", "es"},
		{"english first of several", "en-GB,en;q=0.9,de;q=0.5", "en"},
		{"q value beats header order", "de;q=0.3,fr;q=0.8", "fr"},
		{"equal q keeps header order", "de;q=0.8,fr;q=0.8", "de"},
		{"three way tie", "fr;q=0.9,en;q=0.9,de;q=0.9", "fr"},
		{"wildcard only", "*", "en"},
		{"wildcard outranks a locale", "*;q=0.9,de;q=0.4", "en"},
		{"locale outranks wildcard", "de;q=0.9,*;q=0.4", "de"},
		{"nothing supported", "tlh,sco;q=0.9", "en"},
		{"unsupported then wildcard", "tlh,*;q=0.1", "en"},
		{"q zero is a refusal", "de;q=0", "en"},
		{"q zero then usable", "de;q=0,fr;q=0.5", "fr"},
		{"case and spaces", "  DE-DE ; q=0.8  ", "de"},
		{"broken q value", "de;q=abc", "en"},
		{"full q values tie", "de;q=1.0,en;q=1.0", "de"},
		{"script and region", "zh-Hant-TW,zh;q=0.9", "zh"},
		{"posix separator", "zh_CN", "zh"},
		{"norwegian bokmal resolves, with no as its alias", "nb-NO,nb;q=0.9,no;q=0.8", "nb"},
		{"duplicate ranges", "de;q=0.9,de;q=0.2", "de"},
		{"extra parameter after q", "de;q=0.9;level=1", "de"},
		{"unknown parameter", "de;level=1", "de"},
		{"three decimals", "de;q=0.512", "de"},
		{"later but better", "en-US;q=0.5,de;q=0.7", "de"},
		{"latam spanish", "es-419,es;q=0.9", "es"},
		{"slash is not a separator", "de/DE", "en"},
		{"unsupported pair", "tlh,sco;q=0.9", "en"},
		{"spaced list", "de , en ; q=0.9", "de"},
		{"tab separated list", "\tde-de\t;q=0.7,\ten\t;q=0.6", "de"},
		{"upper case tag", "EN-us", "en"},
		{"three subtags", "zh-Hans-CN", "zh"},
		{"tiny q loses to an implicit one", "de;q=0.001,fr", "fr"},
		{"empty tag with params", " ;q=0.5", "en"},
		{"separators only", ",,;q=0.5,", "en"},
		{"wildcard in the middle", "tlh,*;q=0.8,de;q=0.2", "en"},
		{"english refused", "en;q=0,de;q=0.5", "de"},
		{"bare parameter is not a language", "q=0.8", "en"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Detect(tc.header, "")
			if got != tc.want {
				t.Fatalf("Detect(%q, \"\") = %q, want %q", tc.header, got, tc.want)
			}
			if !contains(Locales(), got) {
				t.Fatalf("Detect(%q, \"\") = %q, which is not a supported locale", tc.header, got)
			}
		})
	}
}

func TestDetectStored(t *testing.T) {
	tests := []struct {
		name   string
		header string
		stored string
		want   string
	}{
		{"stored wins over a header", "de-DE,de;q=0.9", "fr", "fr"},
		{"stored english wins", "de-DE,de;q=0.9", "en", "en"},
		{"stored region is reduced", "fr", "de-DE", "de"},
		{"stored posix code is accepted", "fr", "zh_CN", "zh"},
		{"stored upper case is accepted", "fr", "DE", "de"},
		{"unsupported stored falls back to the header", "fr", "tlh", "fr"},
		{"empty stored falls back to the header", "fr", "", "fr"},
		{"auto is not a locale", "de", "auto", "de"},
		{"all is not a locale", "de", "all", "de"},
		{"junk stored falls back to english", "", "not a locale", "en"},
		{"nothing at all", "", "", "en"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Detect(tc.header, tc.stored); got != tc.want {
				t.Fatalf("Detect(%q, %q) = %q, want %q", tc.header, tc.stored, got, tc.want)
			}
		})
	}
}

func TestDetectBoundsHostileHeader(t *testing.T) {
	// Far more entries than any client sends, and a long list of junk. Both
	// must produce a supported locale instead of hanging or panicking.
	hostile := []string{
		strings.Repeat("de;q=0.1,", 500) + "fr",
		strings.Repeat("!!!;q=x,", 400),
		strings.Repeat("a", 10000),
		strings.Repeat("de-CH-1901;q=0.9,", 200),
	}
	for _, header := range hostile {
		got := Detect(header, "")
		if !contains(Locales(), got) {
			t.Fatalf("Detect(%.40q…, \"\") = %q, which is not a supported locale", header, got)
		}
	}
}

func TestT(t *testing.T) {
	tests := []struct {
		name   string
		locale string
		key    string
		want   string
	}{
		{"english", "en", "results.previous", "Previous"},
		{"german", "de", "results.previous", "Zurück"},
		{"french", "fr", "results.previous", "Précédent"},
		{"spanish", "es", "results.previous", "Anterior"},
		{"hindi", "hi", "results.previous", "पिछला"},
		{"chinese", "zh", "results.previous", "上一页"},
		{"region is reduced", "de-DE", "common.search", "Suchen"},
		{"posix code is reduced", "fr_FR", "common.search", "Rechercher"},
		{"unsupported locale is english", "tlh", "results.previous", "Previous"},
		{"empty locale is english", "", "results.previous", "Previous"},
		{"unknown key returns the key", "de", "no.such.key", "no.such.key"},
		{"empty key returns the key", "de", "", ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := T(tc.locale, tc.key); got != tc.want {
				t.Fatalf("T(%q, %q) = %q, want %q", tc.locale, tc.key, got, tc.want)
			}
		})
	}
}

func TestTFormatting(t *testing.T) {
	tests := []struct {
		name   string
		locale string
		key    string
		args   []any
		want   string
	}{
		{"english count", "en", "results.count", []any{42}, "42 results"},
		{"english singular", "en", "results.count_one", []any{1}, "1 result"},
		{"german page", "de", "results.page", []any{3}, "Seite 3"},
		{"chinese page", "zh", "results.page", []any{3}, "第 3 页"},
		{"hindi page", "hi", "results.page", []any{3}, "पृष्ठ 3"},
		{"two placeholders", "zh", "index.stats", []any{12, 5}, "12 个引擎 · 5 个分类 · JSON、CSV 和 RSS 输出"},
		{"string verb", "en", "results.elapsed", []any{"12"}, "12 ms"},
		{"sidebar count", "en", "sidebar.engines", []any{50}, "Engines (50)"},
		{"cookie name", "fr", "preferences.cookie_note", []any{"metasucherengine_prefs"}, ""},
		{"suggestion", "es", "results.did_you_mean", []any{"golang"}, "¿Quisiste decir golang?"},
	}
	// The cookie note is long: only its substituted value matters here.
	tests[8].want = "Cookies sur cette instance : metasucherengine_prefs — le seul que nous " +
		"définissons. Il est signé par HMAC : le modifier l'invalide au lieu de " +
		"changer vos réglages."

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := T(tc.locale, tc.key, tc.args...); got != tc.want {
				t.Fatalf("T(%q, %q, %v) = %q, want %q", tc.locale, tc.key, tc.args, got, tc.want)
			}
		})
	}
}

// TestTFallbackChain removes a German entry to prove the chain is
// German → English → key. The shipped catalogues are complete, so the English
// step is only observable like this.
func TestTFallbackChain(t *testing.T) {
	const key = "results.none_hint"

	if got := T("de", key); got != "Versuche eine andere Formulierung, eine andere Kategorie oder weniger Filter." {
		t.Fatalf("german text = %q", got)
	}

	removeTranslation(t, "de", key)

	if got := T("de", key); got != "Try a different wording, another category or fewer filters." {
		t.Fatalf("german fallback = %q, want the english text", got)
	}

	// A key neither catalogue has returns itself, unformatted: the arguments
	// must not turn the fallback into %!d(MISSING) noise.
	if got := T("de", "no.such.key", 7); got != "no.such.key" {
		t.Fatalf("missing key = %q, want %q", got, "no.such.key")
	}
}

func TestTWithoutArgsDoesNotFormat(t *testing.T) {
	// A translation that contains a percent sign is safe as long as no
	// arguments are given; only then is Sprintf involved.
	catalogues[DefaultLocale]["test.percent"] = "100% human, 50% robot"
	t.Cleanup(func() { delete(catalogues[DefaultLocale], "test.percent") })

	if got := T("en", "test.percent"); got != "100% human, 50% robot" {
		t.Fatalf("T() = %q, want the text unchanged", got)
	}
}

func TestCatalogueMatchesEnglish(t *testing.T) {
	english := Keys()
	if len(english) < 50 {
		t.Fatalf("catalogue has %d keys, the UI needs at least 50", len(english))
	}

	reference := make(map[string]bool, len(english))
	for _, key := range english {
		if key == "" {
			t.Fatal("english catalogue contains an empty key")
		}
		reference[key] = true
	}

	for _, locale := range Locales() {
		cat, ok := catalogues[locale]
		if !ok {
			t.Fatalf("locale %q has no catalogue", locale)
		}
		for _, key := range english {
			if _, ok := cat[key]; !ok {
				t.Errorf("%s: missing translation for %q", locale, key)
			}
		}
		for key := range cat {
			if !reference[key] {
				t.Errorf("%s: key %q is not in the english catalogue", locale, key)
			}
		}
	}
}

func TestCatalogueHasNoEmptyTranslations(t *testing.T) {
	for _, locale := range Locales() {
		for _, key := range Keys() {
			text, ok := catalogues[locale][key]
			if !ok {
				t.Errorf("%s: missing %q", locale, key)
				continue
			}
			if strings.TrimSpace(text) == "" {
				t.Errorf("%s: %q is empty", locale, key)
			}
			if !Has(locale, key) {
				t.Errorf("%s: Has(%q) = false for a present translation", locale, key)
			}
		}
	}
}

// TestCatalogueFormatVerbsMatchEnglish catches a translation that drops, adds
// or reorders a placeholder — the classic way a translated UI turns into
// "%!d(MISSING)".
func TestCatalogueFormatVerbsMatchEnglish(t *testing.T) {
	for _, key := range Keys() {
		want := formatVerbs(englishCatalogue[key])
		for _, locale := range Locales() {
			got := formatVerbs(catalogues[locale][key])
			if strings.Join(got, "") != strings.Join(want, "") {
				t.Errorf("%s: %q has verbs %v, english has %v", locale, key, got, want)
				continue
			}
			if len(want) == 0 {
				continue
			}
			text := T(locale, key, dummyArgs(want)...)
			if strings.Contains(text, "%!") {
				t.Errorf("%s: %q formats to %q", locale, key, text)
			}
		}
	}
}

func TestHas(t *testing.T) {
	tests := []struct {
		name   string
		locale string
		key    string
		want   bool
	}{
		{"english key", "en", "results.none", true},
		{"translated key", "de", "results.none", true},
		{"region is reduced", "de-AT", "results.none", true},
		{"unknown key", "de", "no.such.key", false},
		{"unknown locale", "tlh", "results.none", false},
		{"empty locale", "", "results.none", false},
		{"empty key", "en", "", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Has(tc.locale, tc.key); got != tc.want {
				t.Fatalf("Has(%q, %q) = %v, want %v", tc.locale, tc.key, got, tc.want)
			}
		})
	}
}

func TestKeys(t *testing.T) {
	keys := Keys()
	if len(keys) != len(englishCatalogue) {
		t.Fatalf("Keys() returned %d keys, catalogue has %d", len(keys), len(englishCatalogue))
	}
	for i, key := range keys {
		if i > 0 && keys[i-1] >= key {
			t.Fatalf("Keys() is not sorted: %q then %q", keys[i-1], key)
		}
		if !Has(DefaultLocale, key) {
			t.Errorf("Keys() lists %q, which the english catalogue does not resolve", key)
		}
	}

	// Keys() must be a fresh slice: the caller may keep or modify it.
	keys[0] = "x"
	if Keys()[0] == "x" {
		t.Fatal("Keys() shares the package slice")
	}
}

func TestBundle(t *testing.T) {
	tests := []struct {
		name       string
		locale     string
		wantLocale string
		wantSearch string
	}{
		{"english", "en", "en", "Search"},
		{"german", "de", "de", "Suchen"},
		{"region is reduced", "de-CH", "de", "Suchen"},
		{"posix code", "fr_FR", "fr", "Rechercher"},
		{"unsupported", "tlh", "en", "Search"},
		{"empty", "", "en", "Search"},
		{"junk", "\x00not-a-locale", "en", "Search"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bundle := New(tc.locale)
			if got := bundle.Locale(); got != tc.wantLocale {
				t.Fatalf("New(%q).Locale() = %q, want %q", tc.locale, got, tc.wantLocale)
			}
			if got := bundle.T("common.search"); got != tc.wantSearch {
				t.Fatalf("New(%q).T(common.search) = %q, want %q", tc.locale, got, tc.wantSearch)
			}
		})
	}

	if got := New("de").T("results.page", 4); got != "Seite 4" {
		t.Fatalf("bundle formatting = %q", got)
	}
	if got := New("de").T("no.such.key"); got != "no.such.key" {
		t.Fatalf("bundle missing key = %q", got)
	}

	// A nil bundle is usable: a handler that forgot one renders English
	// instead of panicking inside the template.
	var nilBundle *Bundle
	if got := nilBundle.Locale(); got != DefaultLocale {
		t.Fatalf("nil bundle locale = %q", got)
	}
	if got := nilBundle.T("common.search"); got != "Search" {
		t.Fatalf("nil bundle T = %q", got)
	}
}

func TestBundleInTemplateFuncMap(t *testing.T) {
	// This is how the web layer installs translations: the method value is a
	// plain variadic function, so html/template accepts it as a func.
	tmpl, err := template.New("page").Funcs(template.FuncMap{"t": New("de").T}).Parse(
		`<h1>{{t "common.preferences"}}</h1><p>{{t "results.page" 2}} – {{t "index.stats" 12 5}}</p>`,
	)
	if err != nil {
		t.Fatalf("parse template: %v", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, nil); err != nil {
		t.Fatalf("execute template: %v", err)
	}
	want := "<h1>Einstellungen</h1><p>Seite 2 – 12 Suchmaschinen · 5 Kategorien · Ausgabe als JSON, CSV und RSS</p>"
	if got := buf.String(); got != want {
		t.Fatalf("rendered\n got %q\nwant %q", got, want)
	}
}

// removeTranslation deletes one entry from a catalogue for the duration of a
// test, which is how the English fallback stays observable while every shipped
// catalogue remains complete.
func removeTranslation(t *testing.T, locale, key string) {
	t.Helper()
	text, ok := catalogues[locale][key]
	if !ok {
		t.Fatalf("cannot remove %q from %s: no such entry", key, locale)
	}
	delete(catalogues[locale], key)
	t.Cleanup(func() { catalogues[locale][key] = text })
}

// formatVerbs lists the fmt directives of s in order, so a translation that
// drops, adds or reorders one is caught.
func formatVerbs(s string) []string {
	var verbs []string
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			continue
		}
		if i+1 < len(s) && s[i+1] == '%' {
			i++
			continue
		}
		j := i + 1
		for j < len(s) && strings.ContainsRune("+-# 0123456789.", rune(s[j])) {
			j++
		}
		if j >= len(s) {
			break
		}
		verbs = append(verbs, s[i:j+1])
		i = j
	}
	return verbs
}

// dummyArgs builds one argument per directive: an int for %d, a string
// otherwise.
func dummyArgs(verbs []string) []any {
	args := make([]any, len(verbs))
	for i, verb := range verbs {
		switch verb[len(verb)-1] {
		case 'd', 'v':
			args[i] = 3
		default:
			args[i] = "x"
		}
	}
	return args
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
