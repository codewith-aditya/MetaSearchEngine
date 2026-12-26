package bangs

import (
	"net/url"
	"sort"
	"strings"
	"testing"
)

// mustLoad builds a table from a literal JSON document.
func mustLoad(t *testing.T, doc string) *Table {
	t.Helper()
	tbl, err := Load([]byte(doc))
	if err != nil {
		t.Fatalf("Load(%s) returned error %v; want no error", doc, err)
	}
	if tbl == nil {
		t.Fatalf("Load(%s) returned a nil table and no error", doc)
	}
	return tbl
}

func TestLoadAcceptsValidDefinitions(t *testing.T) {
	tbl := mustLoad(t, `{
		"wikipedia": "https://en.wikipedia.org/wiki/Special:Search?search={query}",
		"hacker_news2": "http://example.com/?q={query}"
	}`)

	if got, want := tbl.Len(), 2; got != want {
		t.Fatalf("Len = %d, want %d", got, want)
	}
	if got, want := strings.Join(tbl.Names(), ","), "hacker_news2,wikipedia"; got != want {
		t.Fatalf("Names = %q, want %q (sorted)", got, want)
	}
	got, ok := tbl.Lookup("wikipedia")
	if !ok || got != "https://en.wikipedia.org/wiki/Special:Search?search={query}" {
		t.Fatalf("Lookup(wikipedia) = %q, %v; want the template unchanged", got, ok)
	}
}

func TestLoadLowercasesNames(t *testing.T) {
	tbl := mustLoad(t, `{"WikiPedia":"https://example.com/?q={query}"}`)
	if got, want := tbl.Names(), []string{"wikipedia"}; len(got) != 1 || got[0] != want[0] {
		t.Fatalf("Names = %v, want %v", got, want)
	}
	if _, ok := tbl.Lookup("wikipedia"); !ok {
		t.Fatalf("Lookup(wikipedia) = false; want true")
	}
}

func TestLoadAcceptsEmptyObject(t *testing.T) {
	tbl := mustLoad(t, `{}`)
	if got := tbl.Len(); got != 0 {
		t.Fatalf("Len = %d, want 0", got)
	}
	if got := tbl.Names(); len(got) != 0 {
		t.Fatalf("Names = %v, want empty", got)
	}
}

func TestLoadRejectsInvalidDefinitions(t *testing.T) {
	cases := []struct {
		name string
		doc  string
	}{
		{"bad scheme", `{"x":"ftp://example.com/search?q={query}"}`},
		{"javascript scheme", `{"x":"javascript:alert({query})"}`},
		{"relative url", `{"x":"/search?q={query}"}`},
		{"no host", `{"x":"https:///search?q={query}"}`},
		{"no placeholder", `{"x":"https://example.com/search"}`},
		{"two placeholders", `{"x":"https://example.com/?a={query}&b={query}"}`},
		{"stray brace", `{"x":"https://example.com/?q={query}{page}"}`},
		{"empty template", `{"x":""}`},
		{"template with whitespace", `{"x":"https://example.com/?q={query} "}`},
		{"template with a control character", "{\"x\":\"https://example.com/?q={query}\\u0000\"}"},
		{"template with an invalid escape", `{"x":"https://example.com/%zz?q={query}"}`},
		{"bad name", `{"wiki pedia":"https://example.com/?q={query}"}`},
		{"name with a slash", `{"wiki/pedia":"https://example.com/?q={query}"}`},
		{"name with a dot", `{"mastodon.social":"https://example.com/?q={query}"}`},
		{"empty name", `{"":"https://example.com/?q={query}"}`},
		{"non-ascii name", `{"wíkípedia":"https://example.com/?q={query}"}`},
		{"duplicate name", `{"x":"https://example.com/?q={query}","x":"https://example.org/?q={query}"}`},
		{"duplicate after lowercasing", `{"Wiki":"https://example.com/?q={query}","wiki":"https://example.org/?q={query}"}`},
		{"non-string template", `{"x":42}`},
		{"null template", `{"x":null}`},
		{"not an object", `["https://example.com/?q={query}"]`},
		{"trailing data", `{"x":"https://example.com/?q={query}"} {"y":1}`},
		{"not json", `nope`},
		{"empty document", ``},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tbl, err := Load([]byte(tc.doc))
			if err == nil {
				t.Fatalf("Load(%s) = %v, nil; want an error", tc.doc, tbl)
			}
			if tbl != nil {
				t.Fatalf("Load(%s) returned a table alongside the error", tc.doc)
			}
		})
	}
}

func TestLoadReportsEveryBadEntry(t *testing.T) {
	_, err := Load([]byte(`{
		"good": "https://example.com/?q={query}",
		"badscheme": "ftp://example.com/?q={query}",
		"Bad Name": "https://example.com/?q={query}",
		"noplaceholder": "https://example.com/search",
		"fine": "https://example.org/?q={query}"
	}`))
	if err == nil {
		t.Fatal("Load returned no error; want the invalid entries reported")
	}
	for _, want := range []string{`"badscheme"`, "scheme must be http or https", `"Bad Name"`, "name must match", `"noplaceholder"`, "one {query} placeholder"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not mention %q; want every bad entry in one error", err, want)
		}
	}
}

func TestLookupCaseInsensitive(t *testing.T) {
	tbl := mustLoad(t, `{
		"wikipedia": "https://en.wikipedia.org/wiki/Special:Search?search={query}",
		"dewiki": "https://de.wikipedia.org/wiki/Spezial:Suche?search={query}"
	}`)

	want := "https://en.wikipedia.org/wiki/Special:Search?search={query}"
	for _, name := range []string{"wikipedia", "Wikipedia", "WIKIPEDIA", "WikiPedia", "  wikipedia  "} {
		got, ok := tbl.Lookup(name)
		if !ok || got != want {
			t.Fatalf("Lookup(%q) = %q, %v; want %q, true", name, got, ok, want)
		}
	}
}

func TestLookupDoesNotGuess(t *testing.T) {
	tbl := mustLoad(t, `{"wikipedia":"https://en.wikipedia.org/wiki/Special:Search?search={query}"}`)

	for _, name := range []string{"", "  ", "wiki", "wikipedi", "wikipedia.de", "Wiki pedia", "wikipedia/"} {
		if got, ok := tbl.Lookup(name); ok {
			t.Fatalf("Lookup(%q) = %q, true; want false (no prefix or fuzzy matching)", name, got)
		}
	}

	var empty *Table
	if _, ok := empty.Lookup("wikipedia"); ok {
		t.Fatal("Lookup on a nil table reported a hit")
	}
}

func TestResolveEscaping(t *testing.T) {
	tbl := mustLoad(t, `{
		"wikipedia": "https://en.wikipedia.org/wiki/Special:Search?search={query}",
		"generic": "https://example.com/find?q={query}&lang=en"
	}`)

	cases := []struct{ name, query, want string }{
		{"wikipedia", "rust lifetimes", "https://en.wikipedia.org/wiki/Special:Search?search=rust+lifetimes"},
		{"wikipedia", "a&b=c", "https://en.wikipedia.org/wiki/Special:Search?search=a%26b%3Dc"},
		{"wikipedia", "über", "https://en.wikipedia.org/wiki/Special:Search?search=%C3%BCber"},
		{"wikipedia", "", "https://en.wikipedia.org/wiki/Special:Search?search="},
		{"generic", "golang", "https://example.com/find?q=golang&lang=en"},
	}
	for _, tc := range cases {
		got, ok := tbl.Resolve(tc.name, tc.query)
		if !ok {
			t.Fatalf("Resolve(%q, %q) reported an unknown name", tc.name, tc.query)
		}
		if got != tc.want {
			t.Fatalf("Resolve(%q, %q) = %q; want %q", tc.name, tc.query, got, tc.want)
		}
	}

	// The substitution must be url.QueryEscape and nothing else: the rest of
	// the template, including a literal "&", stays byte-identical.
	for _, q := range []string{"", "a+b", "a/b", "100%", "a?b#c", "line\nbreak", "emoji 🚀", "ünïcode & spaces"} {
		got, ok := tbl.Resolve("generic", q)
		if !ok {
			t.Fatalf("Resolve(generic, %q) reported an unknown name", q)
		}
		want := "https://example.com/find?q=" + url.QueryEscape(q) + "&lang=en"
		if got != want {
			t.Fatalf("Resolve(generic, %q) = %q; want %q", q, got, want)
		}
	}
}

func TestResolveUnknownName(t *testing.T) {
	tbl := mustLoad(t, `{"wikipedia":"https://en.wikipedia.org/wiki/Special:Search?search={query}"}`)
	if got, ok := tbl.Resolve("nope", "go"); ok || got != "" {
		t.Fatalf("Resolve(nope) = %q, %v; want \"\", false", got, ok)
	}
	var empty *Table
	if got, ok := empty.Resolve("wikipedia", "go"); ok || got != "" {
		t.Fatalf("Resolve on a nil table = %q, %v; want \"\", false", got, ok)
	}
}

func TestSplit(t *testing.T) {
	cases := []struct {
		in   string
		name string
		rest string
		ok   bool
	}{
		{"!!wikipedia go", "wikipedia", "go", true},
		{"!!wikipedia", "wikipedia", "", true},
		{"!!wikipedia   rust lifetimes  ", "wikipedia", "rust lifetimes", true},
		{"  !!wikipedia go", "wikipedia", "go", true},
		{"!!WikiPedia go", "WikiPedia", "go", true},
		{"!!wikipedia\tgo", "wikipedia", "go", true},
		{"!!stackoverflow how do i sort a map", "stackoverflow", "how do i sort a map", true},

		{"!wiki", "", "", false},
		{"!", "", "", false},
		{"!!", "", "", false},
		{"x !!y", "", "", false},
		{"x!!y", "", "", false},
		{"!!!wiki", "", "", false},
		{"", "", "", false},
		{"   ", "", "", false},
		{"!! go", "", "", false},
		{"!!wiki/pedia go", "", "", false},
		{"!!wikipédia go", "", "", false},
		{"http://example.com", "", "", false},
	}

	for _, tc := range cases {
		name, rest, ok := Split(tc.in)
		if ok != tc.ok || name != tc.name || rest != tc.rest {
			t.Fatalf("Split(%q) = %q, %q, %v; want %q, %q, %v", tc.in, name, rest, ok, tc.name, tc.rest, tc.ok)
		}
	}
}

func TestNamesIsACopy(t *testing.T) {
	tbl := mustLoad(t, `{
		"a": "https://example.com/?q={query}",
		"b": "https://example.com/?q={query}"
	}`)
	names := tbl.Names()
	names[0] = "mutated"
	if got := tbl.Names()[0]; got != "a" {
		t.Fatalf("Names()[0] = %q after mutating a previous result; want %q", got, "a")
	}
}

func TestNilTableAccessors(t *testing.T) {
	var empty *Table
	if got := empty.Len(); got != 0 {
		t.Fatalf("Len on a nil table = %d, want 0", got)
	}
	if got := empty.Names(); len(got) != 0 {
		t.Fatalf("Names on a nil table = %v, want empty", got)
	}
}

// requiredNames are the bangs the external-bang feature promises to ship.
var requiredNames = []string{
	"amazon", "archive", "arxiv", "bandcamp", "commons", "crates", "dailymotion",
	"dewiki", "dictionary", "dockerhub", "doi", "ebay", "enwiki", "flathub",
	"flickr", "github", "gitlab", "gutenberg", "hackernews", "imdb", "lobsters",
	"mastodon", "mdn", "npm", "nuget", "openstreetmap", "packagist", "pubmed",
	"pypi", "reddit", "rubygems", "soundcloud", "spotify", "stackoverflow",
	"thesaurus", "tildes", "twitch", "twitter", "unsplash", "v2ex", "vimeo",
	"wayback", "wikipedia", "wikipedia_images", "wolframalpha", "x", "youtube",
}

func TestDefaultIsWellFormed(t *testing.T) {
	tbl := Default()
	if tbl == nil {
		t.Fatal("Default() = nil")
	}
	if got := tbl.Len(); got < 40 {
		t.Fatalf("Default().Len() = %d, want at least 40 bangs", got)
	}

	names := tbl.Names()
	if !sort.StringsAreSorted(names) {
		t.Fatalf("Names() is not sorted: %v", names)
	}
	if len(names) != tbl.Len() {
		t.Fatalf("len(Names()) = %d, Len() = %d; want them equal", len(names), tbl.Len())
	}

	for _, name := range names {
		if !nameRE.MatchString(name) {
			t.Errorf("bang %q does not match [a-z0-9_-]+", name)
		}

		tmpl, ok := tbl.Lookup(name)
		if !ok {
			t.Errorf("Lookup(%q) reported an unknown name; the entry exists", name)
			continue
		}
		if got := strings.Count(tmpl, Placeholder); got != 1 {
			t.Errorf("bang %q template %q has %d %s placeholders, want exactly 1", name, tmpl, got, Placeholder)
		}

		probe, err := url.Parse(strings.Replace(tmpl, Placeholder, "x", 1))
		if err != nil {
			t.Errorf("bang %q template %q does not parse: %v", name, tmpl, err)
			continue
		}
		if !probe.IsAbs() || (probe.Scheme != "http" && probe.Scheme != "https") || probe.Host == "" {
			t.Errorf("bang %q template %q is not an absolute http(s) URL", name, tmpl)
		}

		resolved, ok := tbl.Resolve(name, "rust lifetimes & über")
		if !ok {
			t.Errorf("Resolve(%q) reported an unknown name", name)
			continue
		}
		if _, err := url.Parse(resolved); err != nil {
			t.Errorf("bang %q resolved to %q, which does not parse: %v", name, resolved, err)
		}
		if strings.Contains(resolved, Placeholder) {
			t.Errorf("bang %q resolved to %q; the placeholder survived", name, resolved)
		}
	}

	for _, name := range requiredNames {
		if _, ok := tbl.Lookup(name); !ok {
			t.Errorf("Default() is missing the required bang %q", name)
		}
	}
}

func TestDefaultIsSharedAndImmutable(t *testing.T) {
	if Default() != Default() {
		t.Fatal("Default() returned two different tables; want one shared, immutable table")
	}
}
