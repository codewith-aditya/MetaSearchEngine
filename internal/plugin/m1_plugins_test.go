package plugin

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
)

// Tests for the two ports in this batch — SearXNG's "ahmia_filter" result filter
// (port_ahmia.go) and the missing families of the "unit_converter" parity work
// (port_units_extra.go) — plus the two self_info questions that this instance
// cannot answer honestly.
//
// Every helper is m1-prefixed and every test is TestM1-prefixed so this file
// cannot collide with the other port files being written in the same package:
//
//	go test ./internal/plugin -run 'TestM1' -count=1

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

// m1RunPlugin runs one plugin the way the pipeline does, minus the timeout.
func m1RunPlugin(t *testing.T, p Plugin, text string) *Answer {
	t.Helper()
	answer, err := p.Answer(context.Background(), Query{Text: text, Now: time.Now()})
	if err != nil {
		t.Fatalf("%s returned an error for %q: %v", p.Name(), text, err)
	}
	return answer
}

// m1AnswerText extracts the single answer a plugin produced.
func m1AnswerText(t *testing.T, answer *Answer) string {
	t.Helper()
	if answer == nil {
		t.Fatal("expected an answer, got nil")
	}
	if len(answer.Answers) != 1 {
		t.Fatalf("expected exactly one answer, got %d", len(answer.Answers))
	}
	return answer.Answers[0].Answer
}

// m1NumberPattern pulls the converted value out of "1 atm = 101,325 Pa".
var m1NumberPattern = regexp.MustCompile(`=\s*([-+]?[0-9][0-9.,]*(?:[eE][-+]?[0-9]+)?)\s+\S+$`)

// m1Converted converts through the units plugin and returns the numeric result
// together with the rendered answer.
func m1Converted(t *testing.T, u *units, query string) (float64, string) {
	t.Helper()
	answer := m1AnswerText(t, m1RunPlugin(t, u, query))
	match := m1NumberPattern.FindStringSubmatch(answer)
	if match == nil {
		t.Fatalf("units(%q) = %q: no converted value found", query, answer)
	}
	value, err := strconv.ParseFloat(strings.ReplaceAll(match[1], ",", ""), 64)
	if err != nil {
		t.Fatalf("units(%q) = %q: %v", query, answer, err)
	}
	return value, answer
}

// m1Close fails when got and want differ by more than tol relative.
func m1Close(t *testing.T, got, want, tol float64, label string) {
	t.Helper()
	if math.Abs(got-want) > tol*math.Max(math.Abs(want), 1) {
		t.Fatalf("%s = %v, want %v (±%g)", label, got, want, tol)
	}
}

// ---------------------------------------------------------------------------
// ahmia_filter: matching
// ---------------------------------------------------------------------------

func TestM1AhmiaFilterDropsBlockedHosts(t *testing.T) {
	// Both halves of the blocklist are exercised: one readable hostname and one
	// digest in upstream's own format. Junk in either list must be ignored, not
	// fatal.
	f := newAhmiaFilterWith(ahmiaRules{
		Block:       []string{"blocked.onion", "http://Pasted.Example.onion/some/path", "not a host", ""},
		BlockHashes: []string{ahmiaDigest("listed.onion"), "NOT-A-DIGEST", ""},
		Allow:       []string{"keep.blocked.onion"},
	})

	tests := []struct {
		name string
		url  string
		keep bool
	}{
		{"blocked host", "http://blocked.onion/", false},
		{"blocked host with path and query", "https://blocked.onion:8443/x?q=1", false},
		{"subdomain", "http://sub.blocked.onion/page", false},
		{"nested subdomain", "http://a.b.blocked.onion/", false},
		{"uppercase host", "HTTP://BLOCKED.ONION/Path", false},
		{"trailing dot", "http://Blocked.Onion./", false},
		{"host pasted into the rules", "http://pasted.example.onion/", false},
		{"digest entry", "http://listed.onion/", false},
		{"digest entry, subdomain", "http://www.listed.onion/", false},

		{"unrelated clearnet host", "https://example.com/page", true},
		{"unrelated onion host", "http://somethingelse.onion/", true},
		{"blocked host as a label prefix", "http://blocked.onion.evil.example/", true},
		{"bare tld", "http://onion/", true},
		{"allowlisted host beats the blocklist", "http://keep.blocked.onion/", true},
		{"scheme-less url", "blocked.onion/path", true},
		{"empty url", "", true},
		{"relative url", "/search?q=blocked.onion", true},
		{"invalid url", "http://[::1", true},
		{"url without a scheme separator", "://blocked.onion", true},
		{"space in url", "http://blocked .onion/", true},
		{"ip address", "https://127.0.0.1/", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := &models.Result{URL: tc.url}
			if keep := f.Filter(res); keep != tc.keep {
				t.Fatalf("Filter(%q) = %v, want %v", tc.url, keep, tc.keep)
			}
		})
	}
}

func TestM1AhmiaFilterNilSafety(t *testing.T) {
	var nilFilter *ahmiaFilter
	if keep := nilFilter.Filter(&models.Result{URL: "http://blocked.onion/"}); !keep {
		t.Fatal("a nil filter must keep results")
	}
	f := newAhmiaFilterWith(ahmiaRules{Block: []string{"blocked.onion"}})
	if keep := f.Filter(nil); !keep {
		t.Fatal("a nil result must be kept")
	}
}

// TestM1AhmiaFilterConcurrent backs the "safe for concurrent use" claim: the
// filter is read-only after construction, and the race detector agrees when this
// runs under -race.
func TestM1AhmiaFilterConcurrent(t *testing.T) {
	f := newAhmiaFilterWith(ahmiaRules{
		Block:       []string{"blocked.onion"},
		BlockHashes: []string{ahmiaDigest("listed.onion")},
		Allow:       []string{"keep.blocked.onion"},
	})

	urls := map[string]bool{
		"http://sub.blocked.onion/":  false,
		"http://listed.onion/":       false,
		"http://keep.blocked.onion/": true,
		"https://example.com/":       true,
	}

	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				for rawURL, want := range urls {
					if got := f.Filter(&models.Result{URL: rawURL}); got != want {
						t.Errorf("Filter(%q) = %v, want %v", rawURL, got, want)
						return
					}
				}
			}
		}()
	}
	wg.Wait()
}

// TestM1AhmiaShippedBlocklist pins the vendored seed: it must stay well formed
// (a typo would silently stop a digest from ever matching) and sorted, so a
// refresh can be diffed against upstream's file line by line.
func TestM1AhmiaShippedBlocklist(t *testing.T) {
	hashes := ahmiaSeedHashes()
	if len(hashes) == 0 {
		t.Fatal("the shipped blocklist is empty")
	}
	seen := make(map[string]struct{}, len(hashes))
	for i, digest := range hashes {
		if !ahmiaIsDigest(digest) {
			t.Fatalf("entry %d (%q) is not a 32-character lowercase hex digest", i, digest)
		}
		if _, dup := seen[digest]; dup {
			t.Fatalf("entry %d (%q) is a duplicate", i, digest)
		}
		seen[digest] = struct{}{}
		if i > 0 && hashes[i-1] >= digest {
			t.Fatalf("entry %d (%q) breaks the sort order after %q", i, digest, hashes[i-1])
		}
	}

	// The shipped filter must actually carry them, and the allowlist with them.
	f := newAhmiaFilter()
	if len(f.blockedHash) != len(hashes) {
		t.Fatalf("filter carries %d digests, table has %d", len(f.blockedHash), len(hashes))
	}
	if len(f.blockedHosts) != 0 {
		t.Fatalf("filter carries %d readable hosts, want none", len(f.blockedHosts))
	}
	if len(f.allowedHosts) != len(ahmiaExclusions()) {
		t.Fatalf("filter carries %d allowlisted hosts, want %d", len(f.allowedHosts), len(ahmiaExclusions()))
	}

	// Digests are computed on the normalised host, so the property that makes a
	// digest match is the normalisation itself: case, a trailing dot, a port and
	// a pasted path all fold to the same hostname.
	for _, raw := range []string{
		"http://Example.Onion/",
		"HTTP://example.onion.:8080/x?q=1",
		"example.onion",
		"https://user@example.onion/",
	} {
		host, ok := ahmiaNormaliseHost(raw)
		if !ok || host != "example.onion" {
			t.Fatalf("ahmiaNormaliseHost(%q) = %q, %v; want example.onion", raw, host, ok)
		}
	}
	if _, ok := ahmiaNormaliseHost("bad host.onion"); ok {
		t.Fatal("ahmiaNormaliseHost accepted a hostname with a space")
	}
}

// TestM1AhmiaAllowlistWinsOverBlocklist is the regression test for the one
// thing the upstream data gets wrong here: Ahmia's own file contains the
// digests of DuckDuckGo's and Proton Mail's onion services (verified 2026-12-27),
// so loading the real list must not hide them.
func TestM1AhmiaAllowlistWinsOverBlocklist(t *testing.T) {
	var duckduckgo string
	for _, host := range ahmiaExclusions() {
		if strings.HasPrefix(host, "duckduckgo") {
			duckduckgo = host
		}
	}
	if duckduckgo == "" {
		t.Fatal("ahmiaExclusions lost DuckDuckGo's onion service")
	}

	// Both lists name the same host — the state that a full upstream import
	// produces.
	rules := ahmiaRules{
		Block:       []string{duckduckgo},
		BlockHashes: []string{ahmiaDigest(duckduckgo)},
		Allow:       ahmiaExclusions(),
	}
	f := newAhmiaFilterWith(rules)

	for _, rawURL := range []string{
		"https://" + duckduckgo + "/",
		"https://www." + duckduckgo + "/?q=golang",
		"https://" + strings.ToUpper(duckduckgo) + "/",
	} {
		if keep := f.Filter(&models.Result{URL: rawURL}); !keep {
			t.Fatalf("Filter(%q) dropped an allowlisted service", rawURL)
		}
	}

	// The allowlist must not become a blanket pass for everything.
	if keep := f.Filter(&models.Result{URL: "https://another-blocked.onion/"}); !keep {
		t.Fatal("an unlisted onion host must be kept when it is not blocked")
	}
}

// ---------------------------------------------------------------------------
// ahmia_filter: wiring
// ---------------------------------------------------------------------------

func TestM1AhmiaFilterRegistration(t *testing.T) {
	// A nil config (tests, tools) keeps the plugin available.
	available := map[string]Plugin{}
	registerAhmiaPlugin(available, nil)
	registered, ok := available["ahmia_filter"]
	if !ok {
		t.Fatal("registerAhmiaPlugin did not add ahmia_filter for a nil config")
	}
	if got := registered.Name(); got != "ahmia_filter" {
		t.Fatalf("registered under the wrong name: %q", got)
	}
	// It is a filter, not an answer source: every query declines.
	if answer, err := registered.Answer(context.Background(), Query{Text: "anything at all"}); answer != nil || err != nil {
		t.Fatalf("Answer() = %+v, %v; want nil, nil", answer, err)
	}

	// Upstream disables the plugin unless the instance goes through Tor, and so
	// does this port.
	cfg := config.Default()
	cfg.Outgoing.UsingTorProxy = false
	off := map[string]Plugin{}
	registerAhmiaPlugin(off, cfg)
	if _, ok := off["ahmia_filter"]; ok {
		t.Fatal("ahmia_filter must not register without outgoing.using_tor_proxy")
	}

	cfg.Outgoing.UsingTorProxy = true
	on := map[string]Plugin{}
	registerAhmiaPlugin(on, cfg)
	if _, ok := on["ahmia_filter"]; !ok {
		t.Fatal("ahmia_filter must register when outgoing.using_tor_proxy is set")
	}
}

// TestM1AhmiaExportedPredicate covers the adapter internal/plugins would call.
func TestM1AhmiaExportedPredicate(t *testing.T) {
	keep := NewAhmiaResultFilter()
	if keep == nil {
		t.Fatal("NewAhmiaResultFilter returned nil")
	}
	if !keep(&models.Result{URL: "https://example.com/"}) {
		t.Fatal("the predicate dropped an ordinary clearnet result")
	}
	if !keep(nil) {
		t.Fatal("the predicate dropped a nil result")
	}
}

// TestM1AhmiaFilterResults covers the slice helper the search pipeline calls: it
// must drop only blocked results, keep order, and never hand back stale entries.
func TestM1AhmiaFilterResults(t *testing.T) {
	f := newAhmiaFilterWith(ahmiaRules{Block: []string{"blocked.onion"}})

	results := []models.Result{
		{URL: "https://example.com/1", Title: "keep-1"},
		{URL: "http://blocked.onion/", Title: "drop-1"},
		{URL: "https://example.com/2", Title: "keep-2"},
		{URL: "http://sub.blocked.onion/x", Title: "drop-2"},
		{URL: "https://example.com/3", Title: "keep-3"},
	}

	kept := f.FilterResults(results)
	if len(kept) != 3 {
		t.Fatalf("FilterResults kept %d results, want 3: %+v", len(kept), kept)
	}
	for i, want := range []string{"keep-1", "keep-2", "keep-3"} {
		if kept[i].Title != want {
			t.Fatalf("kept[%d] = %q, want %q", i, kept[i].Title, want)
		}
	}

	// Nothing blocked: the same slice comes back, untouched.
	plain := []models.Result{{URL: "https://example.com/"}}
	if got := f.FilterResults(plain); len(got) != 1 || got[0].URL != "https://example.com/" {
		t.Fatalf("FilterResults(%v) = %v", plain, got)
	}

	// Empty and nil inputs must not panic.
	if got := f.FilterResults(nil); len(got) != 0 {
		t.Fatalf("FilterResults(nil) = %v", got)
	}

	// The package-level helper applies the built-in blocklist, which names no
	// host this test knows, so a clearnet result must always survive it.
	if got := FilterAhmiaResults([]models.Result{{URL: "https://example.com/"}}); len(got) != 1 {
		t.Fatalf("FilterAhmiaResults dropped a clearnet result: %v", got)
	}
}

// ---------------------------------------------------------------------------
// unit_converter parity: energy and power
// ---------------------------------------------------------------------------

func TestM1UnitsEnergy(t *testing.T) {
	u := &units{}

	// The three numbers the brief names, as exact rendered strings.
	exact := map[string]string{
		"1 kwh to j":  "1 kWh = 3,600,000 J",
		"1 kcal to j": "1 kcal = 4,184 J",
		"1 kj to j":   "1 kJ = 1,000 J",
		"1 wh to j":   "1 Wh = 3,600 J",
		"2 cal to j":  "2 cal = 8.368 J",
		"1 j to kwh":  "1 J = 2.777777778e-07 kWh",
		// eV → J is the one conversion this table cannot show: formatNumber
		// (calculator.go) clamps |v| < 1e-12 to 0, so 1.6e-19 prints as "0 J".
		// The reverse direction carries the value, and the forward direction is
		// covered numerically below.
		"1 j to ev":     "1 J = 6.241509074e+18 eV",
		"1 kwh to kcal": "1 kWh = 860.4206501 kcal",
	}
	for query, want := range exact {
		t.Run(query, func(t *testing.T) {
			if got := m1AnswerText(t, m1RunPlugin(t, u, query)); got != want {
				t.Fatalf("units(%q) = %q, want %q", query, got, want)
			}
		})
	}
}

// TestM1UnitsElectronVoltRenderingLimit pins a known wart instead of hiding it:
// the conversion runs, the answer formatter does not survive the scale.
// formatNumber in calculator.go clamps |v| < 1e-12 to zero, so "1 eV to J"
// renders as "0 J" even though the value is 1.602176634e-19. The table is right;
// the renderer is the limitation, and calculator.go is not this port's file.
func TestM1UnitsElectronVoltRenderingLimit(t *testing.T) {
	u := &units{}

	if got := m1AnswerText(t, m1RunPlugin(t, u, "1 ev to j")); got != "1 eV = 0 J" {
		t.Fatalf("units(\"1 ev to j\") = %q: the clamp this test documents changed", got)
	}
	// The table's eV factor is right: the same constant survives a conversion
	// whose magnitude the renderer can show.
	if got := m1AnswerText(t, m1RunPlugin(t, u, "1 kwh to ev")); got != "1 kWh = 2.246943267e+25 eV" {
		t.Fatalf("units(\"1 kwh to ev\") = %q", got)
	}
}

func TestM1UnitsPower(t *testing.T) {
	u := &units{}

	if got := m1AnswerText(t, m1RunPlugin(t, u, "1 kw to w")); got != "1 kW = 1,000 W" {
		t.Fatalf("units(\"1 kw to w\") = %q", got)
	}

	// Horsepower is mechanical: 550 ft·lbf/s = 745.6998715822702 W.
	value, answer := m1Converted(t, u, "1 hp to w")
	m1Close(t, value, 745.6998715822702, 1e-9, "1 hp in W")
	if !strings.HasSuffix(answer, " W") {
		t.Fatalf("1 hp answer = %q, want it to end in W", answer)
	}

	value, _ = m1Converted(t, u, "100 kw to hp")
	m1Close(t, value, 100e3/745.6998715822702, 1e-9, "100 kW in hp")

	// Power is not energy: one kWh of energy is not a watt.
	if answer := m1RunPlugin(t, u, "1 kwh to w"); answer != nil {
		t.Fatalf("units(\"1 kwh to w\") should decline, got %v", answer.Answers)
	}
}

// ---------------------------------------------------------------------------
// unit_converter parity: pressure
// ---------------------------------------------------------------------------

func TestM1UnitsPressure(t *testing.T) {
	u := &units{}

	// 1 atm = 101,325 Pa by definition.
	if got := m1AnswerText(t, m1RunPlugin(t, u, "1 atm to pa")); got != "1 atm = 101,325 Pa" {
		t.Fatalf("units(\"1 atm to pa\") = %q", got)
	}
	if got := m1AnswerText(t, m1RunPlugin(t, u, "1 bar to pa")); got != "1 bar = 100,000 Pa" {
		t.Fatalf("units(\"1 bar to pa\") = %q", got)
	}
	if got := m1AnswerText(t, m1RunPlugin(t, u, "1 kpa to pa")); got != "1 kPa = 1,000 Pa" {
		t.Fatalf("units(\"1 kpa to pa\") = %q", got)
	}

	value, _ := m1Converted(t, u, "1 atm to bar")
	m1Close(t, value, 1.01325, 1e-12, "1 atm in bar")

	value, _ = m1Converted(t, u, "1 psi to pa")
	m1Close(t, value, 6894.757293168361, 1e-9, "1 psi in Pa")

	value, _ = m1Converted(t, u, "1 mmHg to pa")
	m1Close(t, value, 133.322387415, 1e-9, "1 mmHg in Pa")

	// The torr and the conventional millimetre of mercury are different units;
	// they must not collapse into one another.
	value, _ = m1Converted(t, u, "1 torr to pa")
	m1Close(t, value, 101325.0/760, 1e-9, "1 torr in Pa")
	if answer := m1RunPlugin(t, u, "1 bar to km"); answer != nil {
		t.Fatalf("units(\"1 bar to km\") should decline, got %v", answer.Answers)
	}
}

// ---------------------------------------------------------------------------
// unit_converter parity: frequency
// ---------------------------------------------------------------------------

func TestM1UnitsFrequency(t *testing.T) {
	u := &units{}

	exact := map[string]string{
		"1 khz to hz":  "1 kHz = 1,000 Hz",
		"1 mhz to khz": "1 MHz = 1,000 kHz",
		"1 ghz to mhz": "1 GHz = 1,000 MHz",
		"1 hz to ghz":  "1 Hz = 1e-09 GHz",
	}
	for query, want := range exact {
		t.Run(query, func(t *testing.T) {
			if got := m1AnswerText(t, m1RunPlugin(t, u, query)); got != want {
				t.Fatalf("units(%q) = %q, want %q", query, got, want)
			}
		})
	}

	value, _ := m1Converted(t, u, "2.4 ghz to hz")
	m1Close(t, value, 2.4e9, 1e-12, "2.4 GHz in Hz")
}

// ---------------------------------------------------------------------------
// unit_converter parity: fuel economy is not linear
// ---------------------------------------------------------------------------

// TestM1UnitsFuelEconomyIsInverse is the point of this family: mpg and
// L/100 km are inverse, so 30 mpg is ~7.84 L/100 km and 60 mpg is ~3.92, not
// 15. The base is L/100 km.
func TestM1UnitsFuelEconomyIsInverse(t *testing.T) {
	u := &units{}

	value, answer := m1Converted(t, u, "30 mpg to l/100km")
	m1Close(t, value, 7.840486111111111, 1e-9, "30 mpg in L/100km")
	if !strings.HasSuffix(answer, " L/100km") {
		t.Fatalf("30 mpg answer = %q, want it to end in L/100km", answer)
	}

	// Doubling mpg halves the L/100 km — the signature of an inverse relation.
	doubled, _ := m1Converted(t, u, "60 mpg to l/100km")
	m1Close(t, doubled, value/2, 1e-9, "60 mpg in L/100km")

	// 1 mpg is the whole constant, in the other direction.
	one, _ := m1Converted(t, u, "1 mpg to l/100km")
	m1Close(t, one, 235.21458333333331, 1e-9, "1 mpg in L/100km")

	// The back direction, and a round trip.
	back, _ := m1Converted(t, u, "7.840486111 l/100km to mpg")
	m1Close(t, back, 30, 1e-6, "7.840486111 L/100km in mpg")

	roundTrip, _ := m1Converted(t, u, "235.21458333333331 l/100km to mpg")
	m1Close(t, roundTrip, 1, 1e-9, "the constant in L/100km in mpg")

	// Zero and negative values have no meaning on either side; the NaN guards
	// make the plugin decline instead of printing +Inf.
	for _, query := range []string{
		"0 mpg to l/100km",
		"-30 mpg to l/100km",
		"0 l/100km to mpg",
		"-1 l/100km to mpg",
	} {
		t.Run(query, func(t *testing.T) {
			if answer := m1RunPlugin(t, u, query); answer != nil {
				t.Fatalf("units(%q) should decline, got %v", query, answer.Answers)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// unit_converter parity: aliases, declines, and the families already there
// ---------------------------------------------------------------------------

func TestM1UnitsExtraAliases(t *testing.T) {
	u := &units{}

	exact := map[string]string{
		"1 kilowatt to watts":       "1 kW = 1,000 W",
		"1 horsepower to watts":     "1 hp = 745.6998716 W",
		"2 joules to kilojoules":    "2 J = 0.002 kJ",
		"1 kilocalorie to joules":   "1 kcal = 4,184 J",
		"2 joules to electronvolts": "2 J = 1.248301815e+19 eV",
		"1 kilohertz to hertz":      "1 kHz = 1,000 Hz",
		"2 gigahertz to megahertz":  "2 GHz = 2,000 MHz",
		"1 kilopascals to pascals":  "1 kPa = 1,000 Pa",
		"2 atmospheres to pascal":   "2 atm = 202,650 Pa",
		"1 kilowatthour to kcal":    "1 kWh = 860.4206501 kcal",
	}
	for query, want := range exact {
		t.Run(query, func(t *testing.T) {
			if got := m1AnswerText(t, m1RunPlugin(t, u, query)); got != want {
				t.Fatalf("units(%q) = %q, want %q", query, got, want)
			}
		})
	}

	value, _ := m1Converted(t, u, "2 milespergallon to l/100km")
	m1Close(t, value, 235.21458333333331/2, 1e-9, "2 milespergallon in L/100km")
}

func TestM1UnitsExtraDeclines(t *testing.T) {
	u := &units{}

	queries := []string{
		"10 j to w",               // energy vs power
		"1 kwh to psi",            // energy vs pressure
		"1 mpg to j",              // fuel economy vs energy
		"1 hz to j",               // frequency vs energy
		"1 bar to kg",             // pressure vs mass
		"10 furlongs to j",        // unknown source unit
		"1 j to furlong",          // unknown target unit
		"1 kwh to",                // no target
		"kwh to j",                // no number
		"1 kiloton to kwh",        // unknown alias
		"1 megaelectronvolt to j", // "mev" is not registered
	}
	for _, query := range queries {
		t.Run(query, func(t *testing.T) {
			if answer := m1RunPlugin(t, u, query); answer != nil {
				t.Fatalf("units(%q) should decline, got %v", query, answer.Answers)
			}
		})
	}
}

// TestM1UnitsExistingFamiliesUnaffected guards the one real risk of extending a
// shared table: an alias that silently overwrites a key units.go already wrote.
// "k" is kelvin and "h" is an hour, so a careless "kWh"/"hp" registration must
// not change what they mean.
func TestM1UnitsExistingFamiliesUnaffected(t *testing.T) {
	u := &units{}

	exact := map[string]string{
		"1 h to min":     "1 h = 60 min",
		"0 c to k":       "0 °C = 273.15 K",
		"1 k to c":       "1 K = -272.15 °C",
		"1 t to kg":      "1 t = 1,000 kg",
		"1 in to cm":     "1 in = 2.54 cm",
		"1 gb to mb":     "1 GB = 1,000 MB",
		"60 mph to km/h": "60 mph = 96.56064 km/h",
		"10 km to miles": "10 km = 6.213711922 mi",
	}
	for query, want := range exact {
		t.Run(query, func(t *testing.T) {
			if got := m1AnswerText(t, m1RunPlugin(t, u, query)); got != want {
				t.Fatalf("units(%q) = %q, want %q", query, got, want)
			}
		})
	}

	// Every dimension still refuses a foreign unit after the additions.
	for _, query := range []string{"1 hz to min", "1 pa to w", "1 kwh to kb", "1 mpg to km"} {
		t.Run(query, func(t *testing.T) {
			if answer := m1RunPlugin(t, u, query); answer != nil {
				t.Fatalf("units(%q) should decline, got %v", query, answer.Answers)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// self_info: the two questions this instance cannot answer
//
// SearXNG's self_info plugin knows "what is my IP" and "my user agent". Two
// neighbouring questions are tempting to add and cannot be answered honestly
// here, so they decline (return nil) and stay out of the phrase tables:
//
//   - "what is my referer": nothing in this codebase carries a Referer header
//     into a plugin. plugin.Query has Text, Language, ClientIP, UserAgent and
//     Now — no Referer — and internal/web does not forward one. Repeating a
//     guessed value would be inventing data, and a Referer is the header a
//     privacy front end is expected to drop, not to echo back.
//   - "am i using tor": answering that needs the Tor exit list, which lives in
//     the separate tor_check plugin (an hourly download of
//     check.torproject.org/torbulkexitlist, cached). self_info has no HTTP
//     client and no cached list, so any answer it produced would be fiction.
//     tor_check answers only when the address really is an exit node and stays
//     silent otherwise — it never claims "you are not using Tor" — so a second,
//     text-triggered path here would be a strictly worse version of it.
//
// The tests below pin the decline down so a later "helpful" addition to
// selfinfo.go cannot quietly start guessing.
// ---------------------------------------------------------------------------

func TestM1SelfInfoDeclinesUnverifiableQuestions(t *testing.T) {
	info := &selfInfo{}

	queries := []string{
		"what is my referer",
		"what is my referrer",
		"what's my referer",
		"my referer",
		"my referrer",
		"which page did i come from",
		"am i using tor",
		"am i using tor?",
		"am i on tor",
		"am i behind tor",
		"check if i am using tor",
	}

	// The visitor hands over everything self_info is allowed to know; even then
	// these questions have no answer.
	q := Query{
		ClientIP:  "203.0.113.7",
		UserAgent: "Mozilla/5.0 (X11; Linux x86_64) Firefox/128.0",
		Now:       time.Now(),
	}

	for _, text := range queries {
		t.Run(text, func(t *testing.T) {
			q.Text = text
			answer, err := info.Answer(context.Background(), q)
			if err != nil {
				t.Fatalf("self_info returned an error for %q: %v", text, err)
			}
			if answer != nil {
				t.Fatalf("self_info(%q) should decline, got %v", text, answer.Answers)
			}
		})
	}
}

// TestM1SelfInfoStillAnswersItsOwnFacts is the positive control: the decline
// above must not have been bought by disabling the plugin.
func TestM1SelfInfoStillAnswersItsOwnFacts(t *testing.T) {
	info := &selfInfo{}
	ctx := context.Background()

	ipAnswer, err := info.Answer(ctx, Query{Text: "what is my ip", ClientIP: "203.0.113.7", Now: time.Now()})
	if err != nil || ipAnswer == nil {
		t.Fatalf("self_info(\"what is my ip\") = %+v, %v; want an answer", ipAnswer, err)
	}
	if !strings.Contains(m1AnswerText(t, ipAnswer), "203.0.113.7") {
		t.Fatalf("ip answer = %q, want the address the instance saw", m1AnswerText(t, ipAnswer))
	}

	uaAnswer, err := info.Answer(ctx, Query{Text: "my user agent", UserAgent: "curl/8.5.0", Now: time.Now()})
	if err != nil || uaAnswer == nil {
		t.Fatalf("self_info(\"my user agent\") = %+v, %v; want an answer", uaAnswer, err)
	}
	if !strings.Contains(m1AnswerText(t, uaAnswer), "curl/8.5.0") {
		t.Fatalf("ua answer = %q, want the received User-Agent", m1AnswerText(t, uaAnswer))
	}
}
