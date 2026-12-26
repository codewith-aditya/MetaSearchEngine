package search

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// EngineStat are the counters kept for one engine.
type EngineStat struct {
	Requests  int64   `json:"requests"`
	Results   int64   `json:"results"`
	Errors    int64   `json:"errors"`
	AvgLoadMs float64 `json:"avg_load_ms"`
	// LoadSeconds is the total time spent in the engine's HTTP round trip; the
	// counter a Prometheus summary needs. AvgLoadMs is LoadSeconds/Requests.
	LoadSeconds float64 `json:"load_seconds"`
	// Reasons counts failures by the label the UI reports ("timeout",
	// "access denied", ...).
	Reasons map[string]int64 `json:"reasons,omitempty"`
	// LastError is the most recent failure label.
	LastError string `json:"last_error,omitempty"`
	// Suspended and SuspendedForSeconds mirror the circuit breaker.
	Suspended           bool    `json:"suspended"`
	SuspendedForSeconds float64 `json:"suspended_for_seconds,omitempty"`
}

// Stats aggregates runtime counters for /stats and /metrics.
type Stats struct {
	queries atomic.Int64
	started time.Time

	mu      sync.Mutex
	engines map[string]*engineCounters
}

type engineCounters struct {
	requests  int64
	results   int64
	errors    int64
	loadNanos int64
	reasons   map[string]int64
	lastError string
}

// NewStats returns an empty counter set.
func NewStats() *Stats {
	return &Stats{started: time.Now(), engines: map[string]*engineCounters{}}
}

// IncQueries counts one executed query.
func (s *Stats) IncQueries() { s.queries.Add(1) }

// Queries is the number of queries served since start.
func (s *Stats) Queries() int64 { return s.queries.Load() }

// Started is when the counter set was created.
func (s *Stats) Started() time.Time { return s.started }

// Observe records one engine run. reason is the failure label the UI shows and
// is ignored when err is nil.
func (s *Stats) Observe(engine string, results int, err error, load float64, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, ok := s.engines[engine]
	if !ok {
		c = &engineCounters{reasons: map[string]int64{}}
		s.engines[engine] = c
	}
	c.requests++
	c.results += int64(results)
	if err != nil {
		if reason == "" {
			reason = "unexpected crash"
		}
		c.errors++
		c.reasons[reason]++
		c.lastError = reason
	}
	if load > 0 {
		c.loadNanos += int64(load * float64(time.Second))
	}
}

// Snapshot is the JSON shape served by /stats.
type Snapshot struct {
	UptimeSeconds int64                 `json:"uptime_seconds"`
	Queries       int64                 `json:"queries"`
	Engines       map[string]EngineStat `json:"engines"`
}

// Snapshot returns a consistent copy of the counters.
func (s *Stats) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make(map[string]EngineStat, len(s.engines))
	for name, c := range s.engines {
		avg := 0.0
		if c.requests > 0 {
			avg = float64(c.loadNanos) / float64(c.requests) / float64(time.Millisecond)
		}
		reasons := make(map[string]int64, len(c.reasons))
		for reason, count := range c.reasons {
			reasons[reason] = count
		}
		out[name] = EngineStat{
			Requests:    c.requests,
			Results:     c.results,
			Errors:      c.errors,
			AvgLoadMs:   avg,
			LoadSeconds: float64(c.loadNanos) / float64(time.Second),
			Reasons:     reasons,
			LastError:   c.lastError,
		}
	}

	return Snapshot{
		UptimeSeconds: int64(time.Since(s.started).Seconds()),
		Queries:       s.queries.Load(),
		Engines:       out,
	}
}

// ErrorRow is one line of the error report.
type ErrorRow struct {
	Engine  string           `json:"engine"`
	Errors  int64            `json:"errors"`
	Reasons map[string]int64 `json:"reasons"`
	Last    string           `json:"last"`
}

// ErrorReport lists engines that have failed, most failures first.
func (s *Stats) ErrorReport() []ErrorRow {
	snap := s.Snapshot()

	rows := make([]ErrorRow, 0, len(snap.Engines))
	for name, stat := range snap.Engines {
		if stat.Errors == 0 {
			continue
		}
		rows = append(rows, ErrorRow{
			Engine:  name,
			Errors:  stat.Errors,
			Reasons: stat.Reasons,
			Last:    stat.LastError,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Errors == rows[j].Errors {
			return rows[i].Engine < rows[j].Engine
		}
		return rows[i].Errors > rows[j].Errors
	})
	return rows
}
