package i18n

// Locale-aware formatting: plural forms, numbers and dates.
//
// SearXNG gets these from Flask-Babel and CLDR. metasucherengine needs the same
// user-visible behaviour without the dependency, so the rules live here as
// small tables that can be read and checked instead of trusted. Nothing depends
// on the process locale, the environment, the clock or the network.
//
// The three methods a template uses, with the same results side by side:
//
//	{{plural 3 "results.count_one" "results.count"}}  3 results / 3 результата
//	{{number 1234.5}}                                 1,234.5 / 1.234,5
//	{{date .Now}}                                     27 Dec 2026 / 27.12.2026
//
// A nil *Bundle formats like English, the same rule the message lookup keeps.
// A locale with no entry in one of the tables below never happens — the tables
// are policed against Locales() by the tests — and anything unexpected falls
// back to English rather than to an empty string.

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// pluralRule names the plural system of a locale. The three rules below are the
// ones the shipped catalogues need; a locale that needs something else (Polish,
// Arabic, Czech) has to add a rule, not bend one.
type pluralRule int

const (
	// pluralOneOther: one is its own form, every other count uses the general
	// form. English, German, French, Spanish, Portuguese, Italian, Dutch.
	pluralOneOther pluralRule = iota
	// pluralSlavic: the Russian one/few/many split (2-4 is "few", 0 and 5-20
	// and 11-14 are "many").
	pluralSlavic
	// pluralSingle: one form for every count. Turkish, Indonesian, Chinese,
	// Hindi.
	pluralSingle
	// pluralCzechSlovak: one, then 2-4 ("few"), then the general form. Czech
	// and Slovak share it.
	pluralCzechSlovak
	// pluralPolish: one, then 2-4 except 12-14 ("few"), then the general form.
	pluralPolish
)

// pluralRules maps a locale to its plural system. Every locale in Locales()
// must appear here (TestPluralRules enforces it), so a new catalogue cannot
// silently inherit English's rule.
var pluralRules = map[string]pluralRule{
	"en":      pluralOneOther,
	"de":      pluralOneOther,
	"fr":      pluralOneOther,
	"es":      pluralOneOther,
	"pt":      pluralOneOther,
	"it":      pluralOneOther,
	"nl":      pluralOneOther,
	"ru":      pluralSlavic,
	"tr":      pluralSingle,
	"id":      pluralSingle,
	"zh":      pluralSingle,
	"hi":      pluralSingle,
	"zh-hant": pluralSingle,
	// Cyrillic and South Slavic: one / few / many, like Russian.
	"uk":    pluralSlavic,
	"sr":    pluralSlavic,
	"hr":    pluralSlavic,
	"sl":    pluralSlavic,
	"pt-br": pluralOneOther,
	"bg":    pluralSlavic,
	// A 2-4 "few" and a general form for everything else.
	"cs": pluralCzechSlovak,
	"sk": pluralCzechSlovak,
	"pl": pluralPolish,
	// Languages with no plural agreement in the UI text.
	"ja": pluralSingle, "ko": pluralSingle,
	"th": pluralSingle, "vi": pluralSingle, "ms": pluralSingle,
	"fil": pluralSingle, "bn": pluralSingle, "ml": pluralSingle,
	"ta": pluralSingle, "te": pluralSingle, "si": pluralSingle,
	"bo": pluralSingle, "pa": pluralSingle, "pap": pluralSingle,
	"ia": pluralSingle, "eo": pluralSingle, "tt": pluralSingle,
	"szl": pluralSingle, "dv": pluralSingle,
	// One singular and one general form. Hebrew has a dual and Arabic a full
	// six-form system in CLDR; the UI does not use those categories, so both
	// read from the general form.
	"ar": pluralOneOther,
	"fa": pluralOneOther,
	"sv": pluralOneOther,
	"el": pluralOneOther,
	"af": pluralOneOther,
	"ca": pluralOneOther,
	"cy": pluralOneOther,
	"da": pluralOneOther,
	"et": pluralOneOther,
	"eu": pluralOneOther,
	"fi": pluralOneOther,
	"ga": pluralOneOther,
	"gl": pluralOneOther,
	"he": pluralOneOther,
	"hu": pluralOneOther,
	"lt": pluralOneOther,
	"lv": pluralOneOther,
	"nb": pluralOneOther,
	"oc": pluralOneOther,
	"ro": pluralOneOther,
}

// pluralForm is the form one count selects in one locale.
type pluralForm int

const (
	formOne pluralForm = iota
	formFew
	formMany
	formOther
)

// prefix is the catalogue-key prefix that carries an extra plural form: the
// "few" and "many" messages are stored as plural_few.<key> and
// plural_many.<key>, because the ordinary catalogues must stay key-identical to
// English. It is empty for the forms English already has.
func (f pluralForm) prefix() string {
	switch f {
	case formFew:
		return "plural_few."
	case formMany:
		return "plural_many."
	}
	return ""
}

// form returns which plural form n takes under the rule.
//
// A negative count is treated as its magnitude, which is what CLDR does: -1
// is a singular in every locale here. The French and Portuguese "0 is a
// singular" refinement is deliberately not applied — the UI reads "0 results",
// which is also what the two-form catalogues were written for.
func (r pluralRule) form(n int) pluralForm {
	if n < 0 {
		n = -n
	}
	switch r {
	case pluralSlavic:
		switch {
		case n%10 == 1 && n%100 != 11:
			return formOne
		case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
			return formFew
		}
		return formMany
	case pluralSingle:
		return formOther
	case pluralCzechSlovak:
		switch {
		case n == 1:
			return formOne
		case n >= 2 && n <= 4:
			return formFew
		}
		return formOther
	case pluralPolish:
		switch {
		case n == 1:
			return formOne
		case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
			return formFew
		}
		return formOther
	}
	if n == 1 {
		return formOne
	}
	return formOther
}

// pluralRuleFor returns the plural rule for a resolved locale code, English's
// rule for anything else.
func pluralRuleFor(locale string) pluralRule {
	if rule, ok := pluralRules[locale]; ok {
		return rule
	}
	return pluralOneOther
}

// Plural returns the message for n in the bundle's locale: oneKey when the
// count is a singular, otherKey otherwise, with n substituted for the %d in the
// message.
//
// Two arguments are enough for every locale in the catalogue: Russian needs a
// third form, and it is found by convention — the few form of otherKey is
// looked up as plural_few.<otherKey> and the many form as
// plural_many.<otherKey>, and a locale that has no such override simply uses
// otherKey. That keeps a template that renders a count down to one expression:
//
//	{{plural 3 "results.count_one" "results.count"}}   3 results, 3 результата
//
// A locale with a single plural form (tr, id, zh, hi) always uses otherKey, so
// the general form is the one that reads correctly for every count. Keys that
// no catalogue has fall back to English and then to the key itself, exactly like
// T, and a message without a %d is returned unformatted instead of picking up
// fmt's %!(EXTRA int=3) suffix.
func (b *Bundle) Plural(n int, oneKey, otherKey string) string {
	form := pluralRuleFor(b.Locale()).form(n)
	if form == formOne {
		return b.say(oneKey, n)
	}
	if prefix := form.prefix(); prefix != "" {
		// A locale with a third form looks for its own text first — Russian's
		// plural_few./plural_many. messages — and uses the general message,
		// which every catalogue has, when there is none.
		if text, ok := b.message(prefix+otherKey, n); ok {
			return text
		}
	}
	return b.say(otherKey, n)
}

// PluralMany is Plural with the third form spelled out, for callers that keep
// their own key names instead of relying on the derived plural_few.<key> and
// plural_many.<key> lookups.
//
// fewKey is the general plural form: it is used for every count that is not
// exactly one in the two-form locales, and for every count in the single-form
// locales. manyKey is only consulted where the rule has a many form; if no
// catalogue has that key the general form is used instead, so the same call
// reads correctly in English and in Russian.
func (b *Bundle) PluralMany(n int, oneKey, fewKey, manyKey string) string {
	switch pluralRuleFor(b.Locale()).form(n) {
	case formOne:
		return b.say(oneKey, n)
	case formMany:
		if text, ok := b.message(manyKey, n); ok {
			return text
		}
	}
	return b.say(fewKey, n)
}

// pluralLookup finds the text for key, consulting the locale's extra plural
// forms before the ordinary catalogue chain.
func (b *Bundle) pluralLookup(key string) (string, bool) {
	if key == "" {
		return "", false
	}
	if text, ok := pluralOverrides[b.Locale()][key]; ok && text != "" {
		return text, true
	}
	return lookup(b.Locale(), key)
}

// message resolves key and substitutes n.
func (b *Bundle) message(key string, n int) (string, bool) {
	text, ok := b.pluralLookup(key)
	if !ok {
		return "", false
	}
	return formatCount(text, n), true
}

// say renders key with n substituted, or returns the key itself when no
// catalogue has it.
func (b *Bundle) say(key string, n int) string {
	if text, ok := b.message(key, n); ok {
		return text
	}
	return key
}

// formatCount substitutes n for the message's verb. A message without a verb is
// left alone: Sprintf would append %!(EXTRA int=3) to it.
func formatCount(text string, n int) string {
	if !strings.Contains(text, "%") {
		return text
	}
	return fmt.Sprintf(text, n)
}

// numberFormat is how one locale writes a number: the separator between groups
// of three integer digits and the one before the fraction.
type numberFormat struct {
	group   string
	decimal string
}

// numberFormats maps a locale to its number separators.
//
// de, es, it, nl, pt and ru group with a point and use a comma for decimals;
// en, zh, hi, tr and id do the opposite. French groups with a no-break space
// (U+00A0) — CLDR's narrower U+202F is a typographic refinement this UI does not
// need, and a break space would split a number across lines.
//
// Turkish and Indonesian press convention is actually the other way round
// (1.234,5); they follow the instance's documented format table instead, which
// keeps them in step with English, Hindi and Chinese.
var numberFormats = map[string]numberFormat{
	"en": {group: ",", decimal: "."},
	"zh": {group: ",", decimal: "."},
	"hi": {group: ",", decimal: "."},
	"tr": {group: ",", decimal: "."},
	"id": {group: ",", decimal: "."},
	"de": {group: ".", decimal: ","},
	"es": {group: ".", decimal: ","},
	"it": {group: ".", decimal: ","},
	"nl": {group: ".", decimal: ","},
	"pt": {group: ".", decimal: ","},
	"ru": {group: ".", decimal: ","},
	"fr": {group: "\u00a0", decimal: ","},
	// The rest of the catalogue, grouped the way CLDR groups them:
	// no-break space in the Nordic, Baltic and Cyrillic locales,
	// a point in Central Europe and the Romance languages,
	// a comma where the decimal separator is a point.
	"pl":      {group: " ", decimal: ","},
	"sv":      {group: " ", decimal: ","},
	"fi":      {group: " ", decimal: ","},
	"nb":      {group: " ", decimal: ","},
	"cs":      {group: " ", decimal: ","},
	"sk":      {group: " ", decimal: ","},
	"et":      {group: " ", decimal: ","},
	"lv":      {group: " ", decimal: ","},
	"lt":      {group: " ", decimal: ","},
	"hu":      {group: " ", decimal: ","},
	"uk":      {group: " ", decimal: ","},
	"bg":      {group: " ", decimal: ","},
	"eo":      {group: " ", decimal: ","},
	"oc":      {group: " ", decimal: ","},
	"af":      {group: " ", decimal: ","},
	"szl":     {group: " ", decimal: ","},
	"tt":      {group: " ", decimal: ","},
	"da":      {group: ".", decimal: ","},
	"ca":      {group: ".", decimal: ","},
	"eu":      {group: ".", decimal: ","},
	"gl":      {group: ".", decimal: ","},
	"ro":      {group: ".", decimal: ","},
	"sl":      {group: ".", decimal: ","},
	"sr":      {group: ".", decimal: ","},
	"hr":      {group: ".", decimal: ","},
	"pap":     {group: ".", decimal: ","},
	"vi":      {group: ".", decimal: ","},
	"pt-br":   {group: ".", decimal: ","},
	"cy":      {group: ",", decimal: "."},
	"ga":      {group: ",", decimal: "."},
	"he":      {group: ",", decimal: "."},
	"ms":      {group: ",", decimal: "."},
	"fil":     {group: ",", decimal: "."},
	"bn":      {group: ",", decimal: "."},
	"ml":      {group: ",", decimal: "."},
	"ta":      {group: ",", decimal: "."},
	"te":      {group: ",", decimal: "."},
	"si":      {group: ",", decimal: "."},
	"th":      {group: ",", decimal: "."},
	"bo":      {group: ",", decimal: "."},
	"dv":      {group: ",", decimal: "."},
	"ia":      {group: ",", decimal: "."},
	"zh-hant": {group: ",", decimal: "."},
	"pa":      {group: ",", decimal: "."},
}

// numberDecimals is how many fraction digits Number keeps before trailing zeros
// are trimmed. Two covers what the UI shows: scores with one decimal, timings
// with two.
const numberDecimals = 2

// Number formats v the way the bundle's locale writes numbers: 1234.5 is
// "1,234.5" in English and "1.234,5" in German.
//
// The value is rounded to two decimals and trailing zeros are dropped, so 42
// renders as "42", not "42.00". A number that is not finite (NaN, ±Inf) is
// handed back in Go's spelling rather than grouped, because it is not a
// quantity to count with.
func (b *Bundle) Number(v float64) string {
	f, ok := numberFormats[b.Locale()]
	if !ok {
		f = numberFormats[DefaultLocale]
	}
	return f.format(v)
}

// format renders v with the locale's separators.
func (f numberFormat) format(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return strconv.FormatFloat(v, 'g', -1, 64)
	}
	text := strconv.FormatFloat(v, 'f', numberDecimals, 64)
	if strings.Contains(text, ".") {
		text = strings.TrimRight(text, "0")
		text = strings.TrimSuffix(text, ".")
	}
	negative := strings.HasPrefix(text, "-")
	text = strings.TrimPrefix(text, "-")
	integer, fraction, hasFraction := strings.Cut(text, ".")
	// A value that rounds to zero is zero, not "-0".
	if integer == "0" && (!hasFraction || fraction == "") {
		negative = false
	}
	integer = groupDigits(integer, f.group)
	if negative {
		integer = "-" + integer
	}
	if !hasFraction {
		return integer
	}
	return integer + f.decimal + fraction
}

// groupDigits inserts sep between groups of three digits, right to left:
// "1234567" becomes "1,234,567" with "," and "1.234.567" with ".".
func groupDigits(digits, sep string) string {
	if sep == "" || len(digits) <= 3 {
		return digits
	}
	var b strings.Builder
	b.Grow(len(digits) + len(digits)/3*len(sep))
	lead := len(digits) % 3
	if lead == 0 {
		lead = 3
	}
	b.WriteString(digits[:lead])
	for i := lead; i < len(digits); i += 3 {
		b.WriteString(sep)
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}

// dateFormat is how one locale writes a calendar date.
type dateFormat struct {
	// pattern spells the date out with these tokens: {d} day, {dd}
	// zero-padded day, {m} month number, {mm} zero-padded month, {M} month
	// abbreviation, {y} year.
	pattern string
	// months holds the abbreviated month names, January first, for patterns
	// that spell the month out. Purely numeric patterns leave it empty.
	months [12]string
}

// dateFormats maps a locale to its date pattern and month names.
//
// German and Russian write 27.12.2026; English, Spanish, Portuguese, Italian,
// French, Dutch, Hindi, Turkish and Indonesian spell the month out
// (27 Dec 2026, 27 dic 2026, 27 दिसंबर 2026); Chinese has no separators at all
// and writes 2026年12月27日. Abbreviations here are the ones that are used
// without a trailing full stop, except in French, where "déc." carries one.
var dateFormats = map[string]dateFormat{
	"en": {pattern: "{d} {M} {y}", months: [12]string{
		"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec",
	}},
	"de": {pattern: "{dd}.{mm}.{y}"},
	"ru": {pattern: "{dd}.{mm}.{y}"},
	"es": {pattern: "{d} {M} {y}", months: [12]string{
		"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic",
	}},
	"pt": {pattern: "{d} {M} {y}", months: [12]string{
		"jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez",
	}},
	"it": {pattern: "{d} {M} {y}", months: [12]string{
		"gen", "feb", "mar", "apr", "mag", "giu", "lug", "ago", "set", "ott", "nov", "dic",
	}},
	"fr": {pattern: "{d} {M} {y}", months: [12]string{
		"janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc.",
	}},
	"nl": {pattern: "{d} {M} {y}", months: [12]string{
		"jan", "feb", "mrt", "apr", "mei", "jun", "jul", "aug", "sep", "okt", "nov", "dec",
	}},
	"tr": {pattern: "{d} {M} {y}", months: [12]string{
		"Oca", "Şub", "Mar", "Nis", "May", "Haz", "Tem", "Ağu", "Eyl", "Eki", "Kas", "Ara",
	}},
	"id": {pattern: "{d} {M} {y}", months: [12]string{
		"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des",
	}},
	"hi": {pattern: "{d} {M} {y}", months: [12]string{
		"जनवरी", "फ़रवरी", "मार्च", "अप्रैल", "मई", "जून", "जुलाई", "अगस्त", "सितंबर", "अक्टूबर", "नवंबर", "दिसंबर",
	}},
	"zh":      {pattern: "{y}年{m}月{d}日"},
	"zh-hant": {pattern: "{y}年{m}月{d}日"},
	// Day-month-year with dots: the Central European and Cyrillic convention.
	"bg":  {pattern: "{dd}.{mm}.{y}"},
	"hr":  {pattern: "{dd}.{mm}.{y}"},
	"sr":  {pattern: "{dd}.{mm}.{y}"},
	"uk":  {pattern: "{dd}.{mm}.{y}"},
	"sl":  {pattern: "{dd}.{mm}.{y}"},
	"sk":  {pattern: "{dd}.{mm}.{y}"},
	"cs":  {pattern: "{dd}.{mm}.{y}"},
	"ro":  {pattern: "{dd}.{mm}.{y}"},
	"hu":  {pattern: "{y}.{mm}.{dd}."},
	"pl":  {pattern: "{dd}.{mm}.{y}"},
	"lv":  {pattern: "{dd}.{mm}.{y}"},
	"lt":  {pattern: "{y}-{mm}-{dd}"},
	"et":  {pattern: "{dd}.{mm}.{y}"},
	"fi":  {pattern: "{dd}.{mm}.{y}"},
	"da":  {pattern: "{dd}.{mm}.{y}"},
	"nb":  {pattern: "{dd}.{mm}.{y}"},
	"sv":  {pattern: "{y}-{mm}-{dd}"},
	"tt":  {pattern: "{dd}.{mm}.{y}"},
	"szl": {pattern: "{dd}.{mm}.{y}"},
	// Slash-separated day-first.
	"bn":    {pattern: "{dd}/{mm}/{y}"},
	"ca":    {pattern: "{dd}/{mm}/{y}"},
	"cy":    {pattern: "{dd}/{mm}/{y}"},
	"dv":    {pattern: "{dd}/{mm}/{y}"},
	"ga":    {pattern: "{dd}/{mm}/{y}"},
	"gl":    {pattern: "{dd}/{mm}/{y}"},
	"he":    {pattern: "{dd}/{mm}/{y}"},
	"ia":    {pattern: "{dd}/{mm}/{y}"},
	"ml":    {pattern: "{dd}/{mm}/{y}"},
	"ms":    {pattern: "{dd}/{mm}/{y}"},
	"oc":    {pattern: "{dd}/{mm}/{y}"},
	"pa":    {pattern: "{dd}/{mm}/{y}"},
	"ta":    {pattern: "{dd}/{mm}/{y}"},
	"te":    {pattern: "{dd}/{mm}/{y}"},
	"th":    {pattern: "{dd}/{mm}/{y}"},
	"vi":    {pattern: "{dd}/{mm}/{y}"},
	"pt-br": {pattern: "{dd}/{mm}/{y}"},
	"pap":   {pattern: "{dd}-{mm}-{y}"},
	// Month-first where that is the convention.
	"fil": {pattern: "{mm}/{dd}/{y}"},
	"eu":  {pattern: "{y}/{mm}/{dd}"},
	"si":  {pattern: "{y}/{mm}/{dd}"},
	// ISO order.
	"af": {pattern: "{y}-{mm}-{dd}"},
	"bo": {pattern: "{y}-{mm}-{dd}"},
	"eo": {pattern: "{y}-{mm}-{dd}"},
}

// Date formats t the way the bundle's locale writes a calendar date: 27 Dec 2026
// in English, 27.12.2026 in German and Russian, 27 dic 2026 in Spanish, 27 dic
// 2026 in Italian, 2026年12月27日 in Chinese.
//
// The time is used exactly as given: no zone conversion happens here, so the
// caller passes the timestamp in the zone it should be displayed in. The clock
// is not localised — this is a calendar date, not a timestamp.
func (b *Bundle) Date(t time.Time) string {
	f, ok := dateFormats[b.Locale()]
	if !ok {
		f = dateFormats[DefaultLocale]
	}
	return f.format(t)
}

// format renders t with the locale's pattern.
func (f dateFormat) format(t time.Time) string {
	month, monthNumber := f.monthName(t.Month())
	// The replacer substitutes in the order the pairs are listed, so the
	// two-letter tokens must come before the one-letter ones they contain.
	replacer := strings.NewReplacer(
		"{dd}", fmt.Sprintf("%02d", t.Day()),
		"{d}", strconv.Itoa(t.Day()),
		"{mm}", fmt.Sprintf("%02d", monthNumber),
		"{m}", strconv.Itoa(monthNumber),
		"{M}", month,
		"{y}", strconv.Itoa(t.Year()),
	)
	return replacer.Replace(f.pattern)
}

// monthName returns the abbreviation for m and its number. A locale without
// month names gets the number back, which is what its numeric pattern needs.
func (f dateFormat) monthName(m time.Month) (string, int) {
	number := int(m)
	if number < 1 || number > 12 {
		// time.Month is always 1..12; this keeps a zero value safe rather than
		// panicking on the array index.
		return "", number
	}
	if name := f.months[number-1]; name != "" {
		return name, number
	}
	return strconv.Itoa(number), number
}
