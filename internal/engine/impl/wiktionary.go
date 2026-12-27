package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"unicode"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// wiktionary looks words up in Wiktionary, the free dictionary.
//
// It is the one Wikimedia engine in this package that cannot use prop=extracts:
// a dictionary entry has no lead paragraph. The page starts with a language
// heading ("==English=="), then one heading per part of speech, then the senses
// as "#" list items, so TextExtracts returns an empty string for exactly the
// pages this engine is about. The senses are therefore read from the wikitext
// itself, which the same single request already carries
// (prop=revisions&rvprop=content&rvslots=main): one GET with
// generator=search, no second call per term.
//
// Only the first sense of the page is shown, in the English section when there
// is one (a lemma can carry a dozen languages), and the wikitext is reduced to
// plain text: labels, dates and sense ids are dropped, glosses become
// parentheticals, "{{plural of|en|word}}" becomes "Plural of word". A page
// whose first sense is pure markup after that is dropped rather than shown
// with an empty line.
//
// The wiki is language-aware: the host is <lang>.wiktionary.org, so `:de`
// searches the German dictionary and an unknown language falls back to English.
type wiktionary struct{ *engine.Base }

const (
	// wiktionaryUA is the identity Wikimedia's robot policy asks for. The
	// browser user agents netx rotates get HTTP 429 from the Wikimedia edge; a
	// descriptive agent with a version is served normally.
	wiktionaryUA = "metasucherengine/0.1 (metasearch)"
	// wiktionaryPageSize is the number of hits requested per page.
	wiktionaryPageSize = 10
	// wiktionarySnippetRunes is the display budget, ellipsis included.
	wiktionarySnippetRunes = 300
	// wiktionarySection is the language section preferred when a lemma carries
	// several. Every other section is a fallback, not a competitor.
	wiktionarySection = "English"
)

func init() {
	engine.Register("wiktionary", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newWiktionaryEngine(cfg), nil
	})
}

// newWiktionaryEngine builds the engine with its default metadata. The test
// calls it directly so it asserts the same Info the registry serves.
func newWiktionaryEngine(cfg config.EngineConfig) *wiktionary {
	return &wiktionary{Base: engine.NewBase(cfg, engine.Info{
		Name:       "wiktionary",
		Key:        "wiktionary",
		Shortcut:   "wikt",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Language:   true,
		Weight:     1.0,
	})}
}

// wiktionaryAnswer is the subset of the MediaWiki answer this engine reads.
type wiktionaryAnswer struct {
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
	Query struct {
		Pages []wiktionaryPage `json:"pages"`
	} `json:"query"`
}

// wiktionaryPage is one hit. fullurl comes from inprop=url, the wikitext from
// rvprop=content (formatversion=2 nests it under slots.main).
type wiktionaryPage struct {
	Title     string `json:"title"`
	Index     int    `json:"index"`
	FullURL   string `json:"fullurl"`
	Revisions []struct {
		Slots struct {
			Main struct {
				Content string `json:"content"`
			} `json:"main"`
		} `json:"slots"`
	} `json:"revisions"`
}

// wiktionaryHost resolves the query language to the Wiktionary subdomain.
// Region and script variants collapse to their base language, and anything that
// is not a plain 2–3 letter tag falls back to "en" rather than producing a host
// that cannot resolve.
func wiktionaryHost(language string) string {
	lang := strings.ToLower(strings.TrimSpace(language))
	lang = strings.ReplaceAll(lang, "_", "-")
	switch lang {
	case "", "auto", "all":
		return "en"
	}
	if base, _, found := strings.Cut(lang, "-"); found {
		lang = base
	}
	if len(lang) < 2 || len(lang) > 3 {
		return "en"
	}
	for _, r := range lang {
		if r < 'a' || r > 'z' {
			return "en"
		}
	}
	return lang
}

// pinnedHost returns the wiki a `language: xx` settings entry pins, or "" when
// the settings leave the language to the query.
func (w *wiktionary) pinnedHost() string {
	if lang := strings.TrimSpace(w.Config().Language); lang != "" {
		return wiktionaryHost(lang)
	}
	if lang := strings.TrimSpace(w.Config().ExtraStr("language", "")); lang != "" {
		return wiktionaryHost(lang)
	}
	return ""
}

// host resolves the wiki the engine talks to, honouring a pinned language
// before the query language.
func (w *wiktionary) host(q *models.SearchQuery) string {
	if pinned := w.pinnedHost(); pinned != "" {
		return pinned
	}
	if q == nil {
		return wiktionaryHost("")
	}
	return wiktionaryHost(q.Language)
}

func (w *wiktionary) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}

	args := url.Values{}
	args.Set("action", "query")
	args.Set("format", "json")
	args.Set("formatversion", "2")
	args.Set("generator", "search")
	args.Set("gsrsearch", q.Query)
	args.Set("gsrlimit", fmt.Sprint(wiktionaryPageSize))
	args.Set("gsroffset", fmt.Sprint((page-1)*wiktionaryPageSize))
	// extracts cannot describe a dictionary entry; the wikitext carries the
	// senses. rvslots is required on a multi-page generator and rvlimit is not
	// allowed there, so the newest revision of each page comes by default.
	args.Set("prop", "revisions|info")
	args.Set("rvprop", "content")
	args.Set("rvslots", "main")
	args.Set("inprop", "url")
	args.Set("redirects", "1")

	u := fmt.Sprintf("https://%s.wiktionary.org/w/api.php?%s", w.host(q), args.Encode())
	req := netx.NewRequest(http.MethodGet, u)
	req.SetHeader("User-Agent", wiktionaryUA)
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (w *wiktionary) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer wiktionaryAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("wiktionary: parse error: %w", err)
	}
	if answer.Error != nil {
		return nil, fmt.Errorf("wiktionary: %s: %s", answer.Error.Code, engine.CleanSpace(answer.Error.Info))
	}

	pages := answer.Query.Pages
	// A generator does not guarantee the order of the pages it returns.
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].Index < pages[j].Index })

	host := w.host(q)
	out := &engine.Results{}
	for _, page := range pages {
		title := engine.CleanSpace(page.Title)
		if title == "" {
			continue
		}
		sense := wiktionaryFirstSense(wiktionaryContent(page))
		if sense.Definition == "" {
			continue
		}
		link := engine.FirstNonEmpty(wikimediaCleanURL(page.FullURL), wiktionaryPageURL(host, title))
		if link == "" {
			continue
		}
		out.Add(w.Info().Name, models.Result{
			URL:     link,
			Title:   title,
			Content: wiktionarySnippet(sense),
		})
	}

	return out, nil
}

// wiktionaryContent returns the wikitext of the page's newest revision.
func wiktionaryContent(page wiktionaryPage) string {
	if len(page.Revisions) == 0 {
		return ""
	}
	return page.Revisions[0].Slots.Main.Content
}

// wiktionaryPageURL builds the canonical wiki URL for a title. inprop=url
// normally supplies fullurl, so this is only the fallback that keeps a hit with
// a missing field instead of dropping it.
func wiktionaryPageURL(host, title string) string {
	host = strings.TrimSpace(host)
	if title == "" {
		return ""
	}
	u := url.URL{
		Scheme: "https",
		Host:   host + ".wiktionary.org",
		Path:   "/wiki/" + strings.ReplaceAll(title, " ", "_"),
	}
	return u.String()
}

// wiktionarySnippet renders the sense as "noun: the definition".
func wiktionarySnippet(sense wiktionarySense) string {
	text := sense.Definition
	if pos := strings.ToLower(engine.CleanSpace(sense.PartOfSpeech)); pos != "" {
		text = pos + ": " + text
	}
	runes := []rune(engine.CleanSpace(text))
	if len(runes) <= wiktionarySnippetRunes {
		return string(runes)
	}
	// The ellipsis counts against the budget, so a snippet never exceeds it.
	return strings.TrimSpace(string(runes[:wiktionarySnippetRunes-1])) + "…"
}

// wiktionarySense is the first definition of a page and the part of speech it
// belongs to.
type wiktionarySense struct {
	PartOfSpeech string
	Definition   string
}

// wiktionaryFirstSense finds the first usable sense in a page: the first "#" item of
// a part-of-speech section, preferring the English section when the lemma has
// one. Pages without a sense (redirects, indices, pure categories) return the
// zero value.
func wiktionaryFirstSense(wikitext string) wiktionarySense {
	var language, partOfSpeech string
	var first, english wiktionarySense
	// A sense lives directly under a part-of-speech heading. A level-4 heading
	// opens a subsection ("Quotations", "Derived terms", "Descendants") whose
	// list items are not definitions.
	inSubsection := false

	for _, line := range strings.Split(wikitext, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "==") && !strings.HasPrefix(line, "==="):
			language = strings.Trim(line, "= ")
			partOfSpeech = ""
			inSubsection = false
		case strings.HasPrefix(line, "===") && !strings.HasPrefix(line, "===="):
			partOfSpeech = strings.Trim(line, "= ")
			inSubsection = false
		case strings.HasPrefix(line, "===="):
			inSubsection = true
		case strings.HasPrefix(line, "#"):
			// "##", "#*" and "#:" are sub-senses and examples of the sense
			// above, not definitions of their own.
			if inSubsection || strings.HasPrefix(line, "##") || strings.HasPrefix(line, "#*") || strings.HasPrefix(line, "#:") || strings.HasPrefix(line, "#;") {
				continue
			}
			definition := wiktionaryPlain(strings.TrimPrefix(line, "#"))
			if definition == "" {
				continue
			}
			sense := wiktionarySense{PartOfSpeech: partOfSpeech, Definition: definition}
			if language == wiktionarySection && english.Definition == "" {
				english = sense
			}
			if first.Definition == "" {
				first = sense
			}
		}
	}

	if english.Definition != "" {
		return english
	}
	return first
}

// wiktionaryPlain reduces one line of wikitext to the sentence a reader sees.
func wiktionaryPlain(wikitext string) string {
	text := wiktionaryDropTags(wikitext)
	text = wiktionaryExpandTemplates(text)
	text = wiktionaryExpandLinks(text)
	text = strings.ReplaceAll(text, "'''", "")
	text = strings.ReplaceAll(text, "''", "")
	text = engine.CleanSpace(text)
	text = wiktionaryTidyPunctuation(text)
	if !strings.ContainsFunc(text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return ""
	}
	return text
}

// wiktionaryDropTags removes HTML comments, refs and any other tag: markup that
// says where a fact came from, never what the sense is.
func wiktionaryDropTags(s string) string {
	s = wiktionaryCutPairs(s, "<!--", "-->")
	s = wiktionaryDropRefs(s)
	// Remaining simple tags: <br/>, <sup>, <span …> and their closers.
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != '<' {
			out.WriteByte(s[i])
			i++
			continue
		}
		end := strings.IndexByte(s[i:], '>')
		if end < 0 || strings.ContainsRune(s[i:i+end], '<') {
			out.WriteByte(s[i])
			i++
			continue
		}
		i += end + 1
	}
	return out.String()
}

// wiktionaryDropRefs removes references, the one tag that appears both as a
// pair (<ref>…</ref>) and self-closing (<ref name="x"/>).
func wiktionaryDropRefs(s string) string {
	var out strings.Builder
	for {
		start := strings.Index(s, "<ref")
		if start < 0 {
			out.WriteString(s)
			return out.String()
		}
		out.WriteString(s[:start])
		tagEnd := strings.IndexByte(s[start:], '>')
		if tagEnd < 0 {
			return out.String()
		}
		if strings.HasSuffix(strings.TrimSpace(s[start:start+tagEnd+1]), "/>") {
			s = s[start+tagEnd+1:]
			continue
		}
		close := strings.Index(s[start:], "</ref>")
		if close < 0 {
			// Unterminated: drop the tag and keep the text it guards.
			s = s[start+tagEnd+1:]
			continue
		}
		s = s[start+close+len("</ref>"):]
	}
}

// wiktionaryCutPairs removes every open…close span, keeping the text around it.
func wiktionaryCutPairs(s, open, close string) string {
	for {
		start := strings.Index(s, open)
		if start < 0 {
			return s
		}
		end := strings.Index(s[start:], close)
		if end < 0 {
			// Unterminated: drop the marker, not the rest of the line.
			return s[:start] + s[start+len(open):]
		}
		s = s[:start] + s[start+end+len(close):]
	}
}

// wiktionaryExpandTemplates rewrites {{…}} templates, nested ones included, to
// the text they carry. Unknown templates are dropped.
func wiktionaryExpandTemplates(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); {
		if !strings.HasPrefix(s[i:], "{{") {
			out.WriteByte(s[i])
			i++
			continue
		}
		inner, end, ok := wiktionaryTemplateSpan(s, i)
		if !ok {
			// Unbalanced braces: nothing after this point can be trusted.
			return out.String()
		}
		out.WriteString(wiktionaryTemplate(inner))
		i = end
	}
	return out.String()
}

// wiktionaryTemplateSpan returns the body of the template that starts at
// s[start] and the index just past its closing braces.
func wiktionaryTemplateSpan(s string, start int) (string, int, bool) {
	depth := 0
	for i := start; i < len(s); {
		switch {
		case strings.HasPrefix(s[i:], "{{"):
			depth++
			i += 2
		case strings.HasPrefix(s[i:], "}}"):
			depth--
			i += 2
			if depth == 0 {
				return s[start+2 : i-2], i, true
			}
		default:
			i++
		}
	}
	return "", len(s), false
}

// wiktionaryTemplateArgs splits a template body on its top-level pipes, so a
// nested template keeps its own arguments.
func wiktionaryTemplateArgs(body string) []string {
	var args []string
	depth := 0
	start := 0
	for i := 0; i < len(body); i++ {
		switch {
		case strings.HasPrefix(body[i:], "{{"), strings.HasPrefix(body[i:], "[["):
			depth++
			i++
		case strings.HasPrefix(body[i:], "}}"), strings.HasPrefix(body[i:], "]]"):
			depth--
			i++
		case body[i] == '|' && depth == 0:
			args = append(args, body[start:i])
			start = i + 1
		}
	}
	return append(args, body[start:])
}

// wiktionaryTemplate renders one template's body. Only the templates that carry
// prose survive; labels and bookkeeping are noise in a one-line snippet.
func wiktionaryTemplate(body string) string {
	args := wiktionaryTemplateArgs(body)
	if len(args) == 0 {
		return ""
	}
	name := wiktionaryTemplateName(args[0])
	values := args[1:]

	switch {
	case wiktionaryGlossTemplates[name]:
		if text := wiktionaryLastText(values); text != "" {
			return "(" + text + ")"
		}
	case wiktionaryLinkTemplates[name]:
		return wiktionaryLastText(values)
	case wiktionaryTaxonTemplates[name]:
		return wiktionaryFirstText(values)
	}
	if kind, ok := wiktionaryFormTemplates[name]; ok {
		if word := wiktionaryFirstText(wiktionarySkipLanguage(values)); word != "" {
			return kind + " of " + word
		}
	}
	return ""
}

// wiktionaryTemplateName normalises the template name: lower case, underscores
// as spaces and the "Template:" prefix removed.
func wiktionaryTemplateName(raw string) string {
	name := strings.ToLower(strings.TrimSpace(raw))
	name = strings.TrimPrefix(name, "template:")
	name = strings.ReplaceAll(name, "_", " ")
	return name
}

// wiktionarySkipLanguage drops a leading language code ({{plural of|en|word}}),
// which is the first argument of every form-of and label template.
func wiktionarySkipLanguage(values []string) []string {
	if len(values) == 0 {
		return values
	}
	code := strings.TrimSpace(values[0])
	if len(code) < 2 || len(code) > 3 || strings.Contains(code, " ") {
		return values
	}
	for _, r := range code {
		if r < 'a' || r > 'z' {
			return values
		}
	}
	return values[1:]
}

// wiktionaryFirstText is the first argument that carries text.
func wiktionaryFirstText(values []string) string {
	for _, value := range values {
		if value = engine.CleanSpace(wiktionaryPlain(value)); value != "" {
			return value
		}
	}
	return ""
}

// wiktionaryLastText is the last argument that carries text: the shape of
// {{gloss|…}} and {{l|en|word}}, whose trailing argument is the sentence or the
// word and whose leading one is a language code.
func wiktionaryLastText(values []string) string {
	for i := len(values) - 1; i >= 0; i-- {
		value := strings.TrimSpace(values[i])
		if value == "" {
			continue
		}
		if code := strings.ToLower(engine.CleanSpace(value)); len(code) >= 2 && len(code) <= 3 && !strings.ContainsAny(code, " .;,") {
			continue
		}
		return engine.CleanSpace(wiktionaryPlain(value))
	}
	return ""
}

// wiktionaryExpandLinks turns [[target|label]] into its label and [[target]]
// into the target.
func wiktionaryExpandLinks(s string) string {
	for {
		start := strings.Index(s, "[[")
		if start < 0 {
			return s
		}
		end := strings.Index(s[start+2:], "]]")
		if end < 0 {
			return s[:start] + s[start+2:]
		}
		end += start + 2
		inner := s[start+2 : end]
		label := inner
		if pipe := strings.LastIndex(inner, "|"); pipe >= 0 {
			label = inner[pipe+1:]
		}
		s = s[:start] + label + s[end+2:]
	}
}

// wiktionaryTidyPunctuation closes the gaps a dropped template leaves behind:
// "of , which" becomes "of, which" and a dangling separator is trimmed.
func wiktionaryTidyPunctuation(s string) string {
	s = strings.NewReplacer(
		" ,", ",",
		" .", ".",
		" ;", ";",
		" :", ":",
		" ?", "?",
		" !", "!",
		" )", ")",
		"( ", "(",
		"..", ".",
	).Replace(s)
	return strings.Trim(engine.CleanSpace(s), " ,;:")
}

// wiktionaryGlossTemplates carry a parenthetical aside that belongs in the
// snippet.
var wiktionaryGlossTemplates = map[string]bool{
	"gloss":                true,
	"n-g":                  true,
	"non-gloss definition": true,
	"qualifier":            true,
	"q":                    true,
	"i":                    true,
}

// wiktionaryLinkTemplates only wrap a word ("{{l|en|quantum}}").
var wiktionaryLinkTemplates = map[string]bool{
	"l":       true,
	"l/en":    true,
	"m":       true,
	"m/en":    true,
	"mention": true,
	"link":    true,
	"alter":   true,
}

// wiktionaryTaxonTemplates name a species in their first argument
// ("{{taxlink|Synsepalum dulcificum|species}}").
var wiktionaryTaxonTemplates = map[string]bool{
	"taxlink": true,
	"taxfmt":  true,
	"taxon":   true,
}

// wiktionaryFormTemplates are the definitions that *are* a form-of pointer, the
// only templates whose name belongs in the snippet.
var wiktionaryFormTemplates = map[string]string{
	"plural of":                          "Plural",
	"singular of":                        "Singular",
	"past of":                            "Past tense",
	"simple past of":                     "Simple past",
	"simple past and past participle of": "Simple past",
	"past participle of":                 "Past participle",
	"present participle of":              "Present participle",
	"third-person singular of":           "Third-person singular",
	"comparative of":                     "Comparative",
	"superlative of":                     "Superlative",
	"alternative form of":                "Alternative form",
	"alt form of":                        "Alternative form",
	"alt form":                           "Alternative form",
	"alternative spelling of":            "Alternative spelling",
	"alt spelling of":                    "Alternative spelling",
	"standard spelling of":               "Standard spelling",
	"nonstandard spelling of":            "Nonstandard spelling",
	"superseded spelling of":             "Superseded spelling",
	"misspelling of":                     "Misspelling",
	"rare spelling of":                   "Rare spelling",
	"obsolete form of":                   "Obsolete form",
	"archaic form of":                    "Archaic form",
	"inflection of":                      "Inflection",
}
