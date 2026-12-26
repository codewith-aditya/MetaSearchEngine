package web

// Prometheus metrics.
//
// /metrics serves the Prometheus text exposition format, version 0.0.4. There
// is no client library in this project, so this file is the whole
// implementation and the rules that actually matter are enforced here:
//
//   - "# HELP" and "# TYPE" precede the samples of a family, one sample per
//     line, families in alphabetical order, samples inside a family sorted
//     (engine name, then reason). Two scrapes of an idle instance therefore
//     differ only in the values that legitimately move.
//   - Label values escape backslash, double quote and newline; any other
//     control character becomes a space so a value can never break the
//     line-oriented reader.
//   - A configured engine that has not run yet still gets a zero sample, so a
//     cold start produces a complete, valid document instead of an empty one.
//   - Counters are never NaN, never infinite and never negative: a NaN or a
//     counter that walks backwards breaks every rate() downstream and is
//     miserable to debug from a dashboard.
//   - The handler streams to the ResponseWriter and reuses a single line
//     buffer, so it never builds the whole document in memory.

import (
	"io"
	"math"
	"net/http"
	"runtime"
	"sort"
	"strconv"
	"time"
	"unicode/utf8"

	"metasucherengine/internal/limiter"
	"metasucherengine/internal/search"
	"metasucherengine/internal/version"
)

// metricsContentType is the exposition format this handler speaks: the text
// format, version 0.0.4, explicitly UTF-8 so a label value with a non-ASCII
// engine name is not decoded as Latin-1 by a scrapers' default.
const metricsContentType = "text/plain; version=0.0.4; charset=utf-8"

// handleMetrics writes every runtime counter this instance keeps.
//
// A disabled instance answers 404 rather than an empty document: an empty 200
// would make a dashboard silently flat instead of telling the operator that
// general.enable_metrics is off.
func (srv *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if srv == nil || srv.cfg == nil || !srv.cfg.General.EnableMetrics {
		http.Error(w, "metrics are disabled on this instance", http.StatusNotFound)
		return
	}

	// Collect first, write second: the header goes out before the body, so a
	// data source that panicked would already have produced a 200. Every
	// accessor below is nil-safe, which is what makes a partially configured
	// Server still produce a valid document.
	var snap search.Snapshot
	var suspended map[string]time.Duration
	if searcher := srv.searcher; searcher != nil {
		if stats := searcher.Stats(); stats != nil {
			snap = stats.Snapshot()
		}
		suspended = searcher.Suspended().Suspended()
	}
	engines, configured := promEngines(srv, snap, suspended)
	// Snapshot is nil-safe; naming the type documents that a disabled limiter
	// reports zeros rather than being special-cased further down.
	var limitStats limiter.Stats
	if srv.limiter != nil {
		limitStats = srv.limiter.Snapshot()
	}
	suggestStats := srv.suggest.Stats() // nil service: zero counters

	// Uptime prefers the server's own start time and falls back to the counter
	// set, which is only different for a hand-built Server in a unit test.
	uptime := float64(snap.UptimeSeconds)
	if !srv.started.IsZero() {
		uptime = max(time.Since(srv.started).Seconds(), 0)
	}

	w.Header().Set("Content-Type", metricsContentType)
	w.WriteHeader(http.StatusOK)

	p := &promWriter{w: w}

	// --- metasucherengine_build_info ------------------------------------------------
	p.help("metasucherengine_build_info", "gauge", "Build identity of the running binary.")
	p.gaugeInt("metasucherengine_build_info", []promLabel{
		{name: "go", value: runtime.Version()},
		{name: "version", value: version.Version},
	}, 1)

	// --- metasucherengine_engine_error_reasons_total --------------------------------
	p.help("metasucherengine_engine_error_reasons_total", "counter",
		"Per-engine failures by the reason reported to the UI.")
	for _, name := range engines {
		stat := snap.Engines[name]
		for _, reason := range promKeys(stat.Reasons) {
			p.counterInt("metasucherengine_engine_error_reasons_total", []promLabel{
				{name: "engine", value: name},
				{name: "reason", value: reason},
			}, stat.Reasons[reason])
		}
	}

	// --- metasucherengine_engine_errors_total ---------------------------------------
	p.help("metasucherengine_engine_errors_total", "counter", "Failed engine requests.")
	for _, name := range engines {
		p.counterInt("metasucherengine_engine_errors_total",
			[]promLabel{{name: "engine", value: name}}, snap.Engines[name].Errors)
	}

	// --- metasucherengine_engine_load_seconds_total ---------------------------------
	p.help("metasucherengine_engine_load_seconds_total", "counter",
		"Time spent in the engines' HTTP round trips, in seconds.")
	for _, name := range engines {
		p.counterFloat("metasucherengine_engine_load_seconds_total",
			[]promLabel{{name: "engine", value: name}}, snap.Engines[name].LoadSeconds)
	}

	// --- metasucherengine_engine_requests_total -------------------------------------
	p.help("metasucherengine_engine_requests_total", "counter", "Engine requests started.")
	for _, name := range engines {
		p.counterInt("metasucherengine_engine_requests_total",
			[]promLabel{{name: "engine", value: name}}, snap.Engines[name].Requests)
	}

	// --- metasucherengine_engine_results_total --------------------------------------
	p.help("metasucherengine_engine_results_total", "counter", "Results parsed per engine.")
	for _, name := range engines {
		p.counterInt("metasucherengine_engine_results_total",
			[]promLabel{{name: "engine", value: name}}, snap.Engines[name].Results)
	}

	// --- metasucherengine_engine_suspended ------------------------------------------
	p.help("metasucherengine_engine_suspended", "gauge",
		"1 while the circuit breaker holds the engine out of the rotation.")
	for _, name := range engines {
		held := snap.Engines[name].Suspended || suspended[name] > 0
		p.gaugeInt("metasucherengine_engine_suspended",
			[]promLabel{{name: "engine", value: name}}, promBoolInt(held))
	}

	// --- metasucherengine_engines_configured ----------------------------------------
	p.help("metasucherengine_engines_configured", "gauge",
		"Engines registered with the searcher.")
	p.gaugeInt("metasucherengine_engines_configured", nil, configured)

	// --- metasucherengine_limiter_* -------------------------------------------------
	p.help("metasucherengine_limiter_allowed_total", "counter", "Requests the limiter let through.")
	p.counterInt("metasucherengine_limiter_allowed_total", nil, limitStats.Allowed)

	p.help("metasucherengine_limiter_blocked_total", "counter",
		"Requests the limiter rejected, bots included.")
	p.counterInt("metasucherengine_limiter_blocked_total", nil, limitStats.Blocked)

	p.help("metasucherengine_limiter_bots_total", "counter",
		"Requests rejected by the bot heuristics.")
	p.counterInt("metasucherengine_limiter_bots_total", nil, limitStats.Bots)

	p.help("metasucherengine_limiter_clients", "gauge", "Client buckets currently held in memory.")
	p.gaugeInt("metasucherengine_limiter_clients", nil, int64(limitStats.Clients))

	p.help("metasucherengine_limiter_evicted_total", "counter",
		"Client buckets dropped to keep the limiter's memory bounded.")
	p.counterInt("metasucherengine_limiter_evicted_total", nil, limitStats.Evicted)

	// --- metasucherengine_queries_total ---------------------------------------------
	p.help("metasucherengine_queries_total", "counter", "Search queries executed since start.")
	p.counterInt("metasucherengine_queries_total", nil, snap.Queries)

	// --- metasucherengine_suggest_* -------------------------------------------------
	p.help("metasucherengine_suggest_backends", "gauge", "Autocomplete backends in use.")
	p.gaugeInt("metasucherengine_suggest_backends", nil, promSliceLen(suggestStats, "backends"))

	p.help("metasucherengine_suggest_cache_entries", "gauge", "Autocomplete cache entries held.")
	p.gaugeInt("metasucherengine_suggest_cache_entries", nil, int64(promNumber(suggestStats, "cache_size")))

	p.help("metasucherengine_suggest_cache_ttl_seconds", "gauge", "Autocomplete cache entry lifetime.")
	p.gaugeFloat("metasucherengine_suggest_cache_ttl_seconds", nil,
		promNumber(suggestStats, "cache_ttl_ms")/1000)

	p.help("metasucherengine_suggest_enabled", "gauge", "1 when at least one autocomplete backend is configured.")
	p.gaugeInt("metasucherengine_suggest_enabled", nil, promBoolInt(promFlag(suggestStats, "enabled")))

	p.help("metasucherengine_suggest_in_flight", "gauge", "Autocomplete requests collapsed onto a pending lookup.")
	p.gaugeInt("metasucherengine_suggest_in_flight", nil, int64(promNumber(suggestStats, "in_flight")))

	p.help("metasucherengine_suggest_limit", "gauge", "Maximum number of suggestions returned.")
	p.gaugeInt("metasucherengine_suggest_limit", nil, int64(promNumber(suggestStats, "limit")))

	p.help("metasucherengine_suggest_min_length", "gauge", "Shortest query that triggers suggestions.")
	p.gaugeInt("metasucherengine_suggest_min_length", nil, int64(promNumber(suggestStats, "min_length")))

	// --- metasucherengine_uptime_seconds --------------------------------------------
	p.help("metasucherengine_uptime_seconds", "gauge", "Seconds since this instance started serving.")
	p.gaugeFloat("metasucherengine_uptime_seconds", nil, uptime)
}

// ---------------------------------------------------------------------------
// data collection
// ---------------------------------------------------------------------------

// promEngines returns the engine names to expose, sorted, plus how many of them
// are configured: every configured engine (so one that has not run yet still
// gets a zero sample), plus any name that only appears in the counters or in
// the circuit breaker, which a config reload can leave behind.
func promEngines(srv *Server, snap search.Snapshot, suspended map[string]time.Duration) ([]string, int64) {
	seen := make(map[string]struct{}, len(snap.Engines)+len(suspended)+8)
	configured := int64(0)
	if srv != nil && srv.searcher != nil {
		for _, eng := range srv.searcher.Engines() {
			if eng == nil {
				continue
			}
			name := eng.Info().Name
			if name == "" {
				continue
			}
			configured++
			seen[name] = struct{}{}
		}
	}
	for name := range snap.Engines {
		seen[name] = struct{}{}
	}
	for name := range suspended {
		seen[name] = struct{}{}
	}

	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, configured
}

// promKeys returns a map's keys sorted, for a stable sample order.
func promKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// promNumber reads one numeric field out of the untyped stats map, accepting
// the int/int64/float shapes a map[string]any can hold. A missing or
// non-numeric field reads as zero, which keeps the exposition valid.
func promNumber(stats map[string]any, key string) float64 {
	switch n := stats[key].(type) {
	case int:
		return float64(n)
	case int32:
		return float64(n)
	case int64:
		return float64(n)
	case uint:
		return float64(n)
	case uint64:
		return float64(n)
	case float32:
		return float64(n)
	case float64:
		return n
	case time.Duration:
		return n.Seconds()
	}
	return 0
}

// promFlag reads one boolean out of the untyped stats map; anything else is
// false, so a renamed key cannot make the exporter claim autocomplete is on.
func promFlag(stats map[string]any, key string) bool {
	flag, ok := stats[key].(bool)
	return ok && flag
}

// promSliceLen counts the entries of a list-valued field (autocomplete
// backends), which is exported as a plain number rather than one labelled
// series per backend.
func promSliceLen(stats map[string]any, key string) int64 {
	switch list := stats[key].(type) {
	case []string:
		return int64(len(list))
	case []any:
		return int64(len(list))
	}
	return 0
}

// promBoolInt renders a boolean as the 0/1 an exposition format expects.
func promBoolInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

// ---------------------------------------------------------------------------
// exposition writer
// ---------------------------------------------------------------------------

// promLabel is one label pair. Labels are written in the order given; each
// family fixes that order, which is what keeps the output stable.
type promLabel struct {
	name  string
	value string
}

// promWriter streams the exposition format one line at a time. buf holds the
// line under construction and is reused for every sample, so the handler
// allocates in the order of the longest single line, never of the document.
type promWriter struct {
	w   io.Writer
	buf []byte
}

// help writes the "# HELP" and "# TYPE" lines that must precede a family.
func (p *promWriter) help(name, kind, text string) {
	p.buf = p.buf[:0]
	p.buf = append(p.buf, "# HELP "...)
	p.buf = append(p.buf, name...)
	p.buf = append(p.buf, ' ')
	p.buf = appendPromHelp(p.buf, text)
	p.buf = append(p.buf, "\n# TYPE "...)
	p.buf = append(p.buf, name...)
	p.buf = append(p.buf, ' ')
	p.buf = append(p.buf, kind...)
	p.buf = append(p.buf, '\n')
	p.write()
}

// gaugeInt writes one integer gauge sample.
func (p *promWriter) gaugeInt(name string, labels []promLabel, value int64) {
	p.begin(name, labels)
	p.buf = strconv.AppendInt(p.buf, value, 10)
	p.end()
}

// gaugeFloat writes one float gauge sample.
func (p *promWriter) gaugeFloat(name string, labels []promLabel, value float64) {
	p.begin(name, labels)
	p.buf = appendPromFloat(p.buf, value)
	p.end()
}

// counterInt writes one integer counter sample. A negative value is clamped to
// zero because a counter that walks backwards breaks rate() silently.
func (p *promWriter) counterInt(name string, labels []promLabel, value int64) {
	p.begin(name, labels)
	p.buf = strconv.AppendInt(p.buf, max(value, 0), 10)
	p.end()
}

// counterFloat writes one float counter sample, clamped the same way and with
// NaN mapped to zero: a NaN counter poisons every aggregation downstream.
func (p *promWriter) counterFloat(name string, labels []promLabel, value float64) {
	p.begin(name, labels)
	if math.IsNaN(value) || value < 0 {
		value = 0
	}
	p.buf = appendPromFloat(p.buf, value)
	p.end()
}

// begin starts a sample line: the metric name, the optional label set, one
// separating space.
func (p *promWriter) begin(name string, labels []promLabel) {
	p.buf = p.buf[:0]
	p.buf = append(p.buf, name...)
	if len(labels) > 0 {
		p.buf = append(p.buf, '{')
		for i, label := range labels {
			if i > 0 {
				p.buf = append(p.buf, ',')
			}
			p.buf = append(p.buf, label.name...)
			p.buf = append(p.buf, '=', '"')
			p.buf = appendPromLabel(p.buf, label.value)
			p.buf = append(p.buf, '"')
		}
		p.buf = append(p.buf, '}')
	}
	p.buf = append(p.buf, ' ')
}

// end terminates the line and hands it to the ResponseWriter.
func (p *promWriter) end() {
	p.buf = append(p.buf, '\n')
	p.write()
}

// write pushes the current line out. A failed write (the client went away) is
// ignored: there is nothing useful to do with it mid-scrape.
func (p *promWriter) write() {
	_, _ = p.w.Write(p.buf)
}

// appendPromLabel escapes a label value. The format only defines three
// escapes, so only three are produced: backslash, double quote and newline.
// Other control characters are replaced by a space — legal inside a value, but
// a literal one would confuse line-oriented readers.
func appendPromLabel(dst []byte, value string) []byte {
	for _, r := range value {
		switch r {
		case '\\':
			dst = append(dst, '\\', '\\')
		case '"':
			dst = append(dst, '\\', '"')
		case '\n':
			dst = append(dst, '\\', 'n')
		case '\r', 0x7f:
			dst = append(dst, ' ')
		default:
			if r < 0x20 {
				dst = append(dst, ' ')
				continue
			}
			dst = utf8.AppendRune(dst, r)
		}
	}
	return dst
}

// appendPromHelp escapes help text, where the format defines only backslash and
// newline. The help strings here are constants; escaping them anyway keeps the
// rule in one place.
func appendPromHelp(dst []byte, text string) []byte {
	for _, r := range text {
		switch r {
		case '\\':
			dst = append(dst, '\\', '\\')
		case '\n':
			dst = append(dst, '\\', 'n')
		default:
			dst = utf8.AppendRune(dst, r)
		}
	}
	return dst
}

// appendPromFloat renders a float the way the text format expects. NaN and the
// infinities are written as 0: no value exported here has a legitimate
// non-finite state, and a parseable 0 is worth more to an alerting rule than a
// NaN that swallows the whole expression.
func appendPromFloat(dst []byte, value float64) []byte {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return append(dst, '0')
	}
	// Whole numbers are written without a fraction so the common case reads as
	// an integer counter rather than 12 as 12e+00 or 12.000000.
	if value == math.Trunc(value) && math.Abs(value) < 1e15 {
		return strconv.AppendInt(dst, int64(value), 10)
	}
	return strconv.AppendFloat(dst, value, 'g', -1, 64)
}
