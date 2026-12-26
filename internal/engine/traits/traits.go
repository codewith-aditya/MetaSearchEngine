// SPDX-License-Identifier: AGPL-3.0-or-later

// Package traits ports SearXNG's *engine traits*: for each engine, the table
// that maps a SearXNG locale ("de", "de-DE", "zh-Hant") to the value the origin
// engine itself expects -- "lang_de" for google's `lr`, "de-de" for bing's
// `mkt`, "de_DE" for qwant's `locale`, "de" for the wikipedia subdomain, and so
// on.  Sending an engine a locale it does not know is why `:de` and `:zh-CN` are
// not always honoured (PORTING.md lists this package as the fix).
//
// Upstream keeps the tables in searx/data/engine_traits.json (regenerated
// periodically by searx/scheduler.py from the origin engines) and resolves a
// user locale in searx/locales.py:get_engine_locale.  This package carries a
// static port of those tables plus an optional runtime overlay (overlay.go) that
// a scheduler can refresh from upstream's file, and it is deliberately narrower
// than upstream in three ways:
//
//   - data.go carries a filtered copy of the upstream file: the eight engines
//     whose tables this port covers (google, bing, duckduckgo, brave, wikipedia,
//     mojeek, qwant, startpage), reduced to 48 of the most common languages.  The
//     long tail -- roughly 130 languages per table, including regional and
//     historical ones -- was dropped to keep the package small;
//   - get_engine_locale's babel-driven narrowing is not ported.  Upstream
//     throws the whole CLDR territory <-> language graph at a lookup (a locale
//     is matched by territory first, then by the official language of the
//     territory, then by the language's most populous territories).  That needs
//     babel and its data files; here a lookup degrades exactly one step: the
//     exact locale, then its language ("de-AT" -> "de"), then nothing.  "Then
//     nothing" is the important part: the caller learns that the engine has no
//     value for what the user asked for and can apply its own default, which is
//     what SearXNG's engines do with the `default` argument of get_language;
//   - data.go is a snapshot: it cannot notice that an engine changed its
//     vocabulary.  internal/scheduler closes that gap at run time by fetching the
//     upstream file and installing it as an overlay, which is consulted before
//     the static table; data.go stays the fallback and is still regenerated from
//     the upstream JSON rather than patched by hand.
//
// Lookup rules, applied identically by [Language] and [Region]:
//
//  1. the locale as given -- "de-DE";
//  2. the same locale in SearXNG's canonical spelling, which normalises case
//     and the separator (a script is joined with '_', a territory with '-':
//     "de-de" and "de_DE" both become "de-DE", "zh-Hant" becomes "zh_Hant");
//  3. the locale's language alone -- "de-AT" -> "de".
//
// Everything else is a miss.  Locales that are not locale tags at all ("", "x",
// "zh-classical") are only ever matched verbatim.
//
// SearXNG's "all" language (the UI's "Default language") is handled through
// each engine's upstream all_locale value, so Language(engine, "all") returns
// the engine's own "everything" value (google "ZZ", duckduckgo "wt-wt") when it
// has one.
//
// Two gaps are worth naming.  Startpage's language table is not ported: its
// values are names rather than codes ("english", "deutsch", "jiantizhongwen"),
// and nothing in this repository sends them yet -- Region("startpage", ...) is
// complete.  Engine-specific extras (upstream's `custom` block: duckduckgo's
// lang_region pairs, wikipedia's netloc map, mojeek's "all" values) are not
// ported either.
//
// All data is AGPL-3.0-or-later, like this repository, and comes from
// https://github.com/searxng/searxng (searx/data/engine_traits.json).
package traits

import (
	"slices"
	"strings"
)

// allLocale is SearXNG's locale value for "no language preference"; upstream
// maps it through EngineTraits.all_locale.
const allLocale = "all"

// Table is one engine's ported trait table.  Both maps go from a SearXNG locale
// to the engine's own vocabulary, and both may be nil when the engine has no
// table of that kind (bing and qwant publish region/market codes only, brave
// only a country code, google both).  Treat them as read-only: [Get] hands out
// the shared maps, not copies.
type Table struct {
	// Languages maps a SearXNG locale to the engine's language value: "de" ->
	// "lang_de" (google, the `lr` parameter) or "de" -> "de_DE" (duckduckgo,
	// the `ad` cookie).
	Languages map[string]string

	// Regions maps a SearXNG locale to the engine's region value: "de-DE" ->
	// "DE" (google, `cr`/`gl`), "de-DE" -> "de-de" (bing `mkt`, duckduckgo
	// `kl`), "de-DE" -> "de_DE" (qwant `locale`, startpage `country`).
	Regions map[string]string
}

// Get returns the ported trait table for engine.  The engine may be named the
// way settings.yml names it ("google_images") or the way upstream's JSON names
// it ("google images"); both resolve to the same table.  The second result is
// false for an engine without a ported table, and the returned Table is then
// zero.
func Get(engine string) (Table, bool) {
	table, _, ok := lookup(engine)
	return table, ok
}

// Language returns the engine's language value for locale -- what goes into
// google's `lr`, duckduckgo's `ad` cookie, the wikipedia subdomain.  Engines
// without a language table (bing, brave, qwant, startpage) always miss.
//
// It tries the locale as given, then its canonical spelling, then its language
// alone ("de-AT" -> "de"), and reports false when the engine has no value for
// it.  An empty locale, an unknown language and an engine without a language
// table are all misses; callers apply their own default.
func Language(engine, locale string) (code string, ok bool) {
	// The runtime overlay (see overlay.go) is consulted first, the static table
	// is the fallback, one lookup at a time: a refresh from upstream can add a
	// resolution, never remove one.
	if code, ok := overlayLanguage(engine, locale); ok {
		return code, true
	}
	table, name, found := lookup(engine)
	if !found {
		return "", false
	}
	if code, ok := allValue(name, locale); ok {
		return code, true
	}
	return resolve(table.Languages, locale)
}

// Region returns the engine's region value for locale -- google's `cr`/`gl`,
// bing's `mkt`, duckduckgo's `kl`, qwant's `locale`, startpage's `country`.
// The lookup rules are the same as [Language]'s: exact locale, canonical
// spelling, then the language alone.
func Region(engine, locale string) (code string, ok bool) {
	// Same order as [Language]: overlay first, static table on a miss.
	if code, ok := overlayRegion(engine, locale); ok {
		return code, true
	}
	table, name, found := lookup(engine)
	if !found {
		return "", false
	}
	if code, ok := allValue(name, locale); ok {
		return code, true
	}
	return resolve(table.Regions, locale)
}

// Engines returns the sorted names [Get] accepts: the engines with a ported
// table plus the aliases that share one.  The slice is a fresh copy.
func Engines() []string {
	out := make([]string, 0, len(engineTraits)+len(engineAliases))
	for name := range engineTraits {
		out = append(out, name)
	}
	for name := range engineAliases {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// Locales returns every SearXNG locale engine has a value for -- the sorted
// union of the language and region keys -- or nil when the engine is unknown.
// The slice is a fresh copy.
func Locales(engine string) []string {
	table, _, found := lookup(engine)
	if !found {
		return nil
	}
	out := make([]string, 0, len(table.Languages)+len(table.Regions))
	seen := make(map[string]struct{}, len(table.Languages)+len(table.Regions))
	for _, m := range []map[string]string{table.Languages, table.Regions} {
		for locale := range m {
			if _, dup := seen[locale]; dup {
				continue
			}
			seen[locale] = struct{}{}
			out = append(out, locale)
		}
	}
	slices.Sort(out)
	return out
}

// lookup resolves an engine key to its table and to the engine name the rest of
// the package knows it by (aliases resolve to their parent).  Engine names are
// compared loosely: case, surrounding space and the "google images" / "google.images"
// spellings upstream uses all end up as "google_images".
func lookup(engine string) (Table, string, bool) {
	key := normaliseEngine(engine)
	if table, ok := engineTraits[key]; ok {
		return table, key, true
	}
	if parent, ok := engineAliases[key]; ok {
		if table, ok := engineTraits[parent]; ok {
			return table, parent, true
		}
	}
	return Table{}, "", false
}

func normaliseEngine(engine string) string {
	engine = strings.ToLower(strings.TrimSpace(engine))
	return strings.NewReplacer(" ", "_", ".", "_").Replace(engine)
}

// allValue implements upstream's EngineTraits.all_locale for engines that have
// one; "all" is a locale SearXNG uses but no engine publishes as a row.
func allValue(engine, locale string) (string, bool) {
	if !strings.EqualFold(strings.TrimSpace(locale), allLocale) {
		return "", false
	}
	code, ok := engineAllLocales[engine]
	return code, ok
}

// resolve applies the lookup rules to one table: exact, canonical, then
// language-only.  Insertion order of the candidate list is the priority order.
func resolve(table map[string]string, locale string) (string, bool) {
	if len(table) == 0 {
		return "", false
	}
	locale = strings.TrimSpace(locale)
	if locale == "" {
		return "", false
	}
	candidates := localeCandidates(locale)
	for _, candidate := range candidates {
		if code, ok := table[candidate]; ok {
			return code, true
		}
	}
	for _, candidate := range candidates {
		language := languageOf(candidate)
		if language == candidate {
			continue
		}
		if code, ok := table[language]; ok {
			return code, true
		}
	}
	return "", false
}

// localeCandidates lists the spellings a lookup tries, in priority order: the
// locale as given, its canonical form, and the canonical form with the other
// separator.  Upstream keys use '-' for territories but '_' for scripts, so a
// key spelled "de-DE" has to answer to "de_DE" and "zh_Hans" to "zh-Hans".
func localeCandidates(locale string) []string {
	out := make([]string, 0, 4)
	add := func(candidate string) {
		if candidate == "" || slices.Contains(out, candidate) {
			return
		}
		out = append(out, candidate)
	}
	add(locale)
	canonical := canonicalLocale(locale)
	if canonical == "" {
		return out
	}
	add(canonical)
	add(strings.ReplaceAll(canonical, "-", "_"))
	add(strings.ReplaceAll(canonical, "_", "-"))
	return out
}

// canonicalLocale rewrites a locale tag into the spelling SearXNG uses: lower
// case language, Title-Case script joined with '_', upper case territory joined
// with '-' ("de-DE", "zh_Hans", "zh_Hans-CN").  It only normalises the shape of
// the tag -- it does not know which languages exist, unlike babel -- and returns
// "" for anything that is not a language tag ("zh-classical", "x", "").
func canonicalLocale(locale string) string {
	locale = strings.TrimSpace(locale)
	fields := strings.FieldsFunc(locale, func(r rune) bool { return r == '-' || r == '_' })
	if len(fields) == 0 || len(fields) > 3 {
		return ""
	}
	language := strings.ToLower(fields[0])
	if !isAlpha(language) || len(language) < 2 || len(language) > 3 {
		return ""
	}
	var b strings.Builder
	b.WriteString(language)
	for _, field := range fields[1:] {
		switch {
		case len(field) == 4 && isAlpha(field):
			if b.Len() != len(language) { // a script has to come first
				return ""
			}
			b.WriteByte('_')
			b.WriteString(strings.ToUpper(field[:1]))
			b.WriteString(strings.ToLower(field[1:]))
		case len(field) == 2 && isAlpha(field), len(field) == 3 && isDigit(field):
			b.WriteByte('-')
			b.WriteString(strings.ToUpper(field))
		default:
			return ""
		}
	}
	return b.String()
}

// languageOf returns the language subtag of a canonical locale.
func languageOf(locale string) string {
	language, _, _ := strings.Cut(locale, "-")
	language, _, _ = strings.Cut(language, "_")
	return language
}

func isAlpha(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

func isDigit(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
