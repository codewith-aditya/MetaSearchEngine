// SPDX-License-Identifier: AGPL-3.0-or-later

package extract

import (
	"strings"
	"testing"
	"time"
)

// markupFixture is the Markdown case: every construct the renderer understands
// appears once.
const markupFixture = `<html><body><article>
<h1>Title</h1>
<h2>Section</h2>
<p>Intro text.</p>
<ul><li>alpha</li><li>beta<ul><li>nested</li></ul></li></ul>
<ol><li>first</li><li>second</li></ol>
<pre><code>let x = 1;
let y = 2;</code></pre>
<p>Trailing paragraph.</p>
</article></body></html>`

func TestHTML(t *testing.T) {
	tests := []struct {
		name string
		html string
		opts Options
		want Page
	}{
		{
			// (a) chrome and scripts never reach the caller, with or without a
			// class hint.
			name: "strips page chrome",
			html: `<html lang="en"><head><title>Hello &amp; welcome</title>
				<style>body{color:red}</style></head><body>
				<nav><a href="https://example.com/menu">Menu</a></nav>
				<header>Site header</header>
				<div class="cookie-banner">We use cookies.</div>
				<div id="advert-slot">Buy widgets</div>
				<main><p>First paragraph with <b>bold</b> words.</p><p>Second   paragraph.</p></main>
				<aside class="sidebar">Sidebar teases</aside>
				<form><p>Search this site</p></form>
				<noscript>Enable JavaScript</noscript>
				<iframe src="https://ads.example/frame"></iframe>
				<script>var tracker = "https://tracker.example/pixel";</script>
				<footer>Copyright 2026</footer>
				</body></html>`,
			want: Page{
				Title: "Hello & welcome",
				Lang:  "en",
				Text:  "First paragraph with bold words.\n\nSecond paragraph.",
			},
		},
		{
			// (b) the article wins over the body even though the body holds more
			// text, because the extra text is marked as chrome.
			name: "prefers the article over the body",
			html: `<html><body>
				<div id="top"><p>Banner text</p></div>
				<article><h1>Real title</h1><p>Body of the article.</p><p>More detail.</p></article>
				<div class="comments"><p>Nice post!</p></div>
				</body></html>`,
			want: Page{
				Title: "Real title",
				Text:  "Real title\n\nBody of the article.\n\nMore detail.",
			},
		},
		{
			// (b) an article that dominates its <main> wrapper is what the
			// reader asked for; the wrapper's other children stay out.
			name: "prefers the article inside main",
			html: `<html><body><main>
				<article><p>Article body text that is long enough to matter.</p></article>
				<div class="discussion"><p>Comment one.</p><p>Comment two.</p></div>
				</main></body></html>`,
			want: Page{Text: "Article body text that is long enough to matter."},
		},
		{
			// (c) without a page URL only absolute links survive, fragments
			// collapse, and non-http schemes are dropped.
			name: "drops relative links without a base",
			html: `<html><body><main><p>
				<a href="https://a.example/one">One</a>
				<a href="https://a.example/one#section">One again</a>
				<a href="/root">rooted</a>
				<a href="two.html">relative</a>
				<a href="mailto:x@example.com">mail</a>
				<a href="javascript:void(0)">js</a>
				<a href="HTTPS://A.example/Two">upper</a>
				</p></main></body></html>`,
			want: Page{
				Text:  "One One again rooted relative mail js upper",
				Links: []string{"https://a.example/one", "https://A.example/Two"},
			},
		},
		{
			// (c) a document that names its base is the one case where relative
			// hrefs can be resolved without knowing the page URL.
			name: "resolves links against base href",
			html: `<html><head><base href="https://example.com/docs/"><title>Docs</title></head>
				<body><main><p>
				<a href="two.html">Two</a>
				<a href="https://a.example/one">One</a>
				<a href="two.html">Two again</a>
				</p></main></body></html>`,
			want: Page{
				Title: "Docs",
				Text:  "Two One Two again",
				Links: []string{"https://example.com/docs/two.html", "https://a.example/one"},
			},
		},
		{
			// (c) the cap is applied in document order.
			name: "caps links",
			html: `<html><body><main><p>
				<a href="https://a.example/1">1</a> <a href="https://a.example/2">2</a>
				<a href="https://a.example/3">3</a> <a href="https://a.example/4">4</a>
				</p></main></body></html>`,
			opts: Options{MaxLinks: 2},
			want: Page{
				Text:  "1 2 3 4",
				Links: []string{"https://a.example/1", "https://a.example/2"},
			},
		},
		{
			// (d) the cut lands before the word that would cross the cap.
			name: "truncates on a word boundary",
			html: `<html><body><p>aaa bbb ccc ddd eee</p></body></html>`,
			opts: Options{MaxChars: 12},
			want: Page{Text: "aaa bbb ccc", Truncated: true},
		},
		{
			// (d) text that fits is not flagged.
			name: "leaves text that fits alone",
			html: `<html><body><p>aaa bbb ccc</p></body></html>`,
			opts: Options{MaxChars: 11},
			want: Page{Text: "aaa bbb ccc"},
		},
		{
			// (d) Markdown is capped independently but shares the flag.
			name: "flag covers markdown truncation",
			html: markupFixture,
			opts: Options{Markdown: true, MaxChars: 14},
			want: Page{
				Title:     "Title",
				Text:      "Title",
				Markdown:  "# Title\n\n##",
				Truncated: true,
			},
		},
		{
			// A word longer than the cap has no boundary to fall back to.
			name: "cuts a single long word at the cap",
			html: `<html><body><p>abcdefghijklmno</p></body></html>`,
			opts: Options{MaxChars: 5},
			want: Page{Text: "abcde", Truncated: true},
		},
		{
			name: "renders markdown",
			html: markupFixture,
			opts: Options{Markdown: true},
			want: Page{
				Title: "Title",
				Text: "Title\n\nSection\n\nIntro text.\n\n- alpha\n\n- beta\n\n- nested\n\n" +
					"- first\n\n- second\n\nlet x = 1; let y = 2;\n\nTrailing paragraph.",
				Markdown: "# Title\n\n" +
					"## Section\n\n" +
					"Intro text.\n\n" +
					"- alpha\n- beta\n  - nested\n\n" +
					"1. first\n1. second\n\n" +
					"```\nlet x = 1;\nlet y = 2;\n```\n\n" +
					"Trailing paragraph.",
			},
		},
		{
			// (f) broken markup is repaired, not rejected.
			name: "survives malformed markup",
			html: `<html><body><p>unclosed <b>bold <div>text`,
			want: Page{Text: "unclosed bold\n\ntext"},
		},
		{
			// (f) a fragment with no html, head or body at all.
			name: "survives a bare fragment",
			html: `<p>one<p>two`,
			want: Page{Text: "one\n\ntwo"},
		},
		{
			name: "keeps text without any markup",
			html: "plain text without tags",
			want: Page{Text: "plain text without tags"},
		},
		{
			// Links are collected from the block whose text is returned, so a
			// link outside the article does not pad the list.
			name: "links follow the extracted block",
			html: `<html><body><div><a href="https://a.example/outside">out</a></div>
				<article><p>Article text.</p><p><a href="https://a.example/inside">in</a></p></article>
				</body></html>`,
			want: Page{
				Text:  "Article text.\n\nin",
				Links: []string{"https://a.example/inside"},
			},
		},
		{
			// A wrapper class that reads like chrome must not cost the page its
			// content: the retry without the heuristic is what saves it.
			name: "keeps content under a chrome-looking wrapper",
			html: `<html><body><div class="layout-with-nav"><main><p>Kept text.</p></main></div></body></html>`,
			want: Page{Text: "Kept text."},
		},
		{
			name: "decodes entities in the title",
			html: `<html><head><title>Caf&eacute; &mdash; &#8217;quoted&#8217;</title></head><body><p>Body.</p></body></html>`,
			want: Page{Title: "Café — ’quoted’", Text: "Body."},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := HTML([]byte(tc.html), tc.opts)
			if err != nil {
				t.Fatalf("HTML() error = %v", err)
			}
			checkPage(t, got, tc.want)
		})
	}
}

func checkPage(t *testing.T, got, want Page) {
	t.Helper()
	if got.Title != want.Title {
		t.Errorf("Title = %q, want %q", got.Title, want.Title)
	}
	if got.Lang != want.Lang {
		t.Errorf("Lang = %q, want %q", got.Lang, want.Lang)
	}
	if got.Text != want.Text {
		t.Errorf("Text = %q, want %q", got.Text, want.Text)
	}
	if got.Markdown != want.Markdown {
		t.Errorf("Markdown = %q, want %q", got.Markdown, want.Markdown)
	}
	if gotLinks, wantLinks := strings.Join(got.Links, " "), strings.Join(want.Links, " "); gotLinks != wantLinks {
		t.Errorf("Links = %q, want %q", got.Links, want.Links)
	}
	if got.Truncated != want.Truncated {
		t.Errorf("Truncated = %v, want %v", got.Truncated, want.Truncated)
	}
}

func TestHTMLEmptyBody(t *testing.T) {
	for _, body := range []string{"", "   ", "\n\t\r\n"} {
		if _, err := HTML([]byte(body), Options{}); err == nil {
			t.Errorf("HTML(%q) error = nil, want an error", body)
		}
	}
}

func TestHTMLDefaults(t *testing.T) {
	page, err := HTML([]byte(`<html><body><main><p>`+strings.Repeat("word ", 4000)+`</p></main></body></html>`), Options{})
	if err != nil {
		t.Fatalf("HTML() error = %v", err)
	}
	if len(page.Text) > defaultMaxChars {
		t.Errorf("len(Text) = %d, want at most %d", len(page.Text), defaultMaxChars)
	}
	if !page.Truncated {
		t.Error("Truncated = false, want true")
	}
}

// TestHTMLLargeInput is the guard against a page that costs seconds: the parser
// is quadratic in nesting depth, so HTML() has to bound what reaches it. A
// second per document is far below the blowup that this must never see.
func TestHTMLLargeInput(t *testing.T) {
	tests := []struct {
		name string
		html string
	}{
		{"prose", "<html><body><p>" + strings.Repeat("lorem ipsum dolor ", 300000) + "</p></body></html>"},
		{"nesting", "<html><body>" + strings.Repeat("<div>", 1000000) + "text"},
		{"formatting", "<html><body>" + strings.Repeat("<b><i>", 500000) + "text"},
		{"tables", "<html><body>" + strings.Repeat("<table><tr><td>deep", 250000) + "text"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			page, err := HTML([]byte(tc.html), Options{Markdown: true})
			elapsed := time.Since(start)
			if err != nil {
				t.Fatalf("HTML() error = %v", err)
			}
			// The bound catches the quadratic tree builder, not micro-slowdowns:
			// 250 KB of nested <div> took 22 s before the tokenizer pre-scan, and
			// the race detector under a full parallel suite can add seconds of
			// scheduling noise to a 5 MB fixture. 15 s still fails on the bug it
			// exists for and does not fail on a busy CI machine.
			if elapsed > 15*time.Second {
				t.Errorf("HTML() took %v on %d bytes", elapsed, len(tc.html))
			}
			if len(page.Text) > defaultMaxChars {
				t.Errorf("len(Text) = %d, want at most %d", len(page.Text), defaultMaxChars)
			}
		})
	}
}

const passageText = `Intro sentence about nothing in particular.

Cats and dogs are common household pets.

Cats purr when they are content.

The end.`

func TestPassages(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		terms []string
		limit int
		want  []string
	}{
		{
			name:  "ranks by distinct terms",
			text:  passageText,
			terms: []string{"cats", "dogs"},
			limit: 2,
			want: []string{
				"Cats and dogs are common household pets.",
				"Cats purr when they are content.",
			},
		},
		{
			name:  "single term",
			text:  passageText,
			terms: []string{"purr"},
			limit: 1,
			want:  []string{"Cats purr when they are content."},
		},
		{
			name:  "case insensitive",
			text:  passageText,
			terms: []string{"CATS"},
			limit: 1,
			want:  []string{"Cats and dogs are common household pets."},
		},
		{
			name:  "prefix match",
			text:  passageText,
			terms: []string{"pur"},
			limit: 1,
			want:  []string{"Cats purr when they are content."},
		},
		{
			name:  "phrase term",
			text:  passageText,
			terms: []string{"common household"},
			limit: 1,
			want:  []string{"Cats and dogs are common household pets."},
		},
		{
			// A repeated term still counts once, so the paragraph that covers
			// both terms wins.
			name:  "repeated term counts once",
			text:  "Cats cats cats.\n\nCats and dogs.",
			terms: []string{"cats", "dogs"},
			limit: 1,
			want:  []string{"Cats and dogs."},
		},
		{
			name:  "ties keep document order",
			text:  passageText,
			terms: []string{"the"},
			limit: 2,
			want: []string{
				"Cats purr when they are content.",
				"The end.",
			},
		},
		{
			name:  "no terms returns the head",
			text:  passageText,
			limit: 2,
			want: []string{
				"Intro sentence about nothing in particular.",
				"Cats and dogs are common household pets.",
			},
		},
		{
			name:  "no match returns the head",
			text:  passageText,
			terms: []string{"zebra"},
			limit: 2,
			want: []string{
				"Intro sentence about nothing in particular.",
				"Cats and dogs are common household pets.",
			},
		},
		{
			name:  "blank terms count as no terms",
			text:  passageText,
			terms: []string{"", "   "},
			limit: 1,
			want:  []string{"Intro sentence about nothing in particular."},
		},
		{
			name:  "limit above the paragraph count",
			text:  "One.\n\nTwo.",
			limit: 5,
			want:  []string{"One.", "Two."},
		},
		{
			name:  "zero limit falls back to the default",
			text:  passageText,
			limit: 0,
			want: []string{
				"Intro sentence about nothing in particular.",
				"Cats and dogs are common household pets.",
				"Cats purr when they are content.",
				"The end.",
			},
		},
		{
			name:  "wrapped lines join into one passage",
			text:  "Cats\nstay cats.\n\nDogs bark.",
			terms: []string{"cats"},
			limit: 1,
			want:  []string{"Cats stay cats."},
		},
		{
			name:  "empty text",
			text:  "  \n\n \n",
			terms: []string{"cats"},
			limit: 3,
			want:  nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Passages(tc.text, tc.terms, tc.limit)
			if strings.Join(got, "\n\n") != strings.Join(tc.want, "\n\n") {
				t.Errorf("Passages() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPassagesCharacterCap(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("word ", 400))
	got := Passages(long, nil, 1)
	if len(got) != 1 {
		t.Fatalf("Passages() returned %d passages, want 1", len(got))
	}
	if len(got[0]) > passageChars {
		t.Errorf("len(passage) = %d, want at most %d", len(got[0]), passageChars)
	}
	if !strings.HasPrefix(long, got[0]+" ") {
		t.Errorf("passage %q does not end on a word boundary", tail(got[0]))
	}
}

func tail(s string) string {
	if len(s) <= 40 {
		return s
	}
	return "..." + s[len(s)-40:]
}
