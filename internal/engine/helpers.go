package engine

import (
	"bytes"
	"encoding/base64"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/antchfx/htmlquery"
	"golang.org/x/net/html"
)

// ParseHTML parses a document into a node tree.
func ParseHTML(body []byte) *html.Node {
	doc, err := htmlquery.Parse(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	return doc
}

// Find evaluates an XPath expression, returning every match.
func Find(n *html.Node, expr string) []*html.Node {
	if n == nil {
		return nil
	}
	return htmlquery.Find(n, expr)
}

// FindOne evaluates an XPath expression, returning the first match or nil.
func FindOne(n *html.Node, expr string) *html.Node {
	if n == nil {
		return nil
	}
	return htmlquery.FindOne(n, expr)
}

// Text is the normalised text content of a node.
func Text(n *html.Node) string {
	if n == nil {
		return ""
	}
	return CleanSpace(htmlquery.InnerText(n))
}

// FindText is the normalised text of the first XPath match.
func FindText(n *html.Node, expr string) string {
	return Text(FindOne(n, expr))
}

// FindTextDefault is FindText with a fallback.
func FindTextDefault(n *html.Node, expr, def string) string {
	if t := FindText(n, expr); t != "" {
		return t
	}
	return def
}

// Attr returns an attribute of n.
func Attr(n *html.Node, name string) string {
	if n == nil {
		return ""
	}
	return htmlquery.SelectAttr(n, name)
}

// FindAttr evaluates an XPath expression that selects an attribute, e.g.
// `//a/@href`, and returns its value.
func FindAttr(n *html.Node, expr string) string {
	node := FindOne(n, expr)
	if node == nil {
		return ""
	}
	return strings.TrimSpace(htmlquery.InnerText(node))
}

// CleanSpace collapses whitespace and trims the result.
func CleanSpace(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// Unescape decodes HTML entities in a string.
func Unescape(s string) string { return html.UnescapeString(s) }

// AbsURL resolves ref against base and unwraps the redirect wrappers the
// engines use.
func AbsURL(base, ref string) string {
	ref = strings.TrimSpace(Unescape(ref))
	if ref == "" || strings.HasPrefix(ref, "#") {
		return ""
	}
	if strings.HasPrefix(ref, "//") {
		return "https:" + ref
	}
	u, err := url.Parse(ref)
	if err == nil && u.IsAbs() {
		return u.String()
	}
	b, err := url.Parse(base)
	if err != nil {
		return ref
	}
	r, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return b.ResolveReference(r).String()
}

// UnwrapGoogleURL turns /url?q=... and /url?url=... into the target URL.
func UnwrapGoogleURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if !strings.HasPrefix(strings.ToLower(u.Path), "/url") {
		return raw
	}
	q := u.Query()
	for _, key := range []string{"q", "url"} {
		if target := q.Get(key); strings.HasPrefix(target, "http") {
			return target
		}
	}
	return raw
}

// UnwrapBingURL decodes bing.com/ck/a?...&u=a1<base64url> links.
func UnwrapBingURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if !strings.HasPrefix(u.Path, "/ck/a") {
		return raw
	}
	val := u.Query().Get("u")
	if !strings.HasPrefix(val, "a1") {
		return raw
	}
	encoded := val[2:]
	if pad := len(encoded) % 4; pad != 0 {
		encoded += strings.Repeat("=", 4-pad)
	}
	decoded, err := base64.URLEncoding.DecodeString(encoded)
	if err != nil {
		return raw
	}
	if target := string(decoded); strings.HasPrefix(target, "http") {
		return target
	}
	return raw
}

// UnwrapDDGURL decodes duckduckgo.com/l/?uddg=... redirects.
func UnwrapDDGURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if !strings.HasPrefix(u.Path, "/l/") {
		return raw
	}
	if target := u.Query().Get("uddg"); strings.HasPrefix(target, "http") {
		return target
	}
	return raw
}

// UnwrapSearchURL applies every known redirect unwrapper.
func UnwrapSearchURL(raw string) string {
	raw = UnwrapGoogleURL(raw)
	raw = UnwrapBingURL(raw)
	return UnwrapDDGURL(raw)
}

// dateLayouts are the date formats the engines publish.
var dateLayouts = []string{
	time.RFC3339,
	"2006-01-02T15:04:05",
	"2006-01-02T15:04:05Z0700",
	"2006-01-02 15:04:05",
	"2006-01-02",
	time.RFC1123,
	time.RFC1123Z,
	"Mon, 02 Jan 2006 15:04:05 MST",
	"02 Jan 2006 15:04:05",
	"02 Jan 2006",
	"Jan 2, 2006",
	"January 2, 2006",
	"2 January 2006",
	"2006/01/02",
	"02/01/2006",
	"01/02/2006",
}

// ParseDate tries every known layout and returns nil when none matches.
func ParseDate(value string) *time.Time {
	v := CleanSpace(value)
	if v == "" {
		return nil
	}
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, v); err == nil {
			utc := t.UTC()
			return &utc
		}
	}
	// Some engines append a timezone name in parentheses, strip that.
	if idx := strings.IndexAny(v, "("); idx > 0 {
		return ParseDate(strings.TrimSpace(v[:idx]))
	}
	return nil
}

// TimeRangeParam maps a generic time range to an engine specific value.
func TimeRangeParam(timeRange string, mapping map[string]string) string {
	if timeRange == "" {
		return ""
	}
	return mapping[timeRange]
}

// SafeSearchParam maps the 0/1/2 level to an engine specific value.
func SafeSearchParam(level int, mapping map[int]string) string {
	if level < 0 {
		level = 0
	}
	if level > 2 {
		level = 2
	}
	return mapping[level]
}

// BoolParam renders a bool as "1"/"0".
func BoolParam(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

// FirstNonEmpty returns the first non-empty string.
func FirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// JSONLDDate extracts a datePublished value from a JSON-LD blob.
func JSONLDDate(blob string) *time.Time {
	key := "\"datePublished\""
	idx := strings.Index(blob, key)
	if idx < 0 {
		return nil
	}
	rest := blob[idx+len(key):]
	start := strings.Index(rest, "\"")
	if start < 0 {
		return nil
	}
	rest = rest[start+1:]
	end := strings.Index(rest, "\"")
	if end < 0 {
		return nil
	}
	return ParseDate(rest[:end])
}
