package query

import (
	"reflect"
	"strings"
	"testing"

	"metasucherengine/internal/models"
)

// fakeResolver mirrors the parts of search.Searcher that query.Parse needs, so
// this package stays testable without a searcher (and without the engine
// registry).
type fakeResolver struct {
	categories []string
	shortcuts  map[string]string // shortcut -> engine name
	names      map[string]string // normalised display name -> engine name
}

func (f *fakeResolver) HasCategory(category string) bool {
	category = models.NormalizeCategory(category)
	for _, cat := range f.categories {
		if cat == category {
			return true
		}
	}
	return false
}

func (f *fakeResolver) EngineByShortcut(shortcut string) (string, bool) {
	for sc, name := range f.shortcuts {
		if strings.EqualFold(sc, shortcut) {
			return name, true
		}
	}
	return "", false
}

func (f *fakeResolver) EngineByName(name string) (string, bool) {
	name = models.NormalizeCategory(name)
	for n, engineName := range f.names {
		if n == name {
			return engineName, true
		}
	}
	return "", false
}

func (f *fakeResolver) Categories() []string { return f.categories }

// testResolver serves the category set the prefix tests rely on: "images" and
// "it" both start with "i", so "!i" must stay ambiguous while "!ima" resolves.
func testResolver() *fakeResolver {
	return &fakeResolver{
		categories: []string{
			models.CategoryGeneral,
			models.CategoryImages,
			models.CategoryIT,
			models.CategorySocialMedia,
			models.CategoryNews,
			models.CategoryVideos,
		},
		shortcuts: map[string]string{
			"br": "brave",
			"go": "google",
		},
		names: map[string]string{
			"brave":      "brave",
			"duckduckgo": "duckduckgo",
		},
	}
}

// normaliseParsed turns nil slices into empty ones so that table entries do not
// have to spell out every unused field.
func normaliseParsed(p Parsed) Parsed {
	if p.Categories == nil {
		p.Categories = []string{}
	}
	if p.Engines == nil {
		p.Engines = []string{}
	}
	if p.Unsupported == nil {
		p.Unsupported = []string{}
	}
	return p
}

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want Parsed
	}{
		{
			name: "category bang",
			raw:  "!images cat",
			want: Parsed{Query: "cat", Categories: []string{"images"}, Language: "auto"},
		},
		{
			name: "category slug with underscore",
			raw:  "!social_media go",
			want: Parsed{Query: "go", Categories: []string{"social media"}, Language: "auto"},
		},
		{
			name: "category bang is case insensitive",
			raw:  "!Images cat",
			want: Parsed{Query: "cat", Categories: []string{"images"}, Language: "auto"},
		},
		{
			name: "engine shortcut bang",
			raw:  "!br rust lifetimes",
			want: Parsed{Query: "rust lifetimes", Engines: []string{"brave"}, Language: "auto"},
		},
		{
			name: "engine shortcut bang is case insensitive",
			raw:  "!BR rust",
			want: Parsed{Query: "rust", Engines: []string{"brave"}, Language: "auto"},
		},
		{
			name: "engine display name bang",
			raw:  "!DuckDuckGo privacy",
			want: Parsed{Query: "privacy", Engines: []string{"duckduckgo"}, Language: "auto"},
		},
		{
			name: "language token",
			raw:  ":de übersetzung",
			want: Parsed{Query: "übersetzung", Language: "de"},
		},
		{
			name: "locale token keeps the region case",
			raw:  ":zh-CN 搜索",
			want: Parsed{Query: "搜索", Language: "zh-CN"},
		},
		{
			name: "locale token upper-cases a lower-case region",
			raw:  ":zh-cn 搜索",
			want: Parsed{Query: "搜索", Language: "zh-CN"},
		},
		{
			name: "time range token",
			raw:  "!week news",
			want: Parsed{Query: "news", Language: "auto", TimeRange: "week"},
		},
		{
			name: "time range token is case insensitive",
			raw:  "!WEEK news",
			want: Parsed{Query: "news", Language: "auto", TimeRange: "week"},
		},
		{
			name: "unknown bang stays in the search text",
			raw:  "!nonsense foo",
			want: Parsed{Query: "!nonsense foo", Language: "auto"},
		},
		{
			name: "external bang is reported, not silently dropped",
			raw:  "!!wikipedia go",
			want: Parsed{Query: "go", Language: "auto", Unsupported: []string{"!!wikipedia"}},
		},
		{
			name: "leading, trailing and multiple spaces collapse",
			raw:  "  !images    rust   lifetimes  ",
			want: Parsed{Query: "rust lifetimes", Categories: []string{"images"}, Language: "auto"},
		},
		{
			// Prefix matching is literal: "images" starts with "ima", so only
			// "!ima" (and longer prefixes) reach the images category.
			name: "unique category prefix resolves",
			raw:  "!ima cat",
			want: Parsed{Query: "cat", Categories: []string{"images"}, Language: "auto"},
		},
		{
			name: "unique category prefix resolves the social category",
			raw:  "!social posts",
			want: Parsed{Query: "posts", Categories: []string{"social media"}, Language: "auto"},
		},
		{
			// Documented behaviour: "!img" is NOT a prefix of "images"
			// (i-m-a != i-m-g), so it stays in the search text. ARCHITECTURE.md
			// uses "!img" as its example; the implementation matches literal
			// prefixes, so this test records what the code does today.
			name: "prefix that is not a literal prefix stays unresolved",
			raw:  "!img cat",
			want: Parsed{Query: "!img cat", Language: "auto"},
		},
		{
			name: "ambiguous category prefix does not resolve",
			raw:  "!i cat",
			want: Parsed{Query: "!i cat", Language: "auto"},
		},
		{
			name: "several categories keep order and dedupe",
			raw:  "!images !general !images cat",
			want: Parsed{Query: "cat", Categories: []string{"images", "general"}, Language: "auto"},
		},
		{
			name: "category bang without bang resolution",
			raw:  "!it rust",
			want: Parsed{Query: "rust", Categories: []string{"it"}, Language: "auto"},
		},
		{
			name: "language token for it",
			raw:  ":it rust",
			want: Parsed{Query: "rust", Language: "it"},
		},
		{
			name: "combined tokens",
			raw:  "!week :de !news bundesliga",
			want: Parsed{Query: "bundesliga", Categories: []string{"news"}, Language: "de", TimeRange: "week"},
		},
		{
			name: "bare bang is not a bang",
			raw:  "! cat",
			want: Parsed{Query: "! cat", Language: "auto"},
		},
		{
			name: "invalid language token stays in the text",
			raw:  ":x foo",
			want: Parsed{Query: ":x foo", Language: "auto"},
		},
		{
			name: "empty query",
			raw:  "   ",
			want: Parsed{Query: "", Language: "auto"},
		},
	}

	// Resolve once: Parse must not mutate the resolver, and the table is shared
	// with the nil-resolver test below.
	resolver := testResolver()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normaliseParsed(Parse(tt.raw, resolver))
			want := normaliseParsed(tt.want)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("Parse(%q)\n got: %+v\nwant: %+v", tt.raw, got, want)
			}
		})
	}
}

func TestParseWithoutResolver(t *testing.T) {
	// Without a resolver nothing can be resolved, so every token that is not a
	// time range or language stays in the search text.
	got := normaliseParsed(Parse("!images cat", nil))
	want := normaliseParsed(Parsed{Query: "!images cat", Language: "auto"})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Parse without resolver\n got: %+v\nwant: %+v", got, want)
	}

	// Time ranges and languages are resolved without the resolver.
	got = normaliseParsed(Parse("!week :de katze", nil))
	want = normaliseParsed(Parsed{Query: "katze", Language: "de", TimeRange: "week"})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Parse without resolver\n got: %+v\nwant: %+v", got, want)
	}
}

func TestParseDoesNotMutateResolver(t *testing.T) {
	resolver := testResolver()
	before := append([]string(nil), resolver.categories...)

	for _, raw := range []string{"!img x", "!i x", "!social x", "!br x", "!nope x", "!!ext x"} {
		Parse(raw, resolver)
	}

	if !reflect.DeepEqual(resolver.categories, before) {
		t.Fatalf("resolver categories changed: got %v want %v", resolver.categories, before)
	}
}

func TestSplitLocaleAndLocale(t *testing.T) {
	splitTests := []struct {
		locale string
		lang   string
		region string
	}{
		{"en-US", "en", "US"},
		{"zh-CN", "zh", "CN"},
		{"de", "de", ""},
		{"", "", ""},
	}
	for _, tt := range splitTests {
		lang, region := SplitLocale(tt.locale)
		if lang != tt.lang || region != tt.region {
			t.Errorf("SplitLocale(%q) = (%q, %q), want (%q, %q)", tt.locale, lang, region, tt.lang, tt.region)
		}
	}

	localeTests := []struct {
		lang   string
		region string
		want   string
	}{
		{"de", "", "de"},
		{"en", "US", "en-US"},
		{"zh", "CN", "zh-CN"},
	}
	for _, tt := range localeTests {
		if got := Locale(tt.lang, tt.region); got != tt.want {
			t.Errorf("Locale(%q, %q) = %q, want %q", tt.lang, tt.region, got, tt.want)
		}
	}
}
