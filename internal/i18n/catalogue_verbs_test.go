package i18n

import (
	"regexp"
	"testing"
)

// verbRe matches one fmt verb: the flags (left align, width, precision) and the
// conversion. The catalogues only use %d and %s, but matching the shape keeps a
// stray %v or %q from passing.
var verbRe = regexp.MustCompile(`%[-+ 0-9.]*[a-zA-Z]`)

// TestCatalogueVerbsMatchEnglish pins the one thing a translation must not
// change: the format verbs. A catalogue that drops a %d renders "%!d(MISSING)"
// in the middle of the page, and one that adds a verb panics fmt into
// "%!(EXTRA …)" — both worse than an untranslated string, and both invisible to
// a key-set test.
func TestCatalogueVerbsMatchEnglish(t *testing.T) {
	for locale, cat := range catalogues {
		for key, english := range englishCatalogue {
			text, ok := cat[key]
			if !ok {
				t.Errorf("%s: missing key %q", locale, key)
				continue
			}
			want := verbRe.FindAllString(english, -1)
			got := verbRe.FindAllString(text, -1)
			if len(want) != len(got) {
				t.Errorf("%s: %q has %d verbs (%v), English has %d (%v): %q",
					locale, key, len(got), got, len(want), want, text)
				continue
			}
			for i := range want {
				if want[i] != got[i] {
					t.Errorf("%s: %q verb %d = %q, want %q", locale, key, i, got[i], want[i])
				}
			}
		}
	}
}
