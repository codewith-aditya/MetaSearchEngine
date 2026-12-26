package impl

import (
	"strings"

	"metasucherengine/internal/engine/traits"
	"metasucherengine/internal/models"
)

// queryLocale is the locale an engine should send upstream: the full locale
// when the client resolved one (region tables are territory keyed), otherwise
// the primary language.
func queryLocale(q *models.SearchQuery) string {
	if q == nil {
		return ""
	}
	if strings.TrimSpace(q.Locale) != "" {
		return q.Locale
	}
	return q.Language
}

// traitLanguage resolves an engine language value, returning "" when the
// engine has no table or the locale is unknown.
func traitLanguage(engineName, locale string) string {
	if locale == "" || locale == "auto" || locale == "all" {
		return ""
	}
	if value, ok := traits.Language(engineName, locale); ok {
		return value
	}
	return ""
}

// traitRegion resolves an engine region value.
func traitRegion(engineName, locale string) string {
	if locale == "" || locale == "auto" {
		return ""
	}
	if value, ok := traits.Region(engineName, locale); ok {
		return value
	}
	return ""
}
