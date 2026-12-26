// SPDX-License-Identifier: AGPL-3.0-or-later

package traits

// This file is the runtime half of the package.  data.go is the static table
// compiled into the binary; an *overlay* is a second set of tables installed at
// run time from SearXNG's searx/data/engine_traits.json -- the same file data.go
// is filtered from, but complete and unfiltered.  internal/scheduler fetches it
// periodically (upstream's searx/scheduler.py + fetch_traits) and hands the
// parsed result to [ReplaceOverlay], so a table whose values the origin engines
// have changed, or one that was dropped to keep data.go small, takes effect
// without a rebuild.
//
// The rules are deliberately boring:
//
//   - the overlay is replaced as a whole, never patched: one atomic pointer
//     swap, so a reader sees either the previous set of tables or the new one,
//     never a mixture and never a map that is being written to;
//   - [ReplaceOverlay] stores a copy and [Overlay] hands out a copy, so the
//     caller's map and the package's map cannot alias.  A caller that mutates
//     the map it passed in cannot change a lookup afterwards, and a reader that
//     mutates what it got from [Overlay] cannot either;
//   - [Language] and [Region] consult the overlay first and fall through to the
//     static table on a *per-lookup* miss.  An overlay fetched from upstream can
//     therefore only add resolutions, never remove them: upstream that drops a
//     locale tomorrow must not turn a working ":de" into a miss today;
//   - a nil or empty map clears the overlay.  The static tables are the
//     baseline, the overlay is an addition on top of them;
//   - [Get], [Engines] and [Locales] stay static: they describe what this binary
//     was built with.  The installed overlay is reported through [Overlay].
//
// One gap is written down rather than faked: upstream's `all_locale` is parsed
// and then ignored, because [Table] has no field for it.  SearXNG's "all"
// language keeps resolving through the static engineAllLocales table, so an
// engine known only to the overlay has no "default language" value here.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
)

// dataTypeV1 is the only entry shape [ParseUpstreamTraitJSON] accepts.  Upstream
// writes "traits_v1" in every entry of engine_traits.json today; a different
// value means the file changed shape, and guessing would install wrong values in
// front of the origin engines, so it is an error instead.
const dataTypeV1 = "traits_v1"

// overlaySnapshot is the immutable table set published by the last
// [ReplaceOverlay].  Nothing mutates it after publication: a writer builds a new
// snapshot, readers only read.
type overlaySnapshot struct {
	tables map[string]Table
}

// overlay is the process-wide dynamic table set.  atomic.Pointer gives swap and
// read without a lock: a lookup costs one atomic load plus two map hits, which
// matters because [Language] and [Region] sit on the request path of every
// engine that honours a locale.
var overlay atomic.Pointer[overlaySnapshot]

// ReplaceOverlay installs tables as the runtime overlay, replacing whatever was
// installed before.  It is safe to call from any goroutine at any time, and it
// is the only writer of the overlay.
//
// The map and every table in it are copied, so the caller keeps ownership of
// what it passed in.  A nil or empty map clears the overlay.  Engine names are
// normalised the way [Get] normalises them, so "google images", "google.images"
// and "google_images" are one entry; when two spellings collide the one that
// sorts first wins, which keeps the result independent of map iteration order.
func ReplaceOverlay(tables map[string]Table) {
	if len(tables) == 0 {
		overlay.Store(nil)
		return
	}
	snapshot := &overlaySnapshot{tables: make(map[string]Table, len(tables))}
	// origins records which spelling claimed a normalised key, so a collision is
	// resolved deterministically instead of by map iteration order.
	origins := make(map[string]string, len(tables))
	for name, table := range tables {
		key := normaliseEngine(name)
		if key == "" {
			continue
		}
		if winner, clash := origins[key]; clash && winner <= name {
			continue
		}
		origins[key] = name
		snapshot.tables[key] = cloneTable(table)
	}
	if len(snapshot.tables) == 0 {
		overlay.Store(nil)
		return
	}
	overlay.Store(snapshot)
}

// Overlay returns a copy of the installed overlay -- the tables the last
// [ReplaceOverlay] published, keyed by normalised engine name -- for /stats and
// for tests.  The copy is deep: mutating the map, or any table in it, cannot
// change a lookup.  The result is nil when no overlay is installed, which is
// also what an empty map leaves behind.
func Overlay() map[string]Table {
	snapshot := overlay.Load()
	if snapshot == nil {
		return nil
	}
	out := make(map[string]Table, len(snapshot.tables))
	for name, table := range snapshot.tables {
		out[name] = cloneTable(table)
	}
	return out
}

// cloneTable copies a table so that published maps are never reachable from the
// caller.  A nil map stays nil, so [Table] keeps its "no such table" shape.
func cloneTable(table Table) Table {
	out := Table{}
	if table.Languages != nil {
		out.Languages = make(map[string]string, len(table.Languages))
		for locale, code := range table.Languages {
			out.Languages[locale] = code
		}
	}
	if table.Regions != nil {
		out.Regions = make(map[string]string, len(table.Regions))
		for locale, code := range table.Regions {
			out.Regions[locale] = code
		}
	}
	return out
}

// overlayTable returns engine's table from the installed overlay.  Names are
// normalised, and the static alias table is applied in the overlay's direction
// too, so an overlay that only carries upstream's "google" still answers for
// "google_images".
func overlayTable(engine string) (Table, bool) {
	snapshot := overlay.Load()
	if snapshot == nil {
		return Table{}, false
	}
	key := normaliseEngine(engine)
	if table, ok := snapshot.tables[key]; ok {
		return table, true
	}
	if parent, ok := engineAliases[key]; ok {
		if table, ok := snapshot.tables[parent]; ok {
			return table, true
		}
	}
	return Table{}, false
}

// overlayLanguage resolves locale in the overlay alone, without the static
// table, so that [Language] can tell "the overlay knows this" apart from "fall
// through to the compiled table".  It returns the overlay's immutable maps,
// which callers must not mutate.
func overlayLanguage(engine, locale string) (string, bool) {
	table, ok := overlayTable(engine)
	if !ok {
		return "", false
	}
	return resolve(table.Languages, locale)
}

// overlayRegion is overlayLanguage for region tables.
func overlayRegion(engine, locale string) (string, bool) {
	table, ok := overlayTable(engine)
	if !ok {
		return "", false
	}
	return resolve(table.Regions, locale)
}

// upstreamEngine is one entry of searx/data/engine_traits.json.  `custom` is
// engine-specific extra data (duckduckgo's lang_region pairs, wikipedia's netloc
// map) that [Table] has no place for; it is decoded as raw JSON and dropped.
type upstreamEngine struct {
	DataType  string            `json:"data_type"`
	AllLocale string            `json:"all_locale"`
	Languages map[string]string `json:"languages"`
	Regions   map[string]string `json:"regions"`
	Custom    json.RawMessage   `json:"custom"`
}

// ParseUpstreamTraitJSON parses SearXNG's searx/data/engine_traits.json into
// overlay tables.  The document is a JSON object keyed by engine name; each
// value is an object with `data_type` ("traits_v1"), `all_locale`, `languages`
// and `regions` maps from a SearXNG locale to the engine's own value, plus an
// engine-specific `custom` block:
//
//	{
//	  "google": {
//	    "all_locale": "ZZ",
//	    "custom": {},
//	    "data_type": "traits_v1",
//	    "languages": {"de": "lang_de"},
//	    "regions":   {"de-DE": "DE"}
//	  }
//	}
//
// The result is keyed by normalised engine name (see [ReplaceOverlay]) and can
// be handed straight to it.  `all_locale` and `custom` are ignored: [Table] has
// no field for either.  An engine with an empty map (upstream sends "languages":
// {} for bing) gets a nil map, the same shape the static tables use for "this
// engine has no table of that kind".
//
// The parser is strict on purpose, because this data decides which host and
// vocabulary a request goes out with: it rejects invalid or truncated JSON,
// trailing data, a document that is not an object, an entry that is not an
// object, language/region values that are not strings, and an unknown
// data_type.  A syntactically valid, empty document ("{}") is not an error --
// it parses to an empty map, which the scheduler treats as "no data".
func ParseUpstreamTraitJSON(data []byte) (map[string]Table, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("traits: empty trait document")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	var doc map[string]json.RawMessage
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("traits: decode trait document: %w", err)
	}
	if err := ensureEOF(dec); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, errors.New("traits: decode trait document: expected a JSON object, got null")
	}
	tables := make(map[string]Table, len(doc))
	for name, raw := range doc {
		key := normaliseEngine(name)
		if key == "" {
			return nil, fmt.Errorf("traits: engine %q: empty engine name", name)
		}
		table, err := decodeUpstreamEngine(name, raw)
		if err != nil {
			return nil, err
		}
		tables[key] = table
	}
	return tables, nil
}

// decodeUpstreamEngine validates and converts one entry of the document.
func decodeUpstreamEngine(name string, raw json.RawMessage) (Table, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return Table{}, fmt.Errorf("traits: engine %q: expected a JSON object", name)
	}
	var entry upstreamEngine
	if err := json.Unmarshal(trimmed, &entry); err != nil {
		return Table{}, fmt.Errorf("traits: engine %q: %w", name, err)
	}
	if entry.DataType != dataTypeV1 {
		return Table{}, fmt.Errorf("traits: engine %q: unsupported data_type %q, want %q", name, entry.DataType, dataTypeV1)
	}
	table := Table{Languages: entry.Languages, Regions: entry.Regions}
	// Upstream sends an empty object where an engine has no table at all (bing
	// publishes no languages); keep the static tables' shape for that, so a
	// caller can test for nil.
	if len(table.Languages) == 0 {
		table.Languages = nil
	}
	if len(table.Regions) == 0 {
		table.Regions = nil
	}
	return table, nil
}

// ensureEOF rejects a document with more than one JSON value: trailing bytes
// mean the payload is not the file we think it is, and silently ignoring them
// would hide a truncated or concatenated response.
func ensureEOF(dec *json.Decoder) error {
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("traits: decode trait document: unexpected trailing data")
		}
		return fmt.Errorf("traits: decode trait document: %w", err)
	}
	return nil
}
