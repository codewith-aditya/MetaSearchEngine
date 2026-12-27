package i18n

import (
	"bytes"
	"html/template"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"
)

// These tests pin the formatting half of the package: the plural rules, the
// number separators and the date patterns. They also police the data they rely
// on — a locale without a plural rule, an extra plural form for a locale that
// cannot select it, or an override without its %d verb is a failure, not a
// silently mangled page.

// TestCatalogueSize records the catalogue shape the formatting tables are built
// for: one key set of 79 messages in every locale, plus the Russian-only extra
// plural forms.
func TestCatalogueSize(t *testing.T) {
	if got := len(Keys()); got != 79 {
		t.Fatalf("english catalogue has %d keys, want 79", got)
	}
	for _, locale := range Locales() {
		if got := len(catalogues[locale]); got != 79 {
			t.Errorf("%s: %d keys, want 79", locale, got)
		}
	}
	if got := len(pluralOverrides["ru"]); got != 4 {
		t.Errorf("ru: %d plural overrides, want 4", got)
	}
}

func TestPluralEnglish(t *testing.T) {
	bundle := New("en")
	tests := []struct {
		n    int
		want string
	}{
		{0, "0 results"},
		{1, "1 result"},
		{2, "2 results"},
		{5, "5 results"},
		{11, "11 results"},
		{21, "21 results"},
		{101, "101 results"},
	}
	for _, tc := range tests {
		if got := bundle.Plural(tc.n, "results.count_one", "results.count"); got != tc.want {
			t.Errorf("en Plural(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

func TestPluralRussian(t *testing.T) {
	// The Russian one/few/many split. The single-call form is what a template
	// uses: the few and many texts are found under plural_few./plural_many.
	bundle := New("ru")
	tests := []struct {
		n    int
		want string
	}{
		{0, "0 результатов"},
		{1, "1 результат"},
		{2, "2 результата"},
		{5, "5 результатов"},
		{11, "11 результатов"},
		{21, "21 результат"},
		{101, "101 результат"},
		// The teenths are the classic trap: 11-14 take the many form.
		{12, "12 результатов"},
		{13, "13 результатов"},
		{14, "14 результатов"},
		{22, "22 результата"},
		{24, "24 результата"},
		{25, "25 результатов"},
		{111, "111 результатов"},
	}
	for _, tc := range tests {
		if got := bundle.Plural(tc.n, "results.count_one", "results.count"); got != tc.want {
			t.Errorf("ru Plural(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

// TestPluralRussianUnavailable covers the second count expression: a plural that
// counts engines rather than results.
func TestPluralRussianUnavailable(t *testing.T) {
	bundle := New("ru")
	tests := []struct {
		n    int
		want string
	}{
		{1, "1 поисковая система недоступна"},
		{2, "2 поисковые системы недоступны"},
		{5, "5 поисковых систем недоступно"},
	}
	for _, tc := range tests {
		got := bundle.Plural(tc.n, "results.unavailable_one", "results.unavailable")
		if got != tc.want {
			t.Errorf("ru Plural(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

// TestPluralManyExplicit exercises the three-key variant, which is what a caller
// with its own key names uses.
func TestPluralManyExplicit(t *testing.T) {
	ru := New("ru")
	ruTests := []struct {
		n    int
		want string
	}{
		{1, "1 результат"},
		{3, "3 результата"},
		{7, "7 результатов"},
	}
	for _, tc := range ruTests {
		got := ru.PluralMany(tc.n, "results.count_one", "plural_few.results.count", "plural_many.results.count")
		if got != tc.want {
			t.Errorf("ru PluralMany(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}

	// In a two-form locale manyKey is never selected, so the general form has to
	// be right for every count that is not exactly one.
	en := New("en")
	for _, tc := range []struct {
		n    int
		want string
	}{{1, "1 result"}, {2, "2 results"}, {9, "9 results"}} {
		got := en.PluralMany(tc.n, "results.count_one", "results.count", "no.such.many")
		if got != tc.want {
			t.Errorf("en PluralMany(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}

	// A manyKey no catalogue has is not echoed back: the general form is used.
	if got := ru.PluralMany(5, "results.count_one", "results.count", "plural_many.no.such.key"); got != "5 результатов" {
		t.Errorf("ru PluralMany(5) with an unknown many key = %q, want the general form", got)
	}
}

// TestPluralSingleForm covers the languages with one form for every count.
func TestPluralSingleForm(t *testing.T) {
	tests := []struct {
		locale string
		want   string
	}{
		{"tr", "%d sonuç"},
		{"id", "%d hasil"},
		{"zh", "%d 条结果"},
		{"hi", "%d परिणाम"},
	}
	for _, tc := range tests {
		bundle := New(tc.locale)
		for _, n := range []int{0, 1, 2, 5, 11, 21, 101} {
			want := strings.Replace(tc.want, "%d", strconv.Itoa(n), 1)
			if got := bundle.Plural(n, "results.count_one", "results.count"); got != want {
				t.Errorf("%s Plural(%d) = %q, want %q", tc.locale, n, got, want)
			}
		}
	}
}

// TestPluralRuleForms checks the rule itself, independent of the catalogue.
func TestPluralRuleForms(t *testing.T) {
	tests := []struct {
		locale string
		n      int
		want   pluralForm
	}{
		{"en", 0, formOther},
		{"en", 1, formOne},
		{"en", 2, formOther},
		{"en", -1, formOne},
		{"de", 1, formOne},
		{"fr", 2, formOther},
		{"es", 1, formOne},
		{"pt", 1, formOne},
		{"it", 1, formOne},
		{"nl", 1, formOne},
		{"ru", 1, formOne},
		{"ru", 21, formOne},
		{"ru", 2, formFew},
		{"ru", 4, formFew},
		{"ru", 12, formMany},
		{"ru", 0, formMany},
		{"ru", 5, formMany},
		{"ru", 11, formMany},
		{"ru", -3, formFew},
		{"tr", 1, formOther},
		{"id", 1, formOther},
		{"zh", 1, formOther},
		{"hi", 1, formOther},
		{"tlh", 1, formOne}, // unknown locale: English's rule
	}
	for _, tc := range tests {
		if got := pluralRuleFor(tc.locale).form(tc.n); got != tc.want {
			t.Errorf("pluralRuleFor(%q).form(%d) = %d, want %d", tc.locale, tc.n, got, tc.want)
		}
	}
}

// TestPluralRulesCoverEveryLocale keeps a new locale from silently inheriting
// English's rule, and keeps the override map honest.
func TestPluralRulesCoverEveryLocale(t *testing.T) {
	for _, locale := range Locales() {
		if _, ok := pluralRules[locale]; !ok {
			t.Errorf("%s: no plural rule", locale)
		}
	}
	for locale := range pluralRules {
		if _, ok := catalogues[locale]; !ok {
			t.Errorf("%s: plural rule for a locale with no catalogue", locale)
		}
	}

	for locale, overrides := range pluralOverrides {
		rule, ok := pluralRules[locale]
		if !ok {
			t.Fatalf("%s: plural overrides for a locale with no rule", locale)
		}
		if rule == pluralOneOther || rule == pluralSingle {
			t.Errorf("%s: rule has no third form, so its overrides can never be selected", locale)
		}
		for key, text := range overrides {
			switch {
			case strings.HasPrefix(key, "plural_few."), strings.HasPrefix(key, "plural_many."):
			default:
				t.Errorf("%s: override %q is not a plural_few./plural_many. key", locale, key)
				continue
			}
			base := key[strings.IndexByte(key, '.')+1:]
			if _, ok := englishCatalogue[base]; !ok {
				t.Errorf("%s: override %q has no english base key", locale, key)
				continue
			}
			if got, want := countVerbs(text), countVerbs(englishCatalogue[base]); strings.Join(got, "") != strings.Join(want, "") {
				t.Errorf("%s: %q has verbs %v, english %q has %v", locale, key, got, base, want)
			}
		}
	}
}

// TestPluralMissingKey proves the fallback chain for a key that is gone: the
// English text, then the key itself — never %!d(MISSING) noise.
func TestPluralMissingKey(t *testing.T) {
	// Russian keeps its own text for the general form …
	if got := New("ru").Plural(5, "results.count_one", "results.count"); got != "5 результатов" {
		t.Fatalf("ru before the deletion = %q", got)
	}
	forgetKey(t, "ru", "results.count")
	forgetOverride(t, "ru", "plural_many.results.count")
	// … and once it is gone, English answers.
	if got := New("ru").Plural(5, "results.count_one", "results.count"); got != "5 results" {
		t.Errorf("ru after the deletion = %q, want the english text", got)
	}

	// A key no catalogue has is returned verbatim, unformatted.
	if got := New("de").Plural(2, "no.such.one", "no.such.other"); got != "no.such.other" {
		t.Errorf("missing key = %q, want %q", got, "no.such.other")
	}
	if got := New("de").Plural(1, "no.such.one", "no.such.other"); got != "no.such.one" {
		t.Errorf("missing singular key = %q, want %q", got, "no.such.one")
	}

	// A message without a verb must not collect fmt's %!(EXTRA int=3) suffix.
	catalogues["en"]["test.no_verb"] = "many results"
	t.Cleanup(func() { delete(catalogues["en"], "test.no_verb") })
	if got := New("en").Plural(3, "test.no_verb", "test.no_verb"); got != "many results" {
		t.Errorf("verb-less message = %q, want it unchanged", got)
	}
}

// TestPluralNilBundle checks the nil bundle formats like English instead of
// panicking inside a template.
func TestPluralNilBundle(t *testing.T) {
	var nilBundle *Bundle
	if got := nilBundle.Plural(1, "results.count_one", "results.count"); got != "1 result" {
		t.Errorf("nil bundle Plural(1) = %q", got)
	}
	if got := nilBundle.Plural(0, "results.count_one", "results.count"); got != "0 results" {
		t.Errorf("nil bundle Plural(0) = %q", got)
	}
	if got := nilBundle.PluralMany(3, "results.count_one", "results.count", "nope"); got != "3 results" {
		t.Errorf("nil bundle PluralMany(3) = %q", got)
	}
}

func TestNumber(t *testing.T) {
	tests := []struct {
		locale string
		want   string
	}{
		{"en", "1,234.5"},
		{"zh", "1,234.5"},
		{"hi", "1,234.5"},
		{"tr", "1,234.5"},
		{"id", "1,234.5"},
		{"de", "1.234,5"},
		{"ru", "1.234,5"},
		{"pt", "1.234,5"},
		{"it", "1.234,5"},
		{"es", "1.234,5"},
		{"nl", "1.234,5"},
		{"fr", "1\u00a0234,5"},
	}
	for _, tc := range tests {
		if got := New(tc.locale).Number(1234.5); got != tc.want {
			t.Errorf("%s Number(1234.5) = %q, want %q", tc.locale, got, tc.want)
		}
	}
}

func TestNumberEdgeCases(t *testing.T) {
	tests := []struct {
		name   string
		locale string
		v      float64
		want   string
	}{
		{"integer keeps no decimals", "en", 42, "42"},
		{"integer keeps no decimals in german", "de", 42, "42"},
		{"zero", "en", 0, "0"},
		{"positive fraction below one", "de", 0.5, "0,5"},
		{"positive fraction below one in english", "en", 0.5, "0.5"},
		{"million groups twice", "de", 1000000, "1.000.000"},
		{"million groups twice in english", "en", 1000000, "1,000,000"},
		{"negative groups", "de", -1234567.25, "-1.234.567,25"},
		{"negative in english", "en", -1234567.25, "-1,234,567.25"},
		{"float noise is rounded away", "de", 0.1 + 0.2, "0,3"},
		{"float noise in english", "en", 0.1 + 0.2, "0.3"},
		{"rounding to zero loses the sign", "de", -0.001, "0"},
		{"rounding to zero in english", "en", -0.001, "0"},
		{"three decimals round", "en", 1.005, "1"},
		{"trailing zeros are trimmed", "en", 2.50, "2.5"},
		{"nan is not grouped", "de", math.NaN(), "NaN"},
		{"positive infinity is not grouped", "de", math.Inf(1), "+Inf"},
		{"negative infinity is not grouped", "de", math.Inf(-1), "-Inf"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := New(tc.locale).Number(tc.v); got != tc.want {
				t.Fatalf("%s Number(%v) = %q, want %q", tc.locale, tc.v, got, tc.want)
			}
		})
	}
}

func TestDate(t *testing.T) {
	// 27 December 2026, the date the assignment uses as its example.
	when := time.Date(2026, time.December, 27, 15, 4, 5, 0, time.UTC)

	tests := []struct {
		locale string
		want   string
	}{
		{"en", "27 Dec 2026"},
		{"de", "27.12.2026"},
		{"ru", "27.12.2026"},
		{"es", "27 dic 2026"},
		{"pt", "27 dez 2026"},
		{"it", "27 dic 2026"},
		{"fr", "27 déc. 2026"},
		{"nl", "27 dec 2026"},
		{"tr", "27 Ara 2026"},
		{"id", "27 Des 2026"},
		{"hi", "27 दिसंबर 2026"},
		{"zh", "2026年12月27日"},
	}
	for _, tc := range tests {
		if got := New(tc.locale).Date(when); got != tc.want {
			t.Errorf("%s Date(2026-12-27) = %q, want %q", tc.locale, got, tc.want)
		}
	}
}

// TestDatePadding pins the two conventions: numeric patterns pad the day and the
// month to two digits, spelled-out patterns do not pad the day.
func TestDatePadding(t *testing.T) {
	when := time.Date(2026, time.January, 5, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		locale string
		want   string
	}{
		{"en", "5 Jan 2026"},
		{"de", "05.01.2026"},
		{"ru", "05.01.2026"},
		{"nl", "5 jan 2026"},
		{"zh", "2026年1月5日"},
	}
	for _, tc := range tests {
		if got := New(tc.locale).Date(when); got != tc.want {
			t.Errorf("%s Date(2026-01-05) = %q, want %q", tc.locale, got, tc.want)
		}
	}
}

// TestFormattingTablesCoverEveryLocale keeps a new catalogue from shipping
// without its separators, month names or plural rule.
func TestFormattingTablesCoverEveryLocale(t *testing.T) {
	for _, locale := range Locales() {
		if _, ok := numberFormats[locale]; !ok {
			t.Errorf("%s: no number format", locale)
		}
		format, ok := dateFormats[locale]
		if !ok {
			t.Errorf("%s: no date format", locale)
			continue
		}
		if format.pattern == "" {
			t.Errorf("%s: empty date pattern", locale)
		}
		// A pattern that spells the month out needs all twelve names.
		if strings.Contains(format.pattern, "{M}") {
			for i, name := range format.months {
				if strings.TrimSpace(name) == "" {
					t.Errorf("%s: month %d has no name", locale, i+1)
				}
			}
		}
	}
	for locale := range numberFormats {
		if _, ok := catalogues[locale]; !ok {
			t.Errorf("%s: number format for a locale with no catalogue", locale)
		}
	}
	for locale := range dateFormats {
		if _, ok := catalogues[locale]; !ok {
			t.Errorf("%s: date format for a locale with no catalogue", locale)
		}
	}

	// Every month renders, so no locale can fall off the end of its table.
	january := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	for month := 0; month < 12; month++ {
		when := january.AddDate(0, month, 0)
		for _, locale := range Locales() {
			if got := New(locale).Date(when); strings.TrimSpace(got) == "" || strings.Contains(got, "{") {
				t.Errorf("%s: Date(%s) = %q", locale, when.Format("2006-01-02"), got)
			}
		}
	}
}

// TestFormatsInTemplateFuncMap shows the wiring the web layer needs: the three
// methods are plain functions, so they install next to T.
func TestFormatsInTemplateFuncMap(t *testing.T) {
	bundle := New("ru")
	tmpl, err := template.New("page").Funcs(template.FuncMap{
		"t":      bundle.T,
		"plural": bundle.Plural,
		"number": bundle.Number,
		"date":   bundle.Date,
	}).Parse(`<p>{{plural 3 "results.count_one" "results.count"}} · {{number 1234.5}} · {{date .}}</p>`)
	if err != nil {
		t.Fatalf("parse template: %v", err)
	}
	var buf bytes.Buffer
	when := time.Date(2026, time.December, 27, 0, 0, 0, 0, time.UTC)
	if err := tmpl.Execute(&buf, when); err != nil {
		t.Fatalf("execute template: %v", err)
	}
	want := "<p>3 результата · 1.234,5 · 27.12.2026</p>"
	if got := buf.String(); got != want {
		t.Fatalf("rendered\n got %q\nwant %q", got, want)
	}
}

// forgetKey removes a catalogue entry for the duration of a test, which is how
// the English fallback stays observable while every shipped catalogue remains
// complete.
func forgetKey(t *testing.T, locale, key string) {
	t.Helper()
	cat, ok := catalogues[locale]
	if !ok {
		t.Fatalf("%s: no catalogue", locale)
	}
	text, ok := cat[key]
	if !ok {
		t.Fatalf("%s: cannot forget %q: no such entry", locale, key)
	}
	delete(cat, key)
	t.Cleanup(func() { cat[key] = text })
}

// forgetOverride removes one extra plural form for the duration of a test, the
// same trick forgetKey plays on the ordinary catalogue.
func forgetOverride(t *testing.T, locale, key string) {
	t.Helper()
	cat, ok := pluralOverrides[locale]
	if !ok {
		t.Fatalf("%s: no plural overrides", locale)
	}
	text, ok := cat[key]
	if !ok {
		t.Fatalf("%s: cannot forget override %q: no such entry", locale, key)
	}
	delete(cat, key)
	t.Cleanup(func() { cat[key] = text })
}

// countVerbs lists the fmt directives of s in order, so a plural override that
// drops or adds one is caught. It is deliberately local: the catalogue tests
// own their own copy and this file must not depend on their helpers.
func countVerbs(s string) []string {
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
