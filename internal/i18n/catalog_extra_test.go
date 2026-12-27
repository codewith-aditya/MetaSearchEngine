package i18n

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// These tests cover the eight catalogues in catalog_extra.go. The package-wide
// tests in i18n_test.go and formats_test.go already police key parity and verbs
// for every locale in Locales(); the checks here are the same contract stated
// against the added locales explicitly, so a failure names the locale that broke
// instead of "one of twenty", plus the things only these eight have: their
// plural behaviour, their Detect() codes and their own format tables.
//
// The helpers carry an extra* prefix on purpose: this file must not depend on
// names owned by i18n_test.go or formats_test.go, which other changes touch.

// extraLocales are the locales added by catalog_extra.go, in the order they were
// appended to localeNames.
var extraLocales = []string{"ja", "ko", "ar", "fa", "pl", "sv", "cs", "el"}

// extraKeyCount is the size of the English catalogue and therefore of every
// other one.
const extraKeyCount = 79

func TestExtraLocalesRegistered(t *testing.T) {
	locales := Locales()
	// SearXNG's 60 catalogues plus Hindi, which this instance has carried since
	// before the set was widened.
	if got, want := len(locales), 61; got != want {
		t.Fatalf("Locales() has %d entries, want 61: %v", got, locales)
	}
	if got, want := len(catalogues), len(locales); got != want {
		t.Fatalf("catalogues has %d entries, Locales() %d", got, want)
	}
	for _, locale := range extraLocales {
		if !slices.Contains(locales, locale) {
			t.Errorf("%q is not in Locales()", locale)
		}
		if _, ok := catalogues[locale]; !ok {
			t.Errorf("%q has no catalogue", locale)
		}
		// The three tables in formats.go are filled from catalog_extra.go's
		// init; a missing entry would silently format like English.
		if _, ok := pluralRules[locale]; !ok {
			t.Errorf("%q has no plural rule", locale)
		}
		if _, ok := numberFormats[locale]; !ok {
			t.Errorf("%q has no number format", locale)
		}
		if _, ok := dateFormats[locale]; !ok {
			t.Errorf("%q has no date format", locale)
		}
		if got := New(locale).Locale(); got != locale {
			t.Errorf("New(%q).Locale() = %q", locale, got)
		}
	}
}

func TestExtraLocaleKeyParity(t *testing.T) {
	if got := len(englishCatalogue); got != extraKeyCount {
		t.Fatalf("english catalogue has %d keys, want %d", got, extraKeyCount)
	}
	for _, locale := range Locales() {
		cat, ok := catalogues[locale]
		if !ok {
			t.Fatalf("%s: no catalogue", locale)
		}
		if got := len(cat); got != extraKeyCount {
			t.Errorf("%s: %d keys, want %d", locale, got, extraKeyCount)
		}
		for _, key := range Keys() {
			if _, ok := cat[key]; !ok {
				t.Errorf("%s: missing %q", locale, key)
			}
		}
		for key := range cat {
			if _, ok := englishCatalogue[key]; !ok {
				t.Errorf("%s: %q is not an english key", locale, key)
			}
		}
	}
}

func TestExtraLocaleNoEmptyTranslations(t *testing.T) {
	// Bidi overrides in a catalogue would reorder the surrounding page, and a
	// stray zero-width joiner breaks nothing visible but every copy-paste.
	const bidi = "\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069\u200e\u200f"
	for _, locale := range extraLocales {
		for _, key := range Keys() {
			text := catalogues[locale][key]
			switch {
			case strings.TrimSpace(text) == "":
				t.Errorf("%s: %q is empty", locale, key)
			case text != strings.TrimSpace(text):
				t.Errorf("%s: %q has leading or trailing space: %q", locale, key, text)
			}
			if strings.ContainsAny(text, bidi) {
				t.Errorf("%s: %q carries a bidi control character: %q", locale, key, text)
			}
			if !Has(locale, key) {
				t.Errorf("%s: Has(%q) = false for a present translation", locale, key)
			}
			// No verbs in the call, so T must hand the stored text back as-is.
			if got := T(locale, key); got != text {
				t.Errorf("%s: T(%q) = %q, catalogue has %q", locale, key, got, text)
			}
		}
	}
}

// extraVerbs lists the fmt directives of s in order. It is deliberately a local
// copy of formatVerbs: this file must not depend on helpers in test files owned
// by other changes.
func extraVerbs(s string) []string {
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

// extraVerbArgs builds one argument per directive: an int for %d, a string
// otherwise.
func extraVerbArgs(verbs []string) []any {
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

func TestExtraLocaleFormatVerbs(t *testing.T) {
	for _, locale := range extraLocales {
		for _, key := range Keys() {
			want := extraVerbs(englishCatalogue[key])
			got := extraVerbs(catalogues[locale][key])
			if !slices.Equal(got, want) {
				t.Errorf("%s: %q has verbs %v, english has %v", locale, key, got, want)
				continue
			}
			if len(want) == 0 {
				continue
			}
			if text := T(locale, key, extraVerbArgs(want)...); strings.Contains(text, "%!") {
				t.Errorf("%s: %q formats to %q", locale, key, text)
			}
		}
	}
}

// TestExtraPluralPolish pins the Polish counts. pluralRuleFor("pl") is the
// Slavic rule, so 2–4 are "few" and everything else that is not 1 is "many";
// 21 is listed because the Russian rule reads it as a singular (Polish writes
// "21 wyników"). That deviation is documented on registerExtraPluralRules and
// fixing it needs a Polish rule in formats.go.
func TestExtraPluralPolish(t *testing.T) {
	bundle := New("pl")
	tests := []struct {
		n    int
		want string
	}{
		{0, "0 wyników"},
		{1, "1 wynik"},
		{2, "2 wyniki"},
		{5, "5 wyników"},
		{22, "22 wyniki"},
		{21, "21 wynik"}, // deviation from CLDR, which says "21 wyników"
		{-1, "-1 wynik"},
	}
	for _, tc := range tests {
		if got := bundle.Plural(tc.n, "results.count_one", "results.count"); got != tc.want {
			t.Errorf("pl Plural(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}

	unavailable := []struct {
		n    int
		want string
	}{
		{1, "1 wyszukiwarka niedostępna"},
		{2, "2 wyszukiwarki niedostępne"},
		{5, "5 wyszukiwarek niedostępnych"},
	}
	for _, tc := range unavailable {
		if got := bundle.Plural(tc.n, "results.unavailable_one", "results.unavailable"); got != tc.want {
			t.Errorf("pl Plural(%d) unavailable = %q, want %q", tc.n, got, tc.want)
		}
	}

	// The explicit-key form. Note the fewKey: PluralMany does not derive the
	// plural_few./plural_many. names (Plural does), it takes the texts by name,
	// so a three-form caller passes the few text as fewKey and the many text as
	// manyKey. Passing the general catalogue key instead would render "2
	// wyników" — which is why this is asserted rather than assumed.
	fewKey, manyKey := "plural_few.results.count", "plural_many.results.count"
	if got, want := bundle.PluralMany(2, "results.count_one", fewKey, manyKey), "2 wyniki"; got != want {
		t.Errorf("pl PluralMany(2) = %q, want %q", got, want)
	}
	if got, want := bundle.PluralMany(5, "results.count_one", fewKey, manyKey), "5 wyników"; got != want {
		t.Errorf("pl PluralMany(5) = %q, want %q", got, want)
	}
	if got, want := bundle.PluralMany(1, "results.count_one", fewKey, manyKey), "1 wynik"; got != want {
		t.Errorf("pl PluralMany(1) = %q, want %q", got, want)
	}
}

// TestExtraPluralCzech pins the Czech counts the same way. 22 is asserted as the
// rule selects it ("few"), which is where the Russian rule and Czech CLDR differ
// — Czech writes "22 výsledků". The expectation is recorded on purpose: when a
// Czech rule lands in formats.go this test is the one that says what changed.
func TestExtraPluralCzech(t *testing.T) {
	bundle := New("cs")
	tests := []struct {
		n    int
		want string
	}{
		{0, "0 výsledků"},
		{1, "1 výsledek"},
		{2, "2 výsledky"},
		{5, "5 výsledků"},
		{22, "22 výsledky"}, // deviation from CLDR, which says "22 výsledků"
	}
	for _, tc := range tests {
		if got := bundle.Plural(tc.n, "results.count_one", "results.count"); got != tc.want {
			t.Errorf("cs Plural(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}

	unavailable := []struct {
		n    int
		want string
	}{
		{1, "1 vyhledávač nedostupný"},
		{2, "2 vyhledávače nedostupné"},
		{5, "5 vyhledávačů nedostupných"},
	}
	for _, tc := range unavailable {
		if got := bundle.Plural(tc.n, "results.unavailable_one", "results.unavailable"); got != tc.want {
			t.Errorf("cs Plural(%d) unavailable = %q, want %q", tc.n, got, tc.want)
		}
	}
}

// TestExtraPluralSingleForm checks the three single-form locales: every count
// uses the general message, so the singular key is never selected.
func TestExtraPluralSingleForm(t *testing.T) {
	// The rule is asserted directly as well: the two result-count keys carry the
	// same wording in a language without a plural distinction, so the text alone
	// cannot prove that the general key was chosen.
	for _, locale := range []string{"ja", "ko", "fa"} {
		if got, want := pluralRuleFor(locale), pluralSingle; got != want {
			t.Errorf("pluralRuleFor(%q) = %d, want pluralSingle", locale, got)
		}
		for _, n := range []int{0, 1, 2, 5} {
			if got, want := pluralRuleFor(locale).form(n), formOther; got != want {
				t.Errorf("%s: form(%d) = %d, want formOther", locale, n, got)
			}
		}
	}

	tests := []struct {
		locale string
		want   string
	}{
		{"ja", "3 件の結果"},
		{"ko", "결과 3개"},
		{"fa", "3 نتیجه"},
	}
	for _, tc := range tests {
		bundle := New(tc.locale)
		for _, n := range []int{0, 1, 2, 5, 21, 100} {
			want := strings.Replace(tc.want, "3", strconv.Itoa(n), 1)
			if got := bundle.Plural(n, "results.count_one", "results.count"); got != want {
				t.Errorf("%s Plural(%d) = %q, want %q", tc.locale, n, got, want)
			}
		}
	}
}

// TestExtraPluralOneOther checks the three one/other locales, including the
// documented Arabic simplification: Arabic really has six CLDR categories and
// this catalogue collapses them to n == 1 (singular) versus everything else
// (plural noun). The 2 case is the visible cost — the dual is rendered as a
// plural — and it is asserted so the simplification stays a decision instead of
// becoming an accident.
func TestExtraPluralOneOther(t *testing.T) {
	tests := []struct {
		locale string
		cases  map[int]string
	}{
		{"sv", map[int]string{
			0: "0 resultat",
			1: "1 resultat", // Swedish uses the same noun for both
			2: "2 resultat",
		}},
		{"el", map[int]string{
			0: "0 αποτελέσματα",
			1: "1 αποτέλεσμα",
			2: "2 αποτελέσματα",
		}},
		{"ar", map[int]string{
			0: "0 نتائج",
			1: "1 نتيجة",
			2: "2 نتائج", // simplification: the dual is not spelled out
		}},
	}
	for _, tc := range tests {
		bundle := New(tc.locale)
		if got, want := pluralRuleFor(tc.locale), pluralOneOther; got != want {
			t.Errorf("pluralRuleFor(%q) = %d, want pluralOneOther", tc.locale, got)
		}
		for n, want := range tc.cases {
			if got := bundle.Plural(n, "results.count_one", "results.count"); got != want {
				t.Errorf("%s Plural(%d) = %q, want %q", tc.locale, n, got, want)
			}
		}
	}

	// The engine-count message is the one place the singular/plural nouns
	// differ in Swedish, so it is the check that the singular key is reachable.
	if got, want := New("sv").Plural(1, "results.unavailable_one", "results.unavailable"), "1 sökmotor otillgänglig"; got != want {
		t.Errorf("sv Plural(1) unavailable = %q, want %q", got, want)
	}
	if got, want := New("sv").Plural(3, "results.unavailable_one", "results.unavailable"), "3 sökmotorer otillgängliga"; got != want {
		t.Errorf("sv Plural(3) unavailable = %q, want %q", got, want)
	}
}

func TestExtraLocaleDetect(t *testing.T) {
	tests := []struct {
		name   string
		header string
		stored string
		want   string
	}{
		{"japanese browser", "ja-JP,ja;q=0.9,en-US;q=0.8,en;q=0.7", "", "ja"},
		{"korean browser", "ko-KR,ko;q=0.9,en;q=0.8", "", "ko"},
		{"arabic browser", "ar-SA,ar;q=0.9,en;q=0.8", "", "ar"},
		{"persian browser", "fa-IR,fa;q=0.9,en;q=0.8", "", "fa"},
		{"polish browser", "pl-PL,pl;q=0.9,en-US;q=0.8,en;q=0.7", "", "pl"},
		{"swedish browser", "sv-SE,sv;q=0.9,en;q=0.8", "", "sv"},
		{"czech browser", "cs-CZ,cs;q=0.9,en;q=0.8", "", "cs"},
		{"greek browser", "el-GR,el;q=0.9,en;q=0.8", "", "el"},
		{"japanese posix code", "ja_JP", "", "ja"},
		{"arabic region only", "ar-EG", "", "ar"},
		{"upper case", "PL-pl", "", "pl"},
		{"q value beats header order", "en;q=0.4,ja;q=0.9", "", "ja"},
		{"later but better", "en-US;q=0.5,ko;q=0.7", "", "ko"},
		{"wildcard still means default", "*", "", "en"},
		{"stored locale wins", "en-GB,en;q=0.9", "pl", "pl"},
		{"stored region is reduced", "en", "sv-SE", "sv"},
		{"stored cyrillic-adjacent code", "en", "el", "el"},
		{"norwegian with no as its alias", "nb-NO,nb;q=0.9,no;q=0.8", "", "nb"},
		{"nothing supported", "tlh,sco;q=0.9", "", "en"},
		{"empty everything", "", "", "en"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Detect(tc.header, tc.stored); got != tc.want {
				t.Fatalf("Detect(%q, %q) = %q, want %q", tc.header, tc.stored, got, tc.want)
			}
		})
	}

	// A resolved regional code must select the language's own text, not English.
	if got, want := Detect("ja-JP,ja;q=0.9", ""), "ja"; got != want {
		t.Fatalf("Detect = %q, want %q", got, want)
	}
	if got, want := New("ja-JP").T("common.search"), "検索"; got != want {
		t.Fatalf("New(\"ja-JP\").T(common.search) = %q, want %q", got, want)
	}
}

func TestExtraFormatTables(t *testing.T) {
	numbers := []struct {
		locale string
		want   string
	}{
		{"ja", "1,234.5"},
		{"ko", "1,234.5"},
		{"ar", "1,234.5"},
		{"fa", "1,234.5"},
		{"sv", "1\u00a0234,5"},
		{"pl", "1\u00a0234,5"},
		{"cs", "1\u00a0234,5"},
		{"el", "1.234,5"},
	}
	for _, tc := range numbers {
		if got := New(tc.locale).Number(1234.5); got != tc.want {
			t.Errorf("%s Number(1234.5) = %q, want %q", tc.locale, got, tc.want)
		}
	}

	when := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
	dates := []struct {
		locale string
		want   string
	}{
		{"ja", "2026年12月27日"},
		{"ko", "2026년 12월 27일"},
		{"fa", "2026/12/27"},
		{"sv", "2026-12-27"},
		{"pl", "27.12.2026"},
		{"cs", "27. 12. 2026"},
		{"el", "27/12/2026"},
		{"ar", "27 ديسمبر 2026"},
	}
	for _, tc := range dates {
		if got := New(tc.locale).Date(when); got != tc.want {
			t.Errorf("%s Date(2026-12-27) = %q, want %q", tc.locale, got, tc.want)
		}
	}

	// The Arabic month names are all there: every month formats to something
	// that spells the month out, and no two months share a name.
	seen := make(map[string]bool, 12)
	january := time.Date(2026, time.January, 27, 0, 0, 0, 0, time.UTC)
	for month := 0; month < 12; month++ {
		got := New("ar").Date(january.AddDate(0, month, 0))
		if strings.TrimSpace(got) == "" || strings.Contains(got, "{") {
			t.Fatalf("ar: Date(%d) = %q", month+1, got)
		}
		monthName := strings.TrimPrefix(strings.TrimSuffix(got, " 2026"), "27 ")
		if seen[monthName] {
			t.Errorf("ar: month %d reuses the name %q", month+1, monthName)
		}
		seen[monthName] = true
	}
}
