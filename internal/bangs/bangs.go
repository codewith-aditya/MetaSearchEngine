// Package bangs implements external bangs: the "!!name" shortcuts that hand a
// query to another site instead of running a metasearch.
//
//	!!wikipedia rust lifetimes -> https://en.wikipedia.org/wiki/Special:Search?search=rust+lifetimes
//
// The definitions live in data.json next to this file and are embedded at build
// time, so a deployable binary carries them. Loading is deliberately strict: a
// bang that points at the wrong page is worse than a bang that does not exist,
// so a relative or non-http(s) template, a missing or duplicated {query}
// placeholder, a name the splitter could never produce, or two entries that
// collide after lowercasing are reported as errors instead of one silently
// winning. Every bad entry is reported at once so a data-file change can be
// fixed in one pass.
//
// A Table is immutable once loaded, which makes it safe for concurrent readers
// without a lock.
//
// Substitution uses url.QueryEscape, the right escaping for a query-string
// component ("+" for a space). Templates therefore place {query} in the query
// string wherever the target site offers one. The few services whose search is
// path-only (dictionary, dailymotion, doi, spotify, unsplash, wayback) carry
// the term in the path, which is exact for the single-token and URL-shaped
// terms those bangs are used with.
package bangs

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// Placeholder is the token in a template that receives the escaped query.
const Placeholder = "{query}"

// nameRE is the alphabet a bang name may use. It is applied after lowercasing,
// so "WikiPedia" is accepted and stored as "wikipedia", while a name carrying
// whitespace, a slash or any non-ASCII letter is rejected.
var nameRE = regexp.MustCompile(`^[a-z0-9_-]+$`)

// Table is a set of bang definitions. It is immutable after Load, so it can be
// shared by every request without synchronisation.
type Table struct {
	// templates maps the normalised (lowercase) name to its URL template.
	templates map[string]string
	// names holds the sorted keys of templates, precomputed for Names.
	names []string
}

// Load parses and validates a JSON object mapping bang names to URL templates.
//
// A template must be an absolute http or https URL containing exactly one
// {query} placeholder and no other braces. A name is lowercased, must match
// [a-z0-9_-]+, and must not collide with another entry once lowercased.
func Load(data []byte) (*Table, error) {
	dec := json.NewDecoder(bytes.NewReader(data))

	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("bangs: read data: %w", err)
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, errors.New("bangs: data must be a JSON object mapping names to URL templates")
	}

	templates := make(map[string]string)
	seen := make(map[string]string) // normalised name -> name as written
	var problems []error

	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("bangs: read name: %w", err)
		}
		raw, ok := keyTok.(string)
		if !ok {
			return nil, fmt.Errorf("bangs: unexpected key %v, want a string", keyTok)
		}

		// Decode into a RawMessage first: it always consumes exactly one
		// value, so a wrongly typed entry cannot desynchronise the stream.
		var rawValue json.RawMessage
		if err := dec.Decode(&rawValue); err != nil {
			return nil, fmt.Errorf("bangs: read template of %q: %w", raw, err)
		}
		var tmpl string
		if err := json.Unmarshal(rawValue, &tmpl); err != nil {
			problems = append(problems, fmt.Errorf("%q: template must be a string", raw))
			continue
		}

		name := strings.ToLower(strings.TrimSpace(raw))
		switch {
		case name == "":
			problems = append(problems, errors.New(`entry with an empty name`))
			continue
		case !nameRE.MatchString(name):
			problems = append(problems, fmt.Errorf("%q: name must match [a-z0-9_-]+", raw))
			continue
		}
		if prev, dup := seen[name]; dup {
			problems = append(problems, fmt.Errorf("%q: duplicate of %q", raw, prev))
			continue
		}
		seen[name] = raw

		if err := validateTemplate(tmpl); err != nil {
			problems = append(problems, fmt.Errorf("%q: %w", name, err))
			continue
		}
		templates[name] = tmpl
	}

	if tok, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("bangs: read end of data: %w", err)
	} else if delim, ok := tok.(json.Delim); !ok || delim != '}' {
		return nil, fmt.Errorf("bangs: unexpected token %v, want the end of the object", tok)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("bangs: trailing data after the JSON object")
	}

	if len(problems) > 0 {
		return nil, fmt.Errorf("bangs: invalid definitions: %w", errors.Join(problems...))
	}

	names := make([]string, 0, len(templates))
	for name := range templates {
		names = append(names, name)
	}
	sort.Strings(names)

	return &Table{templates: templates, names: names}, nil
}

// isUnsafeRune reports whether r has no business being in a URL template:
// space, ASCII control characters and DEL.
func isUnsafeRune(r rune) bool { return r <= ' ' || r == 0x7f }

// validateTemplate enforces the rules a URL template must satisfy.
func validateTemplate(tmpl string) error {
	if tmpl == "" {
		return errors.New("empty URL template")
	}
	if strings.ContainsFunc(tmpl, isUnsafeRune) {
		return errors.New("URL template must not contain whitespace or control characters")
	}
	switch n := strings.Count(tmpl, Placeholder); {
	case n == 0:
		return fmt.Errorf("URL template must contain one %s placeholder", Placeholder)
	case n > 1:
		return fmt.Errorf("URL template must contain exactly one %s placeholder, found %d", Placeholder, n)
	}
	if strings.ContainsAny(strings.Replace(tmpl, Placeholder, "", 1), "{}") {
		return fmt.Errorf("URL template must not contain other braces than %s", Placeholder)
	}

	// Parse a stand-in URL: braces are not valid URL characters, the scheme and
	// host are what matters here.
	u, err := url.Parse(strings.Replace(tmpl, Placeholder, "x", 1))
	if err != nil {
		return fmt.Errorf("URL template is not a valid URL: %w", err)
	}
	switch {
	case !u.IsAbs():
		return errors.New("URL template must be absolute")
	case u.Scheme != "http" && u.Scheme != "https":
		return fmt.Errorf("URL template scheme must be http or https, got %q", u.Scheme)
	case u.Host == "":
		return errors.New("URL template must include a host")
	}
	return nil
}

// embeddedData is data.json, compiled into the binary.
//
//go:embed data.json
var embeddedData []byte

// loadDefault parses the embedded table once. A failure would mean the source
// tree ships an invalid data.json, which TestDefaultIsWellFormed forbids, so
// the panic is a build-time assertion rather than a runtime condition.
var loadDefault = sync.OnceValue(func() *Table {
	tbl, err := Load(embeddedData)
	if err != nil {
		panic("bangs: embedded data.json is invalid: " + err.Error())
	}
	return tbl
})

// Default returns the table built from the embedded data.json. The table is
// shared and immutable, so callers must not attempt to modify it.
func Default() *Table { return loadDefault() }

// Lookup resolves a bang name to its URL template. It tries an exact match
// first and then a case-insensitive one; surrounding whitespace is ignored and
// there is no prefix matching, so an unknown or abbreviated name reports
// false instead of guessing.
func (t *Table) Lookup(name string) (template string, ok bool) {
	if t == nil {
		return "", false
	}
	name = strings.TrimSpace(name)
	if tmpl, ok := t.templates[name]; ok {
		return tmpl, true
	}
	if lower := strings.ToLower(name); lower != name {
		if tmpl, ok := t.templates[lower]; ok {
			return tmpl, true
		}
	}
	return "", false
}

// Resolve expands a bang into the URL for query, escaping the query with
// url.QueryEscape. It reports false when the name is unknown, so the caller can
// fall back to a normal search instead of redirecting somewhere arbitrary.
func (t *Table) Resolve(name, query string) (string, bool) {
	tmpl, ok := t.Lookup(name)
	if !ok {
		return "", false
	}
	return strings.Replace(tmpl, Placeholder, url.QueryEscape(query), 1), true
}

// Names returns every bang name in ascending order. The slice is a copy, so the
// caller may sort or truncate it freely.
func (t *Table) Names() []string {
	if t == nil {
		return nil
	}
	out := make([]string, len(t.names))
	copy(out, t.names)
	return out
}

// Len reports how many bangs the table holds.
func (t *Table) Len() int {
	if t == nil {
		return 0
	}
	return len(t.templates)
}

// Split recognises the "!!name query" prefix and separates the bang name from
// the rest of the text.
//
// Only the double-bang form is accepted, and the bang must open the text: "!x",
// "x !!y" and "!!" are rejected so that a single "!" stays available to the
// engine/category shortcuts and a stray "!!" inside a query is left alone. The
// name is returned as written (Lookup is case-insensitive); a name the loader
// would reject is rejected here too, which keeps a malformed prefix out of the
// redirect path.
func Split(text string) (name, rest string, ok bool) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "!!") {
		return "", "", false
	}
	body := text[len("!!"):]

	name, rest = body, ""
	if i := strings.IndexFunc(body, unicode.IsSpace); i >= 0 {
		name, rest = body[:i], strings.TrimSpace(body[i:])
	}
	if name == "" || !nameRE.MatchString(strings.ToLower(name)) {
		return "", "", false
	}
	return name, rest, true
}
