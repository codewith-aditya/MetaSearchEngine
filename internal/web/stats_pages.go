package web

// The two observability endpoints: an HTML/JSON report of engine failures and
// a structural description of every compiled engine.
//
// Nothing here invents text: /engine_descriptions.json publishes the fields
// engine.Info carries, because the codebase has no prose descriptions.

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"metasucherengine/internal/suspension"
	"metasucherengine/internal/version"
)

// ---------------------------------------------------------------------------
// /stats/errors
// ---------------------------------------------------------------------------

// reasonCount is one failure label and how often it was seen. The template
// shows these in a stable, most-frequent-first order; the map in
// engineErrorRow.Reasons stays unordered for JSON clients.
type reasonCount struct {
	Reason string `json:"reason"`
	Count  int64  `json:"count"`
}

// breakerView is the circuit-breaker state of one engine. Until is RFC 3339 in
// UTC (empty when the engine was never suspended) and RemainingSeconds is the
// suspension still ahead, rounded up, so a suspended engine never shows "0s
// left".
type breakerView struct {
	Failures         int    `json:"failures"`
	Level            int    `json:"level"`
	Until            string `json:"until,omitempty"`
	Suspended        bool   `json:"suspended"`
	RemainingSeconds int64  `json:"remaining_seconds"`
	LastError        string `json:"last_error,omitempty"`
}

// engineErrorRow is one engine in the error report: the counters from
// search.Stats joined with the breaker state for the same name.
type engineErrorRow struct {
	Engine  string           `json:"engine"`
	Errors  int64            `json:"errors"`
	Reasons map[string]int64 `json:"reasons"`
	Last    string           `json:"last"`
	Breaker breakerView      `json:"breaker"`

	// ReasonList is Reasons sorted for display; JSON clients read the map.
	ReasonList []reasonCount `json:"-"`
}

// statsErrorsPayload is the JSON document served for /stats/errors.
type statsErrorsPayload struct {
	Version       string           `json:"version"`
	UptimeSeconds int64            `json:"uptime_seconds"`
	Generated     string           `json:"generated"`
	TotalErrors   int64            `json:"total_errors"`
	Suspended     []string         `json:"suspended"`
	Engines       []engineErrorRow `json:"engines"`
}

// statsErrorsData is the template context for stats_errors.html. It embeds the
// shared *pageData (render.go) rather than extending it, so the header, the
// theme and the footer stay identical to every other page while the fields
// only this page needs live here.
type statsErrorsData struct {
	*pageData

	Rows             []engineErrorRow
	HasRows          bool
	TotalErrors      int64
	SuspendedEngines int
	Generated        string
}

// handleStatsErrors reports which engines have failed since start-up. It
// answers HTML by default and JSON for ?format=json or Accept:
// application/json.
//
// Data comes from search.Stats().ErrorReport() (errors, reasons, last label)
// joined with the circuit breaker's Searcher.Suspended().Snapshot() (failures,
// level, until), so the page explains both "it broke" and "it is now skipped".
func (srv *Server) handleStatsErrors(w http.ResponseWriter, r *http.Request) {
	format, ok := statsErrorsFormat(r)
	if !ok {
		raw := strings.TrimSpace(r.URL.Query().Get("format"))
		srv.renderError(w, r,
			fmt.Sprintf("Format %q is not served here; use html or json", raw),
			http.StatusBadRequest)
		return
	}

	now := time.Now()
	rows, suspended := srv.engineFailureReport(now)
	total := totalErrors(rows)

	if format == "json" {
		srv.writeJSON(w, statsErrorsPayload{
			Version:       version.Version,
			UptimeSeconds: int64(time.Since(srv.started).Seconds()),
			Generated:     now.UTC().Format(time.RFC3339),
			TotalErrors:   total,
			Suspended:     suspended,
			Engines:       rows,
		})
		return
	}

	srv.renderStatsTemplate(w, "stats_errors.html", &statsErrorsData{
		pageData:         srv.buildData(r, nil, ""),
		Rows:             rows,
		HasRows:          len(rows) > 0,
		TotalErrors:      total,
		SuspendedEngines: len(suspended),
		Generated:        now.UTC().Format(time.RFC3339),
	}, http.StatusOK)
}

// statsErrorsFormat resolves the representation. The format parameter wins
// over the Accept header; anything other than html and json is refused instead
// of being answered in the wrong shape. The second return value is false for
// an unsupported format.
func statsErrorsFormat(r *http.Request) (string, bool) {
	switch format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format"))); format {
	case "":
		if strings.Contains(r.Header.Get("Accept"), "application/json") {
			return "json", true
		}
		return "html", true
	case "html", "htm":
		return "html", true
	case "json":
		return "json", true
	default:
		return format, false
	}
}

// engineFailureReport joins the two counters. Rows keep the order
// search.Stats.ErrorReport() returns (most failures first); suspended lists the
// engines the breaker currently skips, sorted for a stable document.
func (srv *Server) engineFailureReport(now time.Time) (rows []engineErrorRow, suspended []string) {
	breakers := srv.searcher.Suspended().Snapshot()
	report := srv.searcher.Stats().ErrorReport()

	rows = make([]engineErrorRow, 0, len(report))
	for _, stat := range report {
		reasons := stat.Reasons
		if reasons == nil {
			reasons = map[string]int64{}
		}
		row := engineErrorRow{
			Engine:     stat.Engine,
			Errors:     stat.Errors,
			Reasons:    reasons,
			Last:       stat.Last,
			ReasonList: reasonCounts(reasons),
		}
		if state, ok := breakers[stat.Engine]; ok {
			row.Breaker = breakerFrom(state, now)
		}
		rows = append(rows, row)
	}

	suspended = make([]string, 0, len(breakers))
	for name, state := range breakers {
		if state.Suspended && now.Before(state.Until) {
			suspended = append(suspended, name)
		}
	}
	sort.Strings(suspended)
	return rows, suspended
}

// reasonCounts turns the reason map into a list, most frequent first and
// alphabetical on ties, so the table does not reshuffle between requests.
func reasonCounts(reasons map[string]int64) []reasonCount {
	out := make([]reasonCount, 0, len(reasons))
	for reason, count := range reasons {
		out = append(out, reasonCount{Reason: reason, Count: count})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count == out[j].Count {
			return out[i].Reason < out[j].Reason
		}
		return out[i].Count > out[j].Count
	})
	return out
}

// breakerFrom converts one suspension.State for display.
func breakerFrom(state suspension.State, now time.Time) breakerView {
	view := breakerView{
		Failures:  state.Failures,
		Level:     state.Level,
		LastError: state.LastError,
	}
	if !state.Until.IsZero() {
		view.Until = state.Until.UTC().Format(time.RFC3339)
	}
	if state.Suspended && now.Before(state.Until) {
		view.Suspended = true
		remaining := state.Until.Sub(now)
		// Round up: "1s left" must not read "0s left" while still suspended.
		view.RemainingSeconds = int64((remaining + time.Second - 1) / time.Second)
	}
	return view
}

// totalErrors sums the rows for the headline number.
func totalErrors(rows []engineErrorRow) int64 {
	var total int64
	for _, row := range rows {
		total += row.Errors
	}
	return total
}

// renderStatsTemplate renders the diagnostics pages. It delegates to
// renderNamed, which now accepts any payload.
func (srv *Server) renderStatsTemplate(w http.ResponseWriter, name string, data any, status int) {
	srv.renderNamed(w, nil, name, data, status)
}

// ---------------------------------------------------------------------------
// /engine_descriptions.json
// ---------------------------------------------------------------------------

// engineDescription is the structure published for one engine. Every field
// comes from engine.Info; there is no description text, because none exists.
type engineDescription struct {
	Name       string   `json:"name"`
	Key        string   `json:"key"`
	Shortcut   string   `json:"shortcut"`
	Categories []string `json:"categories"`
	Paging     bool     `json:"paging"`
	MaxPage    int      `json:"max_page"`
	TimeRange  bool     `json:"time_range"`
	Language   bool     `json:"language"`
	SafeSearch bool     `json:"safe_search"`
	Weight     float64  `json:"weight"`
	TimeoutMs  int64    `json:"timeout_ms"`
}

// handleEngineDescriptions publishes the metadata of every configured and
// compiled engine, keyed by engine name. encoding/json sorts the map keys, so
// the document is stable; the value is structure only, derived from
// engine.Engine.Info().
func (srv *Server) handleEngineDescriptions(w http.ResponseWriter, r *http.Request) {
	engines := srv.searcher.Engines()
	out := make(map[string]engineDescription, len(engines))
	for _, e := range engines {
		info := e.Info()
		categories := make([]string, 0, len(info.Categories))
		categories = append(categories, info.Categories...)
		out[info.Name] = engineDescription{
			Name:       info.Name,
			Key:        info.Key,
			Shortcut:   info.Shortcut,
			Categories: categories,
			Paging:     info.Paging,
			MaxPage:    info.MaxPage,
			TimeRange:  info.TimeRange,
			Language:   info.Language,
			SafeSearch: info.SafeSearch,
			Weight:     info.Weight,
			TimeoutMs:  int64(info.Timeout / time.Millisecond),
		}
	}
	srv.writeJSON(w, out)
}
