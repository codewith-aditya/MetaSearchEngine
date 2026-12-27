// SPDX-License-Identifier: AGPL-3.0-or-later

// Package extract turns a fetched HTML page into the text a language model can
// read: the title, the document language, the prose of the largest content
// block, the outbound links and, on request, a Markdown rendering of the same
// content.
//
// The package fetches nothing and never learns the page URL, so a relative link
// is only resolvable through the document's own <base href>; every other
// relative link is dropped. Work is bounded: the body is cut to maxInputBytes,
// the parse is charged against a nesting and tag budget, and every tree walk
// stops after maxNodes nodes. An oversized or hostile page therefore cannot
// stall the caller.
package extract

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// Options tunes one extraction. The zero value gives the documented default:
// 8000 characters of text, 50 links, no Markdown.
type Options struct {
	MaxChars int  // cap on Text; 0 means 8000
	MaxLinks int  // cap on Links; 0 means 50
	Markdown bool // also fill Markdown
}

// Page is what an extraction yields: the parts of an HTML document that are
// worth showing to a model, with the markup already gone.
type Page struct {
	Title     string
	Lang      string
	Text      string   // readable main text, paragraphs separated by blank lines
	Markdown  string   // filled only when Options.Markdown, headings/lists/code fenced
	Links     []string // absolute http(s) links, de-duplicated, in document order
	Truncated bool     // true when MaxChars cut the text
}

const (
	defaultMaxChars = 8000
	defaultMaxLinks = 50
	defaultPassages = 5
	passageChars    = 1200

	// maxInputBytes is how much of the body gets parsed. No caller asks for
	// megabytes of prose, and a bigger tree only buys parse time.
	maxInputBytes = 4 << 20

	// maxNesting is the deepest element chain handed to the HTML5 tree
	// builder. That builder checks open-element scope on most start tags,
	// which walks the open-element stack, so nesting also multiplies the cost
	// of every tag after it. Real pages stay far below this limit, and the
	// headroom also covers the html, body and table shells around a page.
	maxNesting = 256

	// maxParseWork caps that multiplication directly: every start tag is
	// charged the depth it is inserted at, so the budget follows the parser's
	// own cost instead of guessing at tag counts. Without it, 250 KB of
	// nested <div> parses in 20 seconds.
	maxParseWork = 20_000_000

	// maxTags stops the parser at a tag count that keeps the walks below it
	// and the per-tag depth check from being multiplied without bound.
	maxTags = 300_000

	// maxNodes bounds one tree walk. A 4 MB page can carry hundreds of
	// thousands of nodes; past that point the extra nodes are boilerplate.
	maxNodes = 250_000

	// maxPassageScan bounds how many paragraphs Passages scores. A page of
	// 8000 characters holds far fewer, so this only guards direct callers.
	maxPassageScan = 4000
)

// errEmpty means the caller handed us no markup at all, which is a fetch
// problem rather than a page without prose.
var errEmpty = errors.New("extract: empty document")

// dropTags are removed with their whole subtree before anything is collected.
// None of them carries prose a reader wants: they hold scripts, styling,
// embedded widgets, forms, or page chrome that repeats on every page.
var dropTags = map[string]struct{}{
	"head":     {},
	"script":   {},
	"style":    {},
	"noscript": {},
	"svg":      {},
	"iframe":   {},
	"form":     {},
	"nav":      {},
	"footer":   {},
	"header":   {},
	"aside":    {},
}

// noiseTokens are lower-case substrings of class and id values that mark page
// chrome. The list is deliberately short and blunt: a token like "nav" is meant
// to catch "navbar", "main-nav" and "gnav" alike. Matching is skipped for
// <body>, <html>, <head>, <main> and <article> so that a page-wide utility
// class ("has-nav", "with-banner") cannot erase the content it wraps.
var noiseTokens = []string{
	"nav", "menu", "breadcrumb", "sidebar", "footer", "header",
	"cookie", "consent", "gdpr", "advert", "ad-banner", "adsense",
	"adsbygoogle", "sponsor", "promo", "banner", "social", "share",
	"newsletter", "subscribe", "related", "popup", "modal", "comment",
	"toolbar",
}

// blockTags end a run of inline text, so their content becomes its own
// paragraph. Everything not listed (a, b, i, span, code, ...) stays inline.
var blockTags = map[string]struct{}{
	"address": {}, "article": {}, "aside": {}, "blockquote": {}, "br": {},
	"caption": {}, "dd": {}, "details": {}, "div": {}, "dl": {}, "dt": {},
	"fieldset": {}, "figcaption": {}, "figure": {}, "footer": {}, "form": {},
	"h1": {}, "h2": {}, "h3": {}, "h4": {}, "h5": {}, "h6": {}, "header": {},
	"hr": {}, "legend": {}, "li": {}, "main": {}, "nav": {}, "ol": {}, "p": {},
	"pre": {}, "section": {}, "summary": {}, "table": {}, "tbody": {}, "td": {},
	"tfoot": {}, "th": {}, "thead": {}, "tr": {}, "ul": {},
}

// HTML extracts the readable parts of an HTML document. Malformed markup is
// tolerated: the parser repairs it the way a browser would.
//
// Links come from the extracted content block, not from the whole document, so
// the list matches the text the caller gets. Page.Truncated reports only a
// MaxChars cut; a document that had to be cut short for its size or nesting
// reads as a shorter page, because the caller can do nothing about it either.
// A nil Page and an error mean the body was empty.
func HTML(body []byte, opts Options) (Page, error) {
	maxChars := opts.MaxChars
	if maxChars <= 0 {
		maxChars = defaultMaxChars
	}
	maxLinks := opts.MaxLinks
	if maxLinks <= 0 {
		maxLinks = defaultMaxLinks
	}
	if len(body) > maxInputBytes {
		body = body[:maxInputBytes]
	}
	if blank(body) {
		return Page{}, errEmpty
	}

	root, err := html.Parse(bytes.NewReader(body[:safePrefix(body)]))
	if err != nil {
		return Page{}, fmt.Errorf("extract: parse html: %w", err)
	}

	page := Page{
		Title: documentTitle(root),
		Lang:  documentLang(root),
	}

	content := contentRoot(root)
	prune := true
	text := collectText(content, prune)
	if text == "" {
		// The noise heuristic can swallow a page whose wrapper is called
		// something like "layout-with-nav". Retry once without it instead of
		// handing back a blank page.
		prune = false
		if b := findBody(root); b != nil {
			content = b
		}
		text = collectText(content, prune)
	}

	page.Text, page.Truncated = truncateWord(text, maxChars)
	page.Links = collectLinks(content, documentBase(root), maxLinks, prune)
	if opts.Markdown {
		md, cut := truncateWord(collectMarkdown(content, prune), maxChars)
		page.Markdown = md
		page.Truncated = page.Truncated || cut
	}
	return page, nil
}

// Passages picks the paragraphs of text that best answer a query. A paragraph
// scores one point per distinct term it contains, matched case-insensitively as
// a whole word or as a prefix of a word; a multi-word term is matched as a
// phrase. Results are ordered by score and then by document order, each cut to
// 1200 characters on a word boundary. With no terms, or no paragraph that
// matches, the first paragraphs come back instead. A limit of zero means five.
func Passages(text string, terms []string, limit int) []string {
	if limit <= 0 {
		limit = defaultPassages
	}
	paras := splitParagraphs(text)
	if len(paras) == 0 {
		return nil
	}
	queries := normaliseTerms(terms)
	if len(queries) == 0 {
		return headPassages(paras, limit)
	}

	type hit struct {
		at    int
		score int
	}
	hits := make([]hit, 0, len(paras))
	for i, p := range paras {
		if s := scorePassage(p, queries); s > 0 {
			hits = append(hits, hit{at: i, score: s})
		}
	}
	if len(hits) == 0 {
		return headPassages(paras, limit)
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = capPassage(paras[h.at])
	}
	return out
}

// blank reports whether body holds nothing but ASCII whitespace. It runs before
// the parser so a body-less response fails with one clear error.
func blank(body []byte) bool {
	for _, c := range body {
		if c > ' ' {
			return false
		}
	}
	return true
}

// voidTags never enter the open-element stack, so they do not deepen the tree.
var voidTags = map[string]struct{}{
	"area": {}, "base": {}, "br": {}, "col": {}, "embed": {}, "hr": {},
	"img": {}, "input": {}, "keygen": {}, "link": {}, "meta": {}, "param": {},
	"source": {}, "track": {}, "wbr": {},
}

// safePrefix reports how much of body may go to html.Parse. The tokenizer pass
// is linear and stops as soon as the document nests too deep or holds too many
// tags, which is what keeps a hostile page from turning the parser quadratic.
// A clean document comes back whole.
func safePrefix(body []byte) int {
	z := html.NewTokenizer(bytes.NewReader(body))
	depth, tags, work, off := 0, 0, 0, 0
	for {
		switch z.Next() {
		case html.ErrorToken:
			return len(body)
		case html.StartTagToken:
			tags++
			name, _ := z.TagName()
			if _, void := voidTags[string(name)]; !void {
				work += depth
				depth++
			}
		case html.EndTagToken:
			if depth > 0 {
				depth--
			}
		}
		off += len(z.Raw())
		if depth > maxNesting || work > maxParseWork || tags > maxTags {
			return safeCut(body, off)
		}
	}
}

// safeCut backs a cut offset up to the nearest tag start so the parser is never
// handed half a tag; an unbalanced tail is something it repairs anyway.
func safeCut(body []byte, off int) int {
	if off > len(body) {
		off = len(body)
	}
	if i := bytes.LastIndexByte(body[:off], '<'); i > 0 {
		return i
	}
	return off
}

// budget bounds one walk of the tree, because neither the input size nor the
// shape of the document alone keeps a traversal finite.
type budget struct{ left int }

func newBudget() *budget { return &budget{left: maxNodes} }

func (b *budget) tick() bool {
	if b.left <= 0 {
		return false
	}
	b.left--
	return true
}

// builder assembles blocks of text: words land in the current line and the line
// is flushed as one block, carrying a prefix such as "- " or "## " that belongs
// to the enclosing element.
type builder struct {
	sb     strings.Builder
	line   strings.Builder
	prefix string
	space  bool
	// tight joins blocks with a single newline instead of a blank line, which
	// Markdown list items need to stay one list. blankNext lets the first item
	// of such a list still start a new block.
	tight     bool
	blankNext bool
}

func (b *builder) addText(s string) {
	for _, r := range s {
		if unicode.IsSpace(r) {
			b.space = true
			continue
		}
		if b.space && b.line.Len() > 0 {
			b.line.WriteByte(' ')
		}
		b.space = false
		b.line.WriteRune(r)
	}
}

// block appends one finished block, keeping exactly one blank line between
// blocks unless a list asks for a tight join.
func (b *builder) block(s string) {
	if s == "" {
		return
	}
	if b.sb.Len() > 0 {
		if b.tight && !b.blankNext {
			b.sb.WriteByte('\n')
		} else {
			b.sb.WriteString("\n\n")
		}
	}
	b.blankNext = false
	b.sb.WriteString(s)
}

func (b *builder) flush() {
	b.space = true
	line := strings.TrimSpace(b.line.String())
	b.line.Reset()
	if line == "" {
		return
	}
	b.block(b.prefix + line)
}

func (b *builder) String() string { return b.sb.String() }

func collectText(root *html.Node, prune bool) string {
	b := &builder{}
	walkText(root, b, newBudget(), prune)
	b.flush()
	return b.String()
}

func walkText(n *html.Node, b *builder, v *budget, prune bool) {
	if !v.tick() {
		return
	}
	switch n.Type {
	case html.TextNode:
		b.addText(n.Data)
		return
	case html.CommentNode, html.DoctypeNode:
		return
	case html.ElementNode:
		if _, drop := dropTags[n.Data]; drop || (prune && isNoise(n)) {
			return
		}
		if n.Data == "br" {
			b.flush()
			return
		}
	}

	block := n.Type == html.ElementNode && isBlock(n.Data)
	if block {
		b.flush()
	}
	var restore func()
	if n.Type == html.ElementNode && n.Data == "li" {
		saved := b.prefix
		b.prefix = "- "
		restore = func() { b.prefix = saved }
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walkText(c, b, v, prune)
	}
	if block {
		b.flush()
	}
	if restore != nil {
		restore()
	}
}

// mdWalk renders Markdown, so it needs the list markers of the enclosing lists
// to indent nested items; the text walker only ever needs "- ".
type mdWalk struct {
	b       *builder
	markers []string
}

func (w *mdWalk) children(n *html.Node, v *budget, prune bool) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walkMarkdown(c, w, v, prune)
	}
}

func (w *mdWalk) itemPrefix() string {
	if len(w.markers) == 0 {
		return ""
	}
	return strings.Repeat("  ", len(w.markers)-1) + w.markers[len(w.markers)-1]
}

func collectMarkdown(root *html.Node, prune bool) string {
	b := &builder{}
	w := &mdWalk{b: b}
	walkMarkdown(root, w, newBudget(), prune)
	b.flush()
	return b.String()
}

func walkMarkdown(n *html.Node, w *mdWalk, v *budget, prune bool) {
	if !v.tick() {
		return
	}
	switch n.Type {
	case html.TextNode:
		w.b.addText(n.Data)
		return
	case html.CommentNode, html.DoctypeNode:
		return
	case html.ElementNode:
	default:
		w.children(n, v, prune)
		return
	}

	tag := n.Data
	if _, drop := dropTags[tag]; drop || (prune && isNoise(n)) {
		return
	}
	switch tag {
	case "br":
		w.b.flush()
		return
	case "pre":
		w.b.flush()
		if code := strings.TrimSpace(textOf(n)); code != "" {
			w.b.block("```\n" + code + "\n```")
		}
		return
	case "h1", "h2", "h3", "h4", "h5", "h6":
		w.b.flush()
		saved := w.b.prefix
		w.b.prefix = strings.Repeat("#", int(tag[1]-'0')) + " "
		w.children(n, v, prune)
		w.b.flush()
		w.b.prefix = saved
		return
	case "ul", "ol":
		w.b.flush()
		marker := "- "
		if tag == "ol" {
			marker = "1. "
		}
		// A list nested in an item continues that item, so only a top-level
		// list has to break away from the block before it.
		if len(w.markers) == 0 {
			w.b.blankNext = true
		}
		w.markers = append(w.markers, marker)
		savedTight := w.b.tight
		w.b.tight = true
		w.children(n, v, prune)
		w.b.flush()
		w.b.tight = savedTight
		w.markers = w.markers[:len(w.markers)-1]
		return
	case "li":
		// The item marker is applied at flush time so nested paragraphs and
		// continuation lines all carry it.
		w.b.flush()
		saved := w.b.prefix
		w.b.prefix = w.itemPrefix()
		w.children(n, v, prune)
		w.b.flush()
		w.b.prefix = saved
		return
	}

	if isBlock(tag) {
		w.b.flush()
		w.children(n, v, prune)
		w.b.flush()
		return
	}
	w.children(n, v, prune)
}

func isBlock(tag string) bool {
	_, ok := blockTags[tag]
	return ok
}

// isNoise reports whether the element advertises itself as page chrome through
// its class or id.
func isNoise(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	switch n.Data {
	case "html", "head", "body", "main", "article":
		return false
	}
	for _, a := range n.Attr {
		if a.Key != "class" && a.Key != "id" {
			continue
		}
		value := strings.ToLower(a.Val)
		for _, token := range noiseTokens {
			if strings.Contains(value, token) {
				return true
			}
		}
	}
	return false
}

// contentRoot picks the block a reader would call the article: the largest of
// <article>, <main> and role="main", narrowed to the most specific block that
// still holds at least half of the text, and <body> as the fallback.
func contentRoot(root *html.Node) *html.Node {
	sizes := make(map[*html.Node]int)
	var best *html.Node
	measure(root, newBudget(), sizes, &best)

	if best == nil {
		if body := findBody(root); body != nil {
			return body
		}
		return root
	}
	// A <main> that wraps the <article> plus its comments is bigger than the
	// article, but the article is what the reader came for. Descend while the
	// inner block stays dominant; an index page with many similar articles is
	// left alone because no single one reaches the half. The descent shares one
	// budget so a chain of nested articles cannot multiply subtree walks.
	descend := newBudget()
	for {
		inner := largestCandidate(best, sizes, descend)
		if inner == nil || sizes[inner]*2 < sizes[best] {
			return best
		}
		best = inner
	}
}

// measure sums the collapsed text length of every subtree, records it for the
// content candidates and reports the whole subtree length to the parent.
func measure(n *html.Node, v *budget, sizes map[*html.Node]int, best **html.Node) int {
	if !v.tick() {
		return 0
	}
	switch n.Type {
	case html.TextNode:
		return collapsedLen(n.Data)
	case html.CommentNode, html.DoctypeNode:
		return 0
	case html.ElementNode:
		if _, drop := dropTags[n.Data]; drop || isNoise(n) {
			return 0
		}
	}
	total := 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		total += measure(c, v, sizes, best)
	}
	if n.Type != html.ElementNode || !isCandidate(n) {
		return total
	}
	sizes[n] = total
	if *best == nil || total > sizes[*best] {
		*best = n
	}
	return total
}

func isCandidate(n *html.Node) bool {
	return n.Data == "article" || n.Data == "main" || attr(n, "role") == "main"
}

// largestCandidate returns the biggest recorded candidate strictly inside n.
func largestCandidate(n *html.Node, sizes map[*html.Node]int, v *budget) *html.Node {
	var found *html.Node
	var walk func(*html.Node)
	walk = func(x *html.Node) {
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			if !v.tick() {
				return
			}
			if size, ok := sizes[c]; ok && (found == nil || size > sizes[found]) {
				found = c
			}
			walk(c)
		}
	}
	walk(n)
	return found
}

// collectLinks gathers http(s) links in document order, de-duplicated. It stops
// as soon as max distinct links are known, which also stops the walk.
func collectLinks(root *html.Node, base *url.URL, max int, prune bool) []string {
	out := make([]string, 0, 16)
	seen := make(map[string]struct{}, 32)
	v := newBudget()
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if len(out) >= max || !v.tick() {
			return
		}
		if n.Type == html.ElementNode {
			if _, drop := dropTags[n.Data]; drop || (prune && isNoise(n)) {
				return
			}
			if n.Data == "a" {
				if href, ok := resolveLink(attr(n, "href"), base); ok {
					if _, dup := seen[href]; !dup {
						seen[href] = struct{}{}
						out = append(out, href)
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
			if len(out) >= max {
				return
			}
		}
	}
	walk(root)
	if len(out) > max {
		out = out[:max]
	}
	return out
}

// resolveLink turns href into an absolute http(s) URL. Relative references only
// resolve against the document's <base href>, which is all we can know without
// the page URL; an in-page fragment is dropped so links to the same document
// collapse into one.
func resolveLink(href string, base *url.URL) (string, bool) {
	href = strings.TrimSpace(href)
	if href == "" {
		return "", false
	}
	ref, err := url.Parse(href)
	if err != nil {
		return "", false
	}
	if !ref.IsAbs() {
		if base == nil {
			return "", false
		}
		ref = base.ResolveReference(ref)
	}
	if !isHTTP(ref) {
		return "", false
	}
	ref.Scheme = strings.ToLower(ref.Scheme)
	ref.Fragment = ""
	ref.RawFragment = ""
	return ref.String(), true
}

func isHTTP(u *url.URL) bool {
	if u.Host == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return scheme == "http" || scheme == "https"
}

func documentBase(root *html.Node) *url.URL {
	n := findFirst(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "base"
	})
	if n == nil {
		return nil
	}
	u, err := url.Parse(strings.TrimSpace(attr(n, "href")))
	if err != nil || !isHTTP(u) {
		return nil
	}
	return u
}

func documentTitle(root *html.Node) string {
	if n := findFirst(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "title"
	}); n != nil {
		if title := collapseSpace(textOf(n)); title != "" {
			return title
		}
	}
	if n := findFirst(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "h1"
	}); n != nil {
		return collapseSpace(textOf(n))
	}
	return ""
}

func documentLang(root *html.Node) string {
	n := findFirst(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "html"
	})
	if n == nil {
		return ""
	}
	return strings.TrimSpace(attr(n, "lang"))
}

func findBody(root *html.Node) *html.Node {
	return findFirst(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "body"
	})
}

// findFirst returns the first node in document order that matches.
func findFirst(root *html.Node, match func(*html.Node) bool) *html.Node {
	var found *html.Node
	v := newBudget()
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found != nil || !v.tick() {
			return
		}
		if match(n) {
			found = n
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
			if found != nil {
				return
			}
		}
	}
	walk(root)
	return found
}

// textOf concatenates the text a subtree holds without any normalisation, which
// is what a <title> or a fenced code block needs.
func textOf(n *html.Node) string {
	var sb strings.Builder
	v := newBudget()
	var walk func(*html.Node)
	walk = func(x *html.Node) {
		if !v.tick() {
			return
		}
		switch x.Type {
		case html.TextNode:
			sb.WriteString(x.Data)
			return
		case html.CommentNode, html.DoctypeNode:
			return
		case html.ElementNode:
			if _, drop := dropTags[x.Data]; drop {
				return
			}
			if x.Data == "br" {
				sb.WriteString("\n")
				return
			}
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return sb.String()
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// collapseSpace turns any run of whitespace into a single space and trims the
// ends.
func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// collapsedLen counts the runes a text node contributes once its whitespace is
// collapsed; it only feeds the size comparison of content blocks.
func collapsedLen(s string) int {
	n := 0
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && n > 0 {
			n++
		}
		space = false
		n++
	}
	return n
}

// truncateWord cuts s to at most max runes without splitting a word, and
// reports whether anything was cut. A single word longer than max is cut
// anyway, since half a word beats an empty result.
func truncateWord(s string, max int) (string, bool) {
	if max <= 0 || s == "" {
		return s, false
	}
	count := 0
	cut := -1
	for i := range s {
		if count == max {
			cut = i
			break
		}
		count++
	}
	if cut < 0 {
		return s, false
	}
	cut = wordBoundary(s, cut)
	trimmed := strings.TrimRight(s[:cut], " \t\r\n\v\f")
	if trimmed == "" {
		trimmed = s[:cut]
	}
	return trimmed, true
}

// wordBoundary walks back to the last ASCII space before cut. Only bytes below
// 0x80 are considered, so the returned offset is always a rune boundary.
func wordBoundary(s string, cut int) int {
	for i := cut - 1; i > 0; i-- {
		switch s[i] {
		case ' ', '\t', '\n', '\r', '\v', '\f':
			return i
		}
	}
	return cut
}

// splitParagraphs splits text on blank lines and joins the lines of one
// paragraph with single spaces, so a passage is always one line.
func splitParagraphs(text string) []string {
	var out []string
	var line strings.Builder
	flush := func() {
		p := collapseSpace(line.String())
		line.Reset()
		if p != "" {
			out = append(out, p)
		}
	}
	for len(text) > 0 {
		cur := text
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			cur, text = text[:i], text[i+1:]
		} else {
			text = ""
		}
		if strings.TrimSpace(cur) == "" {
			flush()
			if len(out) >= maxPassageScan {
				return out
			}
			continue
		}
		if line.Len() > 0 {
			line.WriteByte(' ')
		}
		line.WriteString(strings.TrimSpace(cur))
	}
	flush()
	return out
}

// normaliseTerms lower-cases and de-duplicates the query terms so scoring counts
// each distinct term once.
func normaliseTerms(terms []string) []string {
	out := make([]string, 0, len(terms))
	seen := make(map[string]struct{}, len(terms))
	for _, t := range terms {
		t = collapseSpace(strings.ToLower(t))
		if t == "" {
			continue
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

func scorePassage(para string, terms []string) int {
	lower := strings.ToLower(para)
	score := 0
	var words map[string]struct{}
	for _, t := range terms {
		if strings.IndexByte(t, ' ') >= 0 {
			if strings.Contains(lower, t) {
				score++
			}
			continue
		}
		if words == nil {
			words = wordSet(lower)
		}
		for w := range words {
			if w == t || strings.HasPrefix(w, t) {
				score++
				break
			}
		}
	}
	return score
}

func wordSet(lower string) map[string]struct{} {
	words := make(map[string]struct{}, 48)
	start := -1
	for i, r := range lower {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			words[lower[start:i]] = struct{}{}
			start = -1
		}
	}
	if start >= 0 {
		words[lower[start:]] = struct{}{}
	}
	return words
}

func headPassages(paras []string, limit int) []string {
	if limit > len(paras) {
		limit = len(paras)
	}
	out := make([]string, 0, limit)
	for _, p := range paras[:limit] {
		out = append(out, capPassage(p))
	}
	return out
}

func capPassage(p string) string {
	capped, _ := truncateWord(p, passageChars)
	return capped
}
