// Package i18n carries metasucherengine's UI message catalogues and the Accept-Language
// negotiation that picks one.
//
// SearXNG solves this with Flask-Babel and gettext: a compiled .mo file per
// locale. metasucherengine needs the same user-visible behaviour without a build step or
// a translation toolchain, so a catalogue is a plain Go map from a stable
// message key to an fmt template, and the supported locales live in catalog.go.
// Nothing here touches the network, the disk or the environment. Plural forms,
// numbers and dates are in formats.go.
//
// Rules the package keeps:
//
//   - English is the source of truth. Every other catalogue must carry exactly
//     the same key set (the tests fail otherwise) and a missing key falls back
//     to the English text, then to the key itself, so a broken catalogue
//     degrades to readable English instead of an empty element.
//   - A locale code is matched leniently: "de", "de-DE" and "de_AT" all select
//     the German catalogue, because the UI does not have regional variants
//     yet. An unsupported code ("ja") is not an error — it is simply
//     English.
//   - Only UI text lives here. Engine output, result snippets and technical
//     labels (JSON, RSS) are never translated.
//
// Typical use in a handler:
//
//	locale := i18n.Detect(r.Header.Get("Accept-Language"), stored.Language)
//	bundle := i18n.New(locale)
//	w.Header().Set("Content-Language", bundle.Locale())
//	title := bundle.T("common.preferences")
//
// Bundle.T has the signature text/template and html/template expect for a
// function, so it can be installed directly:
//
//	tmpl.Funcs(template.FuncMap{"t": bundle.T})
package i18n

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Limits on Accept-Language parsing. A browser sends a handful of entries; the
// bounds stop a hostile header from turning into unbounded work and are far
// above anything a real client sends.
const (
	// maxRanges is how many entries of one header are considered.
	maxRanges = 32
	// maxRangeLen bounds one language range. BCP 47 tags are much shorter.
	maxRangeLen = 64
	// qualityMax is a q-value of 1.0 expressed in thousandths, so q-values can
	// be compared as integers instead of floats.
	qualityMax = 1000
)

// Locales returns the supported UI locales in display order: the language
// picker can use it as-is.
//
// The result is a copy, so callers may sort or truncate it without disturbing
// the package.
func Locales() []string {
	return append([]string(nil), localeNames...)
}

// Detect picks the UI locale for a request.
//
// stored is the visitor's saved language (the preferences cookie). It wins
// whenever it names a supported locale, because an explicit choice outranks a
// header — that is what makes the language picker stick. Otherwise the
// Accept-Language header is parsed with its q-values honoured, and anything
// unusable ends at DefaultLocale. The return value is always one of Locales().
func Detect(acceptLanguage, stored string) string {
	if locale := normalizeLocale(stored); locale != "" {
		return locale
	}
	for _, r := range parseAcceptLanguage(acceptLanguage) {
		if r.wildcard {
			// "*" means "anything you have": serve the default rather than
			// guessing at an arbitrary translation.
			return DefaultLocale
		}
		if locale := normalizeLocale(r.tag); locale != "" {
			return locale
		}
	}
	return DefaultLocale
}

// T translates key for locale and formats the result with args.
//
// The lookup is: the locale's own text, then the English text, then the key
// itself. Formatting only happens when args are given, so a template that
// happens to contain a percent sign survives an argument-free call. A missing
// key is returned verbatim — never formatted — because fmt would turn the
// arguments into %!d(MISSING) noise instead of a readable fallback.
func T(locale, key string, args ...any) string {
	return translate(locale, key, args)
}

// Has reports whether locale has its own translation for key.
//
// It answers "is this string translated into this language", not "will T
// return something": for a supported locale with a complete catalogue the two
// agree, but an English-only key is not reported as present in German, so a
// caller can fall back deliberately.
func Has(locale, key string) bool {
	text, ok := catalogues[normalizeLocale(locale)][key]
	return ok && text != ""
}

// Keys returns every message key, sorted.
//
// The list is the English key set; the other catalogues are expected to match
// it exactly.
func Keys() []string {
	keys := make([]string, 0, len(englishCatalogue))
	for key := range englishCatalogue {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// Bundle is one locale's view of the catalogue: the object a template needs.
//
// A nil *Bundle is usable and behaves like an English bundle, so a handler
// that forgot to build one renders English instead of panicking.
type Bundle struct {
	locale string
}

// New returns the bundle for locale, falling back to DefaultLocale. The code
// is matched leniently: New("de-CH") and New("DE") both give the German
// catalogue, and New("ja") gives English.
func New(locale string) *Bundle {
	if resolved := normalizeLocale(locale); resolved != "" {
		return &Bundle{locale: resolved}
	}
	return &Bundle{locale: DefaultLocale}
}

// Locale returns the resolved locale code, suitable for the lang attribute of
// the html element and for Content-Language. It is never empty.
func (b *Bundle) Locale() string {
	if b == nil || b.locale == "" {
		return DefaultLocale
	}
	return b.locale
}

// T translates key within the bundle's locale. See the package-level T for the
// fallback rules; the method exists so a bundle can be dropped into a
// template.FuncMap as "t".
func (b *Bundle) T(key string, args ...any) string {
	return translate(b.Locale(), key, args)
}

// translate implements the fallback chain: locale, then English, then the key.
func translate(locale, key string, args []any) string {
	text, ok := lookup(locale, key)
	if !ok {
		return key
	}
	if len(args) == 0 {
		return text
	}
	return fmt.Sprintf(text, args...)
}

// lookup finds the best text for key. The second result is false when neither
// the requested locale nor English has it.
func lookup(locale, key string) (string, bool) {
	if key == "" {
		return "", false
	}
	if text, ok := catalogues[normalizeLocale(locale)][key]; ok && text != "" {
		return text, true
	}
	if text, ok := englishCatalogue[key]; ok && text != "" {
		return text, true
	}
	return "", false
}

// localeAliases maps a full tag onto a catalogue that differs from its primary
// subtag: Brazilian Portuguese, Traditional Chinese, Norwegian Bokmål. The
// lookup only applies when that catalogue exists, so an alias never invents a
// locale.
var localeAliases = map[string]string{
	"pt-br":   "pt-br",
	"zh-hant": "zh-hant",
	"zh-tw":   "zh-hant",
	"zh-hk":   "zh-hant",
	"zh-mo":   "zh-hant",
	"zh-hans": "zh",
	"zh-cn":   "zh",
	"zh-sg":   "zh",
	"nb-no":   "nb",
	"no":      "nb",
	"el-gr":   "el",
}

// Canonical returns the catalogue key a locale code resolves to, or "" when no
// catalogue matches. Callers use it to tell "this language has a UI" apart from
// "this code is only a search language".
func Canonical(locale string) string {
	return normalizeLocale(locale)
}

// rtlLocales are the right-to-left languages in the catalogue. The templates
// carry dir="rtl" for them and the stylesheet uses logical properties, so a
// translation does not need its own layout.
var rtlLocales = map[string]bool{"ar": true, "fa": true, "he": true, "dv": true}

// IsRTL reports whether a locale is written right-to-left.
//
// The answer follows the language, not the catalogue: a right-to-left language
// with no translation yet still needs the page to read in the right direction, so
// this looks at the primary subtag instead of going through normalizeLocale.
func IsRTL(locale string) bool {
	lowered := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(locale), "_", "-"))
	primary, _, _ := strings.Cut(lowered, "-")
	return rtlLocales[primary]
}

// normalizeLocale maps a locale code to a supported catalogue name, or to ""
// when there is none. Matching is on the primary subtag and ignores case and
// POSIX separators: "de-DE", "DE" and "de_AT" all give "de".
func normalizeLocale(locale string) string {
	locale = strings.ToLower(strings.TrimSpace(locale))
	if locale == "" {
		return ""
	}
	locale = strings.ReplaceAll(locale, "_", "-")
	if alias, ok := localeAliases[locale]; ok {
		if _, exists := catalogues[alias]; exists {
			return alias
		}
	}
	primary, _, _ := strings.Cut(locale, "-")
	if _, ok := catalogues[primary]; !ok {
		return ""
	}
	return primary
}

// languageRange is one entry of an Accept-Language header.
type languageRange struct {
	// tag is the lower-cased language range; unused for a wildcard.
	tag string
	// wildcard marks "*", which matches any language.
	wildcard bool
	// quality is the q-value in thousandths (1..1000). Entries with q=0 are
	// dropped while parsing: q=0 is an explicit refusal, not a weak preference.
	quality int
}

// parseAcceptLanguage returns the acceptable language ranges, best first.
//
// Ties keep the header order, which is what RFC 9110 asks for: the client lists
// its preferences in decreasing order and q-values only refine that. Malformed
// entries are ignored instead of being given full weight.
func parseAcceptLanguage(header string) []languageRange {
	if strings.TrimSpace(header) == "" {
		return nil
	}
	ranges := make([]languageRange, 0, 8)
	for _, part := range strings.Split(header, ",") {
		if len(ranges) >= maxRanges {
			break
		}
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		entry := languageRange{tag: part, quality: qualityMax}
		if split, ok := cutParams(part); ok {
			entry.tag = split.tag
			entry.quality = parseQuality(split.params)
		}
		if entry.tag == "" || len(entry.tag) > maxRangeLen {
			continue
		}
		entry.tag = strings.ToLower(entry.tag)
		// A few clients send POSIX codes ("zh_CN"); accept them like BCP 47
		// tags instead of discarding a perfectly clear preference.
		entry.tag = strings.ReplaceAll(entry.tag, "_", "-")
		if entry.tag == "*" {
			entry.wildcard = true
		} else if !isLanguageTag(entry.tag) {
			continue
		}
		if entry.quality <= 0 {
			continue
		}
		ranges = append(ranges, entry)
	}
	sort.SliceStable(ranges, func(i, j int) bool { return ranges[i].quality > ranges[j].quality })
	return ranges
}

// tagParams is a header entry split into its language range and its parameters.
type tagParams struct {
	tag    string
	params string
}

// cutParams splits "de-DE;q=0.8" into "de-DE" and "q=0.8". The second result is
// false when the entry carries no parameters.
func cutParams(entry string) (tagParams, bool) {
	tag, params, ok := strings.Cut(entry, ";")
	if !ok {
		return tagParams{tag: entry}, false
	}
	return tagParams{tag: strings.TrimSpace(tag), params: params}, true
}

// parseQuality reads the q-value from a parameter list and returns it in
// thousandths. No q parameter means 1.0. An unparsable q-value, a negative one
// or an explicit 0 are all treated as a refusal (0), so a broken entry cannot
// outrank a well-formed one.
func parseQuality(params string) int {
	for _, param := range strings.Split(params, ";") {
		name, value, ok := strings.Cut(param, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(name), "q") {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"`)
		q, err := strconv.ParseFloat(value, 64)
		if err != nil || q <= 0 {
			return 0
		}
		if q > 1 {
			q = 1
		}
		return int(q*qualityMax + 0.5)
	}
	return qualityMax
}

// isLanguageTag reports whether tag looks like a BCP 47 language range: an
// alphanumeric primary subtag followed by alphanumeric subtags. tag must
// already be lower-cased. Anything else ("de/DE", "en US") is dropped rather
// than guessed at.
func isLanguageTag(tag string) bool {
	for i := 0; i < len(tag); i++ {
		c := tag[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			continue
		}
		return false
	}
	primary, rest, _ := strings.Cut(tag, "-")
	if len(primary) < 2 || len(primary) > 8 {
		return false
	}
	if rest == "" {
		return true
	}
	for _, sub := range strings.Split(rest, "-") {
		if sub == "" || len(sub) > 8 {
			return false
		}
	}
	return true
}
