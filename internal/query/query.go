// Package query parses SearXNG's query language: category bangs, engine
// bangs, language tokens and time ranges.
//
//	!images cat            -> category images
//	!brave rust lifetimes  -> only the brave engine
//	!social_media go       -> category "social media"
//	:de übersetzung        -> language de
//	!week news             -> time range week
package query

import (
	"regexp"
	"strings"

	"metasucherengine/internal/models"
)

// Resolver answers the questions the parser needs to resolve bangs.
type Resolver interface {
	// HasCategory reports whether a category can be served.
	HasCategory(string) bool
	// EngineByShortcut resolves an engine shortcut to its engine name.
	EngineByShortcut(string) (string, bool)
	// EngineByName resolves a display name to its engine name.
	EngineByName(string) (string, bool)
	// Categories returns the category tabs known to the instance.
	Categories() []string
}

// Parsed is the outcome of parsing a raw query string.
type Parsed struct {
	// Query is the remaining search text.
	Query string
	// Categories holds requested categories, in the order given.
	Categories []string
	// Engines holds requested engine names, in the order given.
	Engines []string
	// Language is the requested language code or "auto".
	Language string
	// TimeRange is day/week/month/year or "".
	TimeRange string
	// Unsupported collects tokens that could not be resolved, so the UI can
	// explain them instead of silently dropping them.
	Unsupported []string
}

var languageRe = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z]{2,4})?$`)

var timeRanges = map[string]string{
	"day":   models.TimeRangeDay,
	"week":  models.TimeRangeWeek,
	"month": models.TimeRangeMonth,
	"year":  models.TimeRangeYear,
}

// Parse walks the tokens of raw and resolves every bang it finds.
func Parse(raw string, r Resolver) Parsed {
	p := Parsed{Language: "auto"}

	seenCat := map[string]bool{}
	seenEng := map[string]bool{}

	addCat := func(c string) {
		c = models.NormalizeCategory(c)
		if !seenCat[c] {
			seenCat[c] = true
			p.Categories = append(p.Categories, c)
		}
	}
	addEngine := func(name string) {
		if !seenEng[name] {
			seenEng[name] = true
			p.Engines = append(p.Engines, name)
		}
	}

	var text []string

	for _, token := range strings.Fields(raw) {
		switch {
		case strings.HasPrefix(token, "!!"):
			// External bangs need the bang dictionary; not supported, but
			// reported rather than silently dropped.
			p.Unsupported = append(p.Unsupported, token)

		case strings.HasPrefix(token, "!") && len(token) > 1:
			bang := strings.TrimPrefix(token, "!")
			norm := models.NormalizeCategory(bang)

			if tr, ok := timeRanges[strings.ToLower(norm)]; ok {
				p.TimeRange = tr
				continue
			}
			if r != nil {
				if name, ok := r.EngineByShortcut(bang); ok {
					addEngine(name)
					continue
				}
				if name, ok := r.EngineByName(norm); ok {
					addEngine(name)
					continue
				}
				if r.HasCategory(norm) {
					addCat(norm)
					continue
				}
				if cat, ok := uniqueCategoryPrefix(r, norm); ok {
					addCat(cat)
					continue
				}
			}
			// Unknown bang: keep it as search text, like SearXNG does when
			// the token is not a bang it knows.
			text = append(text, token)

		case strings.HasPrefix(token, ":") && len(token) > 1:
			lang := strings.TrimPrefix(token, ":")
			if languageRe.MatchString(lang) {
				parts := strings.SplitN(lang, "-", 2)
				if len(parts) == 2 {
					p.Language = parts[0] + "-" + strings.ToUpper(parts[1])
				} else {
					p.Language = lang
				}
				continue
			}
			text = append(text, token)

		default:
			text = append(text, token)
		}
	}

	p.Query = strings.TrimSpace(strings.Join(text, " "))
	return p
}

// uniqueCategoryPrefix resolves a unique prefix of a category name, so that
// "!img" reaches images while an ambiguous prefix stays unresolved.
func uniqueCategoryPrefix(r Resolver, value string) (string, bool) {
	var match string
	count := 0
	for _, cat := range r.Categories() {
		if strings.HasPrefix(cat, value) {
			match = cat
			count++
		}
	}
	if count == 1 {
		return match, true
	}
	return "", false
}

// SplitLocale splits "en-US" into ("en", "US").
func SplitLocale(locale string) (lang, region string) {
	parts := strings.SplitN(locale, "-", 2)
	if len(parts) == 1 {
		return parts[0], ""
	}
	return parts[0], parts[1]
}

// Locale builds a locale from a language and an optional region.
func Locale(lang, region string) string {
	if region == "" {
		return lang
	}
	return lang + "-" + region
}
