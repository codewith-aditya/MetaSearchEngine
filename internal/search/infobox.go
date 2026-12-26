package search

import (
	"sort"
	"strings"
	"unicode/utf8"

	"metasucherengine/internal/models"
)

// Display types: which result template renders a hit. They mirror the
// templates SearXNG dispatches on in searx/templates/*/result_templates/ —
// images.html, videos.html, map.html and default.html.
const (
	DisplayTypeDefault = "default"
	DisplayTypeImage   = "image"
	DisplayTypeVideo   = "video"
	DisplayTypeMap     = "map"
)

// infoboxVideoDurationKeys are the metadata keys engines use for the length of
// a clip. "length" is the one the Go engines in internal/engine/impl fill in
// ("2:05"); the others are accepted because SearXNG engines are not uniform
// about the spelling.
var infoboxVideoDurationKeys = []string{"length", "duration", "duration_seconds"}

// InfoboxKey returns the key under which mergeInfoboxes files an infobox's
// engine list: the infobox ID, or — for the engines that ship no ID — the
// lower-cased, trimmed Infobox name (falling back to meta "title"/"name").
//
// Always look the map up through this function rather than through ib.ID, so
// that ID-less infoboxes are found too:
//
//	merged, engines := mergeInfoboxes(all)
//	engines[InfoboxKey(merged[0])] // [wikipedia duckduckgo]
func InfoboxKey(ib models.Infobox) string {
	if id := strings.TrimSpace(ib.ID); id != "" {
		return id
	}
	return infoboxName(ib)
}

// infoboxName is the comparable identity of an infobox's name: trimmed,
// white-space collapsed and lower-cased, so "Wikipedia" and "  wikipedia "
// address the same card. It prefers the Infobox field and falls back to the
// meta keys some engines use instead.
func infoboxName(ib models.Infobox) string {
	if name := infoboxLabel(ib.Infobox); name != "" {
		return name
	}
	for _, key := range []string{"title", "name"} {
		if name := infoboxLabel(ib.Meta[key]); name != "" {
			return name
		}
	}
	return ""
}

// infoboxLabel normalises a label or name for comparison: trimmed, inner
// white-space collapsed, lower-cased.
func infoboxLabel(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// infoboxLen counts characters, not bytes: SearXNG's "keep the longest value"
// compares Python strings, which are sequences of code points.
func infoboxLen(s string) int { return utf8.RuneCountInString(s) }

// mergeInfoboxes folds the infoboxes of every engine into one list.
//
// It ports searx/results.py's infobox merging (_merge_infobox /
// merge_two_infoboxes) to this shape: two infoboxes are the same card when
// their ID matches, or — for the engines that ship no ID — when their names
// match case-insensitively. Merging keeps the first engine, keeps the longer
// Content, unions Attributes by Label (the longer Value wins, the first label
// spelling is kept), appends URLs that are not there yet, keeps the first
// infobox name/ID and fills in the meta keys that are missing.
//
// The engines are returned in a parallel map keyed by InfoboxKey of the merged
// entry, in first-seen order: models.Infobox has no Engines field, and this
// package must not invent one.
//
// The input is never mutated: merged entries own their slices and maps.
func mergeInfoboxes(list []models.Infobox) ([]models.Infobox, map[string][]string) {
	merged := make([]models.Infobox, 0, len(list))
	perEntry := make([][]string, 0, len(list))

	for _, ib := range list {
		if idx := infoboxIndex(merged, ib); idx >= 0 {
			mergeInfobox(&merged[idx], ib)
			perEntry[idx] = infoboxAppendEngine(perEntry[idx], ib.Engine)
			continue
		}
		merged = append(merged, infoboxClone(ib))
		perEntry = append(perEntry, infoboxAppendEngine(nil, ib.Engine))
	}

	// The map is built from the merged entries (not while merging) so that its
	// keys always agree with InfoboxKey of the returned list, even when a later
	// duplicate donated the ID the first one was missing.
	engines := make(map[string][]string, len(merged))
	for i := range merged {
		key := InfoboxKey(merged[i])
		if _, ok := engines[key]; !ok {
			engines[key] = []string{}
		}
		for _, name := range perEntry[i] {
			engines[key] = infoboxAppendEngine(engines[key], name)
		}
	}
	return merged, engines
}

// infoboxIndex returns the position in merged that src belongs to, or -1.
func infoboxIndex(merged []models.Infobox, src models.Infobox) int {
	for i := range merged {
		if infoboxMatches(merged[i], src) {
			return i
		}
	}
	return -1
}

// infoboxMatches applies SearXNG's identity rule: the same non-empty ID, or —
// when at least one of the two cards has no ID — the same name.
//
// Two cards that both carry a different ID are two entities even when their
// names agree, because the name is the publisher, not the subject: every
// Wikipedia card is called "wikipedia" (see internal/engine/impl/wikipedia.go)
// and only the ID separates Go from Rust. A card without an ID has nothing else
// to be identified by, so it merges into the matching one.
func infoboxMatches(dst, src models.Infobox) bool {
	dstID := strings.TrimSpace(dst.ID)
	srcID := strings.TrimSpace(src.ID)
	if srcID != "" && dstID == srcID {
		return true
	}
	if dstID != "" && srcID != "" {
		return false
	}
	name := infoboxName(src)
	if name == "" {
		return false
	}
	return infoboxName(dst) == name
}

// mergeInfobox folds src into dst in place. dst is one of the copies owned by
// mergeInfoboxes, so its slices may be replaced freely.
func mergeInfobox(dst *models.Infobox, src models.Infobox) {
	if strings.TrimSpace(dst.ID) == "" && strings.TrimSpace(src.ID) != "" {
		dst.ID = strings.TrimSpace(src.ID)
	}
	if strings.TrimSpace(dst.Infobox) == "" && strings.TrimSpace(src.Infobox) != "" {
		dst.Infobox = src.Infobox
	}
	// Prefer the longer summary, like SearXNG.
	if infoboxLen(src.Content) > infoboxLen(dst.Content) {
		dst.Content = src.Content
	}
	// The first engine keeps the card; the rest are recorded in the engine map.
	if strings.TrimSpace(dst.Engine) == "" && strings.TrimSpace(src.Engine) != "" {
		dst.Engine = src.Engine
	}
	dst.Attributes = infoboxMergeAttributes(dst.Attributes, src.Attributes)
	dst.URLs = infoboxMergeURLs(dst.URLs, src.URLs)
	dst.Meta = infoboxMergeMeta(dst.Meta, src.Meta)
}

// infoboxMergeAttributes unions attributes by label: a label that is already
// there keeps its position and spelling, but takes the longer value; new labels
// are appended in the order they arrived.
func infoboxMergeAttributes(dst, src []models.InfoboxAttr) []models.InfoboxAttr {
	out := make([]models.InfoboxAttr, len(dst), len(dst)+len(src))
	copy(out, dst)

	index := make(map[string]int, len(out)+len(src))
	for i, attr := range out {
		// A label repeated inside dst keeps its first slot: that is the one an
		// incoming value replaces.
		key := infoboxAttrKey(attr)
		if _, ok := index[key]; !ok {
			index[key] = i
		}
	}
	for _, attr := range src {
		key := infoboxAttrKey(attr)
		if i, ok := index[key]; ok {
			if infoboxLen(attr.Value) > infoboxLen(out[i].Value) {
				out[i].Value = attr.Value
			}
			continue
		}
		index[key] = len(out)
		out = append(out, attr)
	}
	return out
}

// infoboxAttrKey identifies an attribute by its label. Unlabelled attributes
// fall back to their value, so exact duplicates collapse but distinct notes
// survive.
func infoboxAttrKey(attr models.InfoboxAttr) string {
	if label := infoboxLabel(attr.Label); label != "" {
		return label
	}
	return "\x00" + attr.Value
}

// infoboxMergeURLs appends the links dst does not have yet, keeping dst's
// order and titles.
func infoboxMergeURLs(dst, src []models.InfoboxURL) []models.InfoboxURL {
	out := make([]models.InfoboxURL, len(dst), len(dst)+len(src))
	copy(out, dst)

	seen := make(map[string]bool, len(out)+len(src))
	for _, u := range out {
		seen[infoboxURLKey(u)] = true
	}
	for _, u := range src {
		key := infoboxURLKey(u)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, u)
	}
	return out
}

// infoboxURLKey dedupes by URL (trailing slash ignored) and by title when a
// link carries no URL.
func infoboxURLKey(u models.InfoboxURL) string {
	if link := strings.TrimSpace(u.URL); link != "" {
		return strings.TrimSuffix(link, "/")
	}
	return strings.TrimSpace(u.Title)
}

// infoboxMergeMeta fills in the meta keys dst is missing. Existing keys win: a
// card's own engine value is the more specific one.
func infoboxMergeMeta(dst, src map[string]string) map[string]string {
	if len(src) == 0 {
		return dst
	}
	if dst == nil {
		dst = make(map[string]string, len(src))
	}
	for k, v := range src {
		if _, ok := dst[k]; !ok {
			dst[k] = v
		}
	}
	return dst
}

// infoboxClone deep-copies an infobox so that merging never writes through to
// the caller's slices or maps.
func infoboxClone(ib models.Infobox) models.Infobox {
	out := ib
	if ib.Attributes != nil {
		out.Attributes = make([]models.InfoboxAttr, len(ib.Attributes))
		copy(out.Attributes, ib.Attributes)
	}
	if ib.URLs != nil {
		out.URLs = make([]models.InfoboxURL, len(ib.URLs))
		copy(out.URLs, ib.URLs)
	}
	if ib.Meta != nil {
		out.Meta = make(map[string]string, len(ib.Meta))
		for k, v := range ib.Meta {
			out.Meta[k] = v
		}
	}
	return out
}

// infoboxAppendEngine appends an engine name once, skipping blanks.
func infoboxAppendEngine(list []string, name string) []string {
	name = strings.TrimSpace(name)
	if name == "" {
		return list
	}
	for _, existing := range list {
		if existing == name {
			return list
		}
	}
	return append(list, name)
}

// orderInfoboxes returns the infoboxes in a deterministic order: engine name,
// then ID, then Infobox name. Equal entries keep their incoming order, so the
// result is stable across runs and goroutine scheduling.
//
// The input is not modified; the returned slice is always non-nil so that it
// serialises as [] rather than null.
func orderInfoboxes(list []models.Infobox) []models.Infobox {
	out := make([]models.Infobox, len(list))
	copy(out, list)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Engine != out[j].Engine {
			return out[i].Engine < out[j].Engine
		}
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].Infobox < out[j].Infobox
	})
	return out
}

// DisplayTypeFor maps a result to the template that renders it: "image",
// "video", "map" or "default".
//
// An explicit Result.Template wins, exactly as SearXNG lets an engine choose its
// result template ("images.html", "videos.html", "map.html"). Otherwise the
// category decides, and the result's own fields have to back it up: an image is
// only an image when it carries an ImgSrc, and a video only when it carries an
// embedded player or a duration in Metadata. Everything else — including a
// general hit that merely has a thumbnail — is "default", so ordinary results
// are not rendered as image cards.
func DisplayTypeFor(category string, res models.Result) string {
	if display := displayTypeFromTemplate(res.Template); display != "" {
		return display
	}

	cat := models.NormalizeCategory(category)
	if cat == "" {
		cat = models.NormalizeCategory(res.Category)
	}
	switch cat {
	case models.CategoryMap:
		return DisplayTypeMap
	case models.CategoryImages:
		if strings.TrimSpace(res.ImgSrc) != "" {
			return DisplayTypeImage
		}
	case models.CategoryVideos:
		if strings.TrimSpace(res.IFrameSrc) != "" || hasVideoDuration(res) {
			return DisplayTypeVideo
		}
	}
	return DisplayTypeDefault
}

// displayTypeFromTemplate recognises the SearXNG template names. "" means "no
// hint", so an unknown or default template falls back to the category logic.
func displayTypeFromTemplate(template string) string {
	name := strings.ToLower(strings.TrimSpace(template))
	name = strings.TrimSuffix(name, ".html")
	switch {
	case name == "" || name == "default":
		return ""
	case strings.Contains(name, "image") || strings.Contains(name, "img"):
		return DisplayTypeImage
	case strings.Contains(name, "video"):
		return DisplayTypeVideo
	case strings.Contains(name, "map"):
		return DisplayTypeMap
	}
	return ""
}

// hasVideoDuration reports whether the result carries a clip length.
func hasVideoDuration(res models.Result) bool {
	for _, key := range infoboxVideoDurationKeys {
		if strings.TrimSpace(res.Metadata[key]) != "" {
			return true
		}
	}
	return false
}
