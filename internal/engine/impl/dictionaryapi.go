package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// dictionaryapi looks a word up in dictionaryapi.dev, a free JSON wrapper
// around Wiktionary's English entries. One GET carries everything: the word,
// its phonetics and one block per part of speech with the definitions.
//
// A part of speech, not the word, is the result: "hello" is a noun, a verb and
// an interjection, and each answers a different question. Every hit therefore
// points at the section of the Wiktionary entry it summarises ("…#Interjection"),
// which is the page the payload's sourceUrls name.
//
// The endpoint only knows English, so the engine ignores the query language
// instead of promising a trait it cannot honour.
type dictionaryapi struct{ *engine.Base }

const (
	// dictionaryapiEntriesURL is the English lookup endpoint; the word is
	// appended path-escaped.
	dictionaryapiEntriesURL = "https://api.dictionaryapi.dev/api/v2/entries/en/"
	// dictionaryapiSnippetRunes is the display budget, ellipsis included.
	dictionaryapiSnippetRunes = 300
	// dictionaryapiDefinitions caps how many senses one part of speech shows.
	dictionaryapiDefinitions = 3
	// dictionaryapiWordURL builds the entry page when the payload carries no
	// sourceUrls of its own.
	dictionaryapiWordURL = "https://en.wiktionary.org/wiki/"
	// dictionaryapiMaxWords is the longest lookup attempted: the API keys on a
	// headword ("ice cream" answers, "new york" does not) and a sentence is
	// never one.
	dictionaryapiMaxWords = 3
	// dictionaryapiMaxRunes bounds the lookup, not the result: a longer phrase
	// is a search, not a word.
	dictionaryapiMaxRunes = 40
)

func init() {
	engine.Register("dictionaryapi", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newDictionaryapiEngine(cfg), nil
	})
}

// newDictionaryapiEngine builds the engine with its default metadata. The test
// calls it directly, so it asserts the same Info the registry serves.
func newDictionaryapiEngine(cfg config.EngineConfig) *dictionaryapi {
	return &dictionaryapi{Base: engine.NewBase(cfg, engine.Info{
		Name:       "dictionaryapi",
		Key:        "dictionaryapi",
		Shortcut:   "dict",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     false,
		Weight:     1.0,
	})}
}

// dictionaryapiEntry is one headword of the answer. A word usually has one
// entry; homographs get several.
type dictionaryapiEntry struct {
	Word       string   `json:"word"`
	SourceURLs []string `json:"sourceUrls"`
	Meanings   []struct {
		PartOfSpeech string `json:"partOfSpeech"`
		Definitions  []struct {
			Definition string `json:"definition"`
		} `json:"definitions"`
	} `json:"meanings"`
}

func (d *dictionaryapi) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > 1 {
		return nil, nil
	}

	lookup := engine.CleanSpace(q.Query)
	// The API answers 404 for anything it does not know, and a 404 is surfaced
	// as an engine error. Sending only word-shaped queries keeps that honest
	// signal out of the unresponsive list on ordinary searching.
	if !dictionaryapiWordShaped(lookup) {
		return nil, nil
	}

	req := netx.NewRequest(http.MethodGet, dictionaryapiEntriesURL+url.PathEscape(lookup))
	req.SetHeader("Accept", "application/json")
	return req, nil
}

// dictionaryapiWordShaped reports whether the query can be an English
// headword: one to three words of Latin letters, apostrophes and hyphens, short
// enough to be a word rather than a question.
func dictionaryapiWordShaped(query string) bool {
	if query == "" || utf8.RuneCountInString(query) > dictionaryapiMaxRunes {
		return false
	}
	if words := strings.Fields(query); len(words) == 0 || len(words) > dictionaryapiMaxWords {
		return false
	}
	for _, r := range query {
		switch {
		// Latin only: the endpoint has no entries in another script, so sending
		// a Cyrillic or CJK query guarantees the 404 this gate exists to avoid.
		case unicode.Is(unicode.Latin, r), r == ' ', r == '\'', r == '-', r == '’', r == '\u00a0':
		default:
			return false
		}
	}
	return true
}

func (d *dictionaryapi) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var entries []dictionaryapiEntry
	if err := json.Unmarshal(resp.Body, &entries); err != nil {
		return nil, fmt.Errorf("dictionaryapi: parse error: %w", err)
	}

	query := ""
	if q != nil {
		query = engine.CleanSpace(q.Query)
	}

	out := &engine.Results{}
	for _, entry := range entries {
		word := engine.FirstNonEmpty(engine.CleanSpace(entry.Word), query)
		if word == "" {
			continue
		}
		base := dictionaryapiEntryURL(entry, word)

		// One result per part of speech, in payload order. "run" lists "verb"
		// twice (two etymologies), so the senses are merged by name.
		order := make([]string, 0, len(entry.Meanings))
		senses := make(map[string][]string, len(entry.Meanings))
		for _, meaning := range entry.Meanings {
			pos := engine.CleanSpace(meaning.PartOfSpeech)
			if _, seen := senses[pos]; !seen {
				order = append(order, pos)
			}
			for _, definition := range meaning.Definitions {
				text := engine.CleanSpace(definition.Definition)
				if text == "" || len(senses[pos]) >= dictionaryapiDefinitions {
					continue
				}
				senses[pos] = append(senses[pos], text)
			}
		}

		for _, pos := range order {
			definitions := senses[pos]
			if len(definitions) == 0 {
				continue
			}
			title := word
			link := base
			if pos != "" {
				title = word + " (" + strings.ToLower(pos) + ")"
				link = base + "#" + dictionaryapiAnchor(pos)
			}
			out.Add(d.Info().Name, models.Result{
				URL:     link,
				Title:   title,
				Content: dictionaryapiClip(strings.Join(definitions, " · "), dictionaryapiSnippetRunes),
			})
		}
	}

	return out, nil
}

// dictionaryapiEntryURL is the page a hit links to: the source the payload
// names for the headword. The list can lead with a different page (the senses
// of "run" cite /wiki/rin), so a source whose title is the headword wins and
// the first absolute source is only the fallback.
func dictionaryapiEntryURL(entry dictionaryapiEntry, word string) string {
	var fallback string
	for _, source := range entry.SourceURLs {
		source = engine.CleanSpace(source)
		if !strings.HasPrefix(source, "http://") && !strings.HasPrefix(source, "https://") {
			continue
		}
		if fallback == "" {
			fallback = source
		}
		if dictionaryapiSameHeadword(source, word) {
			return source
		}
	}
	if fallback != "" {
		return fallback
	}
	return dictionaryapiWordURL + url.PathEscape(strings.ReplaceAll(word, " ", "_"))
}

// dictionaryapiSameHeadword reports whether a wiki source URL points at the
// word itself.
func dictionaryapiSameHeadword(source, word string) bool {
	parsed, err := url.Parse(source)
	if err != nil {
		return false
	}
	title := strings.TrimPrefix(parsed.Path, "/wiki/")
	if decoded, err := url.PathUnescape(title); err == nil {
		title = decoded
	}
	title = strings.ReplaceAll(title, "_", " ")
	return strings.EqualFold(strings.TrimSpace(title), strings.TrimSpace(word))
}

// dictionaryapiAnchor turns a part of speech into the MediaWiki section id
// Wiktionary uses. The heading is "===Proper noun===", so only its first letter
// is upper case and Spaces become underscores: "proper noun" → "Proper_noun",
// "interjection" → "Interjection".
func dictionaryapiAnchor(pos string) string {
	fields := strings.Fields(pos)
	if len(fields) == 0 {
		return ""
	}
	runes := []rune(strings.Join(fields, "_"))
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

// dictionaryapiClip truncates s to at most max runes, marking the cut.
func dictionaryapiClip(s string, max int) string {
	s = engine.CleanSpace(s)
	if s == "" || max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	// The ellipsis counts against the budget, so a snippet never exceeds max runes.
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
