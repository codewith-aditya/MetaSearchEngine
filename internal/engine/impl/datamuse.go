package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// datamuse asks Datamuse for words that mean the same as the query. The
// endpoint is the one the datamuse.com front page uses: /words with ml ("means
// like"), no key and no cookies, one JSON array back — one object per word,
// best match first, each with the WordNet tags that justify it.
//
// md=d asks for definitions in the same round trip, which is what makes a hit
// show "noun: A pedal bicycle, as distinguished from a motorized bicycle"
// instead of a bare word. Most words carry one; the ones that do not fall back
// to the part-of-speech tags, so a snippet is never invented prose.
//
// The API has no offset — max caps the list and paging is not a parameter — so
// the engine answers page 1 only and stays out of pages 2..N.
type datamuse struct{ *engine.Base }

const (
	// datamuseSearchURL is the /words endpoint.
	datamuseSearchURL = "https://api.datamuse.com/words"
	// datamuseMax is the number of words requested; it is also the API maximum.
	datamuseMax = 20
	// datamuseSnippetRunes is the display budget, ellipsis included.
	datamuseSnippetRunes = 300
	// datamuseWordURL renders the dictionary entry a word links to. Datamuse
	// returns vocabulary, not documents: the page that explains "pushbike" is
	// its Wiktionary entry, which is also where the definitions come from.
	datamuseWordURL = "https://en.wiktionary.org/wiki/"
)

func init() {
	engine.Register("datamuse", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newDatamuseEngine(cfg), nil
	})
}

// newDatamuseEngine builds the engine with its default metadata. The test calls
// it directly, so it asserts the same Info the registry serves.
func newDatamuseEngine(cfg config.EngineConfig) *datamuse {
	return &datamuse{Base: engine.NewBase(cfg, engine.Info{
		Name:       "datamuse",
		Key:        "datamuse",
		Shortcut:   "dmus",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     false,
		Weight:     1.0,
	})}
}

// datamuseItem is one word of the answer. score is the association strength
// (higher first), tags carries "syn"/"n"/"v"/"adj"… and defs the WordNet
// definitions requested with md=d, each written as "n\tsentence".
type datamuseItem struct {
	Word  string   `json:"word"`
	Score int      `json:"score"`
	Tags  []string `json:"tags"`
	Defs  []string `json:"defs"`
}

func (d *datamuse) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// There is no offset parameter: a second page would repeat the first one.
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > 1 {
		return nil, nil
	}

	query := engine.CleanSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("ml", query)
	args.Set("max", strconv.Itoa(datamuseMax))
	// md=d adds the WordNet definitions to every object.
	args.Set("md", "d")

	req := netx.NewRequest(http.MethodGet, datamuseSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (d *datamuse) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var items []datamuseItem
	if err := json.Unmarshal(resp.Body, &items); err != nil {
		return nil, fmt.Errorf("datamuse: parse error: %w", err)
	}

	// The API already answers in score order; sorting on score makes that
	// explicit and keeps the list stable if the backend ever changes.
	sort.SliceStable(items, func(i, j int) bool { return items[i].Score > items[j].Score })

	out := &engine.Results{}
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		word := engine.CleanSpace(item.Word)
		if word == "" {
			continue
		}
		// A query can come back as its own association ("bicycle" → "bicycle");
		// repeating the query as a result helps nobody.
		key := strings.ToLower(word)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		out.Add(d.Info().Name, models.Result{
			URL:     datamuseLink(word),
			Title:   word,
			Content: datamuseSnippet(item),
		})
	}

	return out, nil
}

// datamuseLink builds the Wiktionary entry for a word. Spaces become
// underscores (the wiki's title form) and everything else is path-escaped, so
// an apostrophe or a bracket never breaks the URL.
func datamuseLink(word string) string {
	return datamuseWordURL + url.PathEscape(strings.ReplaceAll(word, " ", "_"))
}

// datamuseSnippet prefers the first WordNet definition and falls back to the
// tags, which describe the word without quoting anybody. A word that arrives
// with neither (the API answers bare words for rare multi-word terms) still
// gets the one claim the request itself makes: it means something like the
// query.
func datamuseSnippet(item datamuseItem) string {
	for _, raw := range item.Defs {
		if snippet := datamuseDefinition(raw); snippet != "" {
			return snippet
		}
	}
	if snippet := datamuseTags(item.Tags); snippet != "" {
		return snippet
	}
	return "similar meaning"
}

// datamuseDefinition renders a "n\tdefinition" pair as "noun: definition".
// The tab is split off before the whitespace is normalised, because CleanSpace
// turns it into a space. Words whose defs entry has no tab keep the text as it
// arrived.
func datamuseDefinition(raw string) string {
	tag, text, found := strings.Cut(raw, "\t")
	if !found {
		return datamuseClip(raw, datamuseSnippetRunes)
	}
	tag = engine.CleanSpace(tag)
	text = engine.CleanSpace(text)
	if text == "" {
		return ""
	}
	if label := datamusePartOfSpeech(tag); label != "" {
		return datamuseClip(label+": "+text, datamuseSnippetRunes)
	}
	return datamuseClip(text, datamuseSnippetRunes)
}

// datamuseTags describes a word by its WordNet tags: "synonym · noun · verb".
// Tags that only describe the result set ("results_type:*") are dropped.
func datamuseTags(tags []string) string {
	parts := make([]string, 0, len(tags))
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		tag = strings.ToLower(engine.CleanSpace(tag))
		label := tag
		switch {
		case tag == "syn":
			label = "synonym"
		case tag == "ant":
			label = "antonym"
		case strings.HasPrefix(tag, "results_type:"), strings.HasPrefix(tag, "rel_"):
			continue
		case datamusePartOfSpeech(tag) != "":
			label = datamusePartOfSpeech(tag)
		}
		if _, dup := seen[label]; dup {
			continue
		}
		seen[label] = struct{}{}
		parts = append(parts, label)
	}
	return datamuseClip(strings.Join(parts, " · "), datamuseSnippetRunes)
}

// datamusePartOfSpeech maps Datamuse's one letter WordNet tags to a label.
func datamusePartOfSpeech(tag string) string {
	switch strings.ToLower(strings.TrimSpace(tag)) {
	case "n":
		return "noun"
	case "v":
		return "verb"
	case "adj":
		return "adjective"
	case "adv":
		return "adverb"
	case "u":
		return "undefined"
	}
	return ""
}

// datamuseClip truncates s to at most max runes, marking the cut.
func datamuseClip(s string, max int) string {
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
