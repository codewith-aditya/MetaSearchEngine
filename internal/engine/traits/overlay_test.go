// SPDX-License-Identifier: AGPL-3.0-or-later

package traits

// Tests for the runtime overlay (overlay.go) and for the upstream parser.
//
// testdata/engine_traits.json is a TRIMMED copy of SearXNG's
// searx/data/engine_traits.json, fetched 2026-12-27 from
// raw.githubusercontent.com/searxng/searxng/master (203,586 bytes, 48 engines).
// Only three engines are kept -- google, bing, duckduckgo, 838 locale rows in
// total -- and everything inside them is verbatim upstream data, `custom` blocks
// included.  The trim keeps the file small enough to review; the three engines
// were chosen because they cover the three shapes the parser has to survive: a
// table with both maps (google, duckduckgo), a table with regions only (bing),
// an `all_locale` value, and duckduckgo's engine-specific `custom.lang_region`
// block.  The expectation values below are copied from the upstream file by hand
// rather than re-derived from the fixture, so a corrupted fixture fails a test.

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"
)

// installOverlay replaces the package overlay and clears it again when the test
// ends, so one test cannot leak a table into the next.
func installOverlay(t *testing.T, tables map[string]Table) {
	t.Helper()
	ReplaceOverlay(tables)
	t.Cleanup(func() { ReplaceOverlay(nil) })
}

// testOverlay is an overlay that disagrees with the static table on purpose: for
// google it overrides "de" (static "lang_de"), adds the overlay-only locale "eu",
// and leaves "fr" to the static fallback.
func testOverlay() map[string]Table {
	return map[string]Table{
		"google": {
			Languages: map[string]string{"de": "overlay_de", "eu": "lang_eu"},
			Regions:   map[string]string{"de-DE": "OVERLAY-DE"},
		},
	}
}

// checkLanguage and checkRegion assert the full contract of a lookup: the value
// and, for a miss, that the second result really is false.  An empty want is a
// miss -- no upstream table carries an empty value.
func checkLanguage(t *testing.T, cases []lookupCase) {
	t.Helper()
	for _, c := range cases {
		got, ok := Language(c.engine, c.locale)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("Language(%q, %q) = %q, %v; want %q, %v", c.engine, c.locale, got, ok, c.want, c.want != "")
		}
	}
}

func checkRegion(t *testing.T, cases []lookupCase) {
	t.Helper()
	for _, c := range cases {
		got, ok := Region(c.engine, c.locale)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("Region(%q, %q) = %q, %v; want %q, %v", c.engine, c.locale, got, ok, c.want, c.want != "")
		}
	}
}

// TestOverlayWinsOverStatic pins the precedence rule: an overlay entry beats the
// compiled table, an overlay miss falls through to the compiled table, and an
// engine without an overlay entry is untouched.
func TestOverlayWinsOverStatic(t *testing.T) {
	// Baseline: no overlay installed.
	checkLanguage(t, []lookupCase{{"google", "de", "lang_de"}, {"google", "eu", ""}})
	if got := Overlay(); got != nil {
		t.Fatalf("Overlay() before any install = %v, want nil", got)
	}

	installOverlay(t, testOverlay())

	checkLanguage(t, []lookupCase{
		{"google", "de", "overlay_de"},    // overlay value beats static "lang_de"
		{"google", "de-AT", "overlay_de"}, // the language fallback works inside the overlay
		{"google", "eu", "lang_eu"},       // overlay-only locale
		{"google", "fr", "lang_fr"},       // overlay miss -> static table
		{"google", "all", "ZZ"},           // all_locale is static, the overlay has none
		{"google", "zz", ""},              // miss in both stays a miss
		{"duckduckgo", "de", "de_DE"},     // engine without an overlay entry
		{"bing", "de", ""},                // static miss stays a miss
		{"unknown_engine", "de", ""},
	})

	checkRegion(t, []lookupCase{
		{"google", "de-DE", "OVERLAY-DE"}, // overlay value beats static "DE"
		{"google", "fr-FR", "FR"},         // overlay miss -> static table
		{"bing", "de-DE", "de-de"},        // static, untouched
		{"duckduckgo", "de-DE", "de-de"},
		{"unknown_engine", "de-DE", ""},
	})

	// An overlay entry with no maps at all still falls through on every lookup.
	ReplaceOverlay(map[string]Table{"bing": {}})
	checkRegion(t, []lookupCase{{"bing", "de-DE", "de-de"}, {"duckduckgo", "de-DE", "de-de"}})
}

// TestOverlayIsCopiedBothWays checks that the overlay is a value, not a shared
// map: the caller cannot change an installed table, and a reader cannot change
// the installed table through [Overlay].
func TestOverlayIsCopiedBothWays(t *testing.T) {
	languages := map[string]string{"de": "overlay_de"}
	regions := map[string]string{"de-DE": "OVERLAY-DE"}
	tables := map[string]Table{"google": {Languages: languages, Regions: regions}}
	ReplaceOverlay(tables)
	t.Cleanup(func() { ReplaceOverlay(nil) })

	// Mutating what was passed in, after the swap, must not reach the overlay.
	tables["google"] = Table{Languages: map[string]string{"de": "mutated_entry"}}
	delete(tables, "google")
	languages["de"] = "mutated_map"
	regions["de-DE"] = "MUTATED"
	languages["xx"] = "added_later"

	checkLanguage(t, []lookupCase{{"google", "de", "overlay_de"}, {"google", "xx", ""}})
	checkRegion(t, []lookupCase{{"google", "de-DE", "OVERLAY-DE"}})

	// ... and neither must mutating what [Overlay] returns.
	got := Overlay()
	if want := map[string]Table{"google": {Languages: map[string]string{"de": "overlay_de"}, Regions: map[string]string{"de-DE": "OVERLAY-DE"}}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Overlay() = %v, want %v", got, want)
	}
	got["google"].Languages["de"] = "reader_mutated"
	got["google"].Regions["de-DE"] = "READER_MUTATED"
	delete(got, "google")

	checkLanguage(t, []lookupCase{{"google", "de", "overlay_de"}})
	checkRegion(t, []lookupCase{{"google", "de-DE", "OVERLAY-DE"}})
	if again := Overlay(); len(again) != 1 {
		t.Fatalf("Overlay() after a reader mutated its copy = %v, want one entry", again)
	}
}

// TestOverlaySwapIsSafe installs two different overlays while readers hammer
// Language, Region and Overlay.  Every read must see one complete table set --
// never a mixture, never a map being written to -- which the race detector
// checks for real, and the value assertions check for the semantics.
func TestOverlaySwapIsSafe(t *testing.T) {
	first := map[string]Table{"google": {Languages: map[string]string{"de": "first_de"}, Regions: map[string]string{"de-DE": "FIRST"}}}
	second := map[string]Table{"google": {Languages: map[string]string{"de": "second_de"}, Regions: map[string]string{"de-DE": "SECOND"}}}
	t.Cleanup(func() { ReplaceOverlay(nil) })

	// Install one of the two before the readers start, so every read below has an
	// overlay to see: the test is about swaps, not about the empty state.
	ReplaceOverlay(first)

	stop := make(chan struct{})
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			if i%2 == 0 {
				ReplaceOverlay(first)
			} else {
				ReplaceOverlay(second)
			}
		}
	}()

	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				switch code, ok := Language("google", "de"); {
				case !ok:
					t.Error("Language(google, de) missed while an overlay was installed")
				case code != "first_de" && code != "second_de":
					t.Errorf("Language(google, de) = %q, want one of the two installed values", code)
				}
				switch code, ok := Region("google", "de-DE"); {
				case !ok:
					t.Error("Region(google, de-DE) missed while an overlay was installed")
				case code != "FIRST" && code != "SECOND":
					t.Errorf("Region(google, de-DE) = %q, want one of the two installed values", code)
				}
				if got := Overlay(); len(got) != 1 || len(got["google"].Languages) != 1 {
					t.Errorf("Overlay() = %v, want exactly one one-row table", got)
				}
				// A locale the overlay does not carry must fall through to the
				// static table on every single read.
				if code, ok := Language("google", "fr"); !ok || code != "lang_fr" {
					t.Errorf("Language(google, fr) = %q, %v; want the static lang_fr", code, ok)
				}
			}
		}()
	}

	time.Sleep(50 * time.Millisecond)
	close(stop)
	wg.Wait()
}

// TestOverlayEmptyClears makes "no data" explicit: an empty map and a nil map
// both uninstall the overlay and hand the static tables back.
func TestOverlayEmptyClears(t *testing.T) {
	installOverlay(t, testOverlay())
	if got := Overlay(); len(got) != 1 {
		t.Fatalf("Overlay() after install = %v, want one entry", got)
	}

	ReplaceOverlay(map[string]Table{})
	if got := Overlay(); got != nil {
		t.Fatalf("Overlay() after an empty install = %v, want nil", got)
	}
	checkLanguage(t, []lookupCase{{"google", "de", "lang_de"}, {"google", "eu", ""}})

	installOverlay(t, testOverlay())
	ReplaceOverlay(nil)
	if got := Overlay(); got != nil {
		t.Fatalf("Overlay() after a nil install = %v, want nil", got)
	}
	checkRegion(t, []lookupCase{{"google", "de-DE", "DE"}})
}

// TestOverlayReplacesWholeSet pins that a swap replaces the engine set instead of
// merging into it: a table that is not in the new map is gone.
func TestOverlayReplacesWholeSet(t *testing.T) {
	installOverlay(t, map[string]Table{"google": {Languages: map[string]string{"de": "one"}}})
	checkLanguage(t, []lookupCase{{"google", "de", "one"}})

	ReplaceOverlay(map[string]Table{"bing": {Regions: map[string]string{"de-DE": "two"}}})
	checkLanguage(t, []lookupCase{{"google", "de", "lang_de"}})
	checkRegion(t, []lookupCase{{"bing", "de-DE", "two"}, {"google", "de-DE", "DE"}})
}

// TestOverlayLeavesStaticViewsAlone documents the boundary: [Get], [Engines] and
// [Locales] describe the compiled-in tables, while [Language], [Region] and
// [Overlay] are the runtime view.  It also checks that an engine known only to
// the overlay resolves, which is the point of the feature.
func TestOverlayLeavesStaticViewsAlone(t *testing.T) {
	installOverlay(t, map[string]Table{
		"google":         {Languages: map[string]string{"xx": "overlay_only"}},
		"example_engine": {Languages: map[string]string{"de": "example_de"}},
	})

	checkLanguage(t, []lookupCase{{"google", "xx", "overlay_only"}, {"example_engine", "de", "example_de"}})

	if table, ok := Get("google"); !ok || len(table.Languages["xx"]) != 0 {
		t.Fatalf("Get(google) = %v, %v; Get must stay on the compiled table", table, ok)
	}
	if slices.Contains(Locales("google"), "xx") {
		t.Fatal("Locales(google) reports an overlay-only locale; Locales must stay static")
	}
	if _, ok := Get("example_engine"); ok {
		t.Fatal("Get found an overlay-only engine; Get must stay static")
	}
	if slices.Contains(Engines(), "example_engine") {
		t.Fatal("Engines lists an overlay-only engine; Engines must stay static")
	}
}

// TestOverlayNormalisesNames checks the spellings: upstream publishes
// "google images", settings.yml says "google_images", and the aliases that share
// a table keep sharing it through the overlay.
func TestOverlayNormalisesNames(t *testing.T) {
	installOverlay(t, map[string]Table{
		"google images": {Languages: map[string]string{"de": "images_de"}},
		"google":        {Languages: map[string]string{"de": "google_de"}},
	})

	if got := Overlay(); !slices.Equal(slices.Sorted(maps.Keys(got)), []string{"google", "google_images"}) {
		t.Fatalf("Overlay() keys = %v", slices.Sorted(maps.Keys(got)))
	}
	checkLanguage(t, []lookupCase{
		{"google images", "de", "images_de"},
		{"google_images", "de", "images_de"},
		{"GOOGLE IMAGES", "de", "images_de"},
		{"google", "de", "google_de"},
	})

	// The static alias table applies to the overlay too: an overlay that only
	// carries "google" still answers for "google_images".
	ReplaceOverlay(map[string]Table{"google": {Languages: map[string]string{"de": "google_only"}}})
	checkLanguage(t, []lookupCase{{"google_images", "de", "google_only"}, {"google", "de", "google_only"}})
}

// TestOverlayNameCollisionIsDeterministic: two spellings that normalise to the
// same key are resolved by "the spelling that sorts first wins", not by map
// iteration order, which Go randomises.
func TestOverlayNameCollisionIsDeterministic(t *testing.T) {
	collision := map[string]Table{
		"google.images": {Languages: map[string]string{"de": "dot"}},
		"google images": {Languages: map[string]string{"de": "space"}},
	}
	t.Cleanup(func() { ReplaceOverlay(nil) })
	for run := range 32 {
		ReplaceOverlay(collision)
		if code, ok := Language("google_images", "de"); !ok || code != "space" {
			t.Fatalf("run %d: collision resolved to %q, %v; want \"space\" (\"google images\" sorts before \"google.images\")", run, code, ok)
		}
	}
}

// TestParseUpstreamTraitJSONFixture parses the trimmed upstream file and pins
// both its shape and a set of values, so a corrupted fixture or a loosened
// parser fails here.
func TestParseUpstreamTraitJSONFixture(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "engine_traits.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	tables, err := ParseUpstreamTraitJSON(data)
	if err != nil {
		t.Fatalf("ParseUpstreamTraitJSON: %v", err)
	}

	if got, want := slices.Sorted(maps.Keys(tables)), []string{"bing", "duckduckgo", "google"}; !slices.Equal(got, want) {
		t.Fatalf("engines = %v, want %v", got, want)
	}

	// Row counts: the fixture is a verbatim trim, so the totals must add up.
	for _, c := range []struct {
		engine    string
		languages int
		regions   int
	}{
		{"google", 133, 261},
		{"bing", 0, 313},
		{"duckduckgo", 69, 62},
	} {
		table := tables[c.engine]
		if len(table.Languages) != c.languages || len(table.Regions) != c.regions {
			t.Errorf("%s: %d languages / %d regions, want %d / %d",
				c.engine, len(table.Languages), len(table.Regions), c.languages, c.regions)
		}
	}
	if tables["bing"].Languages != nil {
		t.Errorf("bing languages = %v, want nil (upstream sends an empty object)", tables["bing"].Languages)
	}

	// Spot values, copied from upstream by hand.
	for _, c := range []struct {
		engine, kind, locale, want string
	}{
		{"google", "language", "de", "lang_de"},
		{"google", "language", "ak", "lang_ak"},
		{"google", "region", "de-DE", "DE"},
		{"google", "region", "eu-ES", "ES"},
		{"bing", "region", "de-DE", "de-de"},
		{"duckduckgo", "language", "de", "de_DE"},
		{"duckduckgo", "region", "de-DE", "de-de"},
	} {
		table := tables[c.engine]
		got := table.Languages[c.locale]
		if c.kind == "region" {
			got = table.Regions[c.locale]
		}
		if got != c.want {
			t.Errorf("%s %s[%q] = %q, want %q", c.engine, c.kind, c.locale, got, c.want)
		}
	}
}

// TestOverlayFromFixtureAddsUpstreamLocales is the end-to-end reason the overlay
// exists: data.go keeps 48 of google's 133 languages, so ":ak" is a miss today
// and resolves once the upstream table is installed.
func TestOverlayFromFixtureAddsUpstreamLocales(t *testing.T) {
	checkLanguage(t, []lookupCase{{"google", "ak", ""}}) // static: dropped
	checkRegion(t, []lookupCase{{"google", "eu-ES", ""}})

	data, err := os.ReadFile(filepath.Join("testdata", "engine_traits.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	tables, err := ParseUpstreamTraitJSON(data)
	if err != nil {
		t.Fatalf("ParseUpstreamTraitJSON: %v", err)
	}
	installOverlay(t, tables)

	checkLanguage(t, []lookupCase{
		{"google", "ak", "lang_ak"},
		{"google", "de", "lang_de"}, // agrees with the static table
		{"google", "zz", ""},        // still a miss
	})
	checkRegion(t, []lookupCase{
		{"google", "eu-ES", "ES"},
		{"google", "de-DE", "DE"},
		{"bing", "de-DE", "de-de"},
	})
}

// TestParseUpstreamTraitJSONMalformed lists the inputs the parser must refuse.
// This data decides which vocabulary goes to an origin engine, so "parse
// something plausible" is worse than "fail and keep yesterday's table".
func TestParseUpstreamTraitJSONMalformed(t *testing.T) {
	cases := []struct{ name, doc string }{
		{"nothing", ""},
		{"whitespace", " \n\t"},
		{"truncated", `{"google": {"data_type": "traits_v1",`},
		{"array", `[]`},
		{"null", `null`},
		{"string", `"google"`},
		{"number", `7`},
		{"trailing data", `{"google": {"data_type": "traits_v1"}}{"ying": {}}`},
		{"engine is a string", `{"google": "lang_de"}`},
		{"engine is null", `{"google": null}`},
		{"engine is an array", `{"google": []}`},
		{"language value is a number", `{"google": {"data_type": "traits_v1", "languages": {"de": 1}}}`},
		{"languages is a list", `{"google": {"data_type": "traits_v1", "languages": []}}`},
		{"missing data_type", `{"google": {"languages": {"de": "lang_de"}}}`},
		{"future data_type", `{"google": {"data_type": "traits_v2", "languages": {"de": "lang_de"}}}`},
		{"empty engine name", `{" ": {"data_type": "traits_v1", "languages": {"de": "lang_de"}}}`},
	}
	for _, c := range cases {
		tables, err := ParseUpstreamTraitJSON([]byte(c.doc))
		if err == nil {
			t.Errorf("%s: parsed %v, want an error", c.name, tables)
			continue
		}
		if tables != nil {
			t.Errorf("%s: returned %v together with an error, want nothing", c.name, tables)
		}
	}
}

// TestParseUpstreamTraitJSONEmptyDocument: "{}" is valid JSON, so it is not an
// error here; deciding that an empty refresh is not worth installing is the
// scheduler's job.
func TestParseUpstreamTraitJSONEmptyDocument(t *testing.T) {
	tables, err := ParseUpstreamTraitJSON([]byte("{}"))
	if err != nil {
		t.Fatalf("ParseUpstreamTraitJSON({}) = %v", err)
	}
	if len(tables) != 0 {
		t.Fatalf("ParseUpstreamTraitJSON({}) = %v, want an empty map", tables)
	}

	// A minimal entry without regions, without custom and with empty maps is
	// accepted; upstream writes exactly these keys.
	tables, err = ParseUpstreamTraitJSON([]byte(`{"Example": {"all_locale": "", "custom": {}, "data_type": "traits_v1", "languages": {}, "regions": {"de-DE": "de_DE"}}}`))
	if err != nil {
		t.Fatalf("ParseUpstreamTraitJSON(minimal) = %v", err)
	}
	if got := tables["example"].Regions["de-DE"]; got != "de_DE" {
		t.Fatalf("regions[de-DE] = %q, want de_DE", got)
	}
	if tables["example"].Languages != nil {
		t.Fatalf("languages = %v, want nil for an empty object", tables["example"].Languages)
	}
}
