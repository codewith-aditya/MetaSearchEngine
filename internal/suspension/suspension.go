// Package suspension stops the orchestrator from hammering an engine that keeps
// failing.
//
// The policy is a circuit breaker with exponential backoff: after
// Threshold consecutive failures an engine is suspended for BanTime, then
// allowed one trial request. A success closes the circuit and resets the
// counter; a failure re-opens it with twice the backoff, capped at MaxTime.
//
// State is bounded by the number of configured engines, so unlike a per-client
// limiter it needs no eviction: one entry per engine name, forever.
package suspension

import (
	"sync"
	"time"
)

// Threshold is how many consecutive failures suspend an engine.
const Threshold = 3

// Defaults applied when the configuration leaves a value at zero.
const (
	DefaultBanTime = 5 * time.Second
	DefaultMaxTime = 120 * time.Second
)

// Config is the breaker policy.
type Config struct {
	// Threshold overrides Threshold when greater than zero.
	Threshold int
	// BanTime is the first suspension length.
	BanTime time.Duration
	// MaxTime caps the backoff.
	MaxTime time.Duration
}

// withDefaults fills zero values.
func (c Config) withDefaults() Config {
	if c.Threshold <= 0 {
		c.Threshold = Threshold
	}
	if c.BanTime <= 0 {
		c.BanTime = DefaultBanTime
	}
	if c.MaxTime <= 0 {
		c.MaxTime = DefaultMaxTime
	}
	if c.MaxTime < c.BanTime {
		c.MaxTime = c.BanTime
	}
	return c
}

// State is a point-in-time view of one engine.
type State struct {
	// Failures is the current consecutive-failure count.
	Failures int
	// Level is how many times the engine has been suspended in a row.
	Level int
	// Until is when the suspension ends; zero when the engine is healthy.
	Until time.Time
	// Suspended is true while Until is in the future.
	Suspended bool
	// LastError is the reason of the last failure, for the UI.
	LastError string
}

// entry is the per-engine state.
type entry struct {
	failures  int
	level     int
	until     time.Time
	lastError string
}

// Tracker holds the breaker state for every engine. It is safe for concurrent
// use.
type Tracker struct {
	cfg     Config
	now     func() time.Time
	mu      sync.Mutex
	entries map[string]*entry
}

// New builds a tracker.
func New(cfg Config) *Tracker {
	return &Tracker{
		cfg:     cfg.withDefaults(),
		now:     time.Now,
		entries: make(map[string]*entry),
	}
}

// SetClock replaces the clock; tests use it.
func (t *Tracker) SetClock(now func() time.Time) {
	if t == nil || now == nil {
		return
	}
	t.mu.Lock()
	t.now = now
	t.mu.Unlock()
}

// Allowed reports whether the engine may be queried now. When it may not, the
// second return value is the remaining suspension.
func (t *Tracker) Allowed(name string) (bool, time.Duration) {
	if t == nil {
		return true, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	e, ok := t.entries[name]
	if !ok || e.until.IsZero() {
		return true, 0
	}
	now := t.now()
	if now.After(e.until) {
		// Half-open: one trial request is allowed. The suspension stays in
		// place until Success resets it, so a concurrent query does not flood.
		return true, 0
	}
	return false, e.until.Sub(now)
}

// Failure records a failed request and returns the new state.
func (t *Tracker) Failure(name string, reason string) State {
	if t == nil {
		return State{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.now()
	e, ok := t.entries[name]
	if !ok {
		e = &entry{}
		t.entries[name] = e
	}
	e.failures++
	e.lastError = reason

	if e.failures >= t.cfg.Threshold {
		e.level++
		backoff := t.cfg.BanTime
		for i := 1; i < e.level; i++ {
			backoff *= 2
			if backoff >= t.cfg.MaxTime {
				backoff = t.cfg.MaxTime
				break
			}
		}
		if backoff > t.cfg.MaxTime {
			backoff = t.cfg.MaxTime
		}
		e.until = now.Add(backoff)
		// Start counting again from zero so a single later failure does not
		// immediately re-suspend forever.
		e.failures = 0
	}

	return State{
		Failures:  e.failures,
		Level:     e.level,
		Until:     e.until,
		Suspended: now.Before(e.until),
		LastError: e.lastError,
	}
}

// Success closes the circuit.
func (t *Tracker) Success(name string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.entries, name)
}

// State returns the current state of one engine.
func (t *Tracker) State(name string) State {
	if t == nil {
		return State{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	e, ok := t.entries[name]
	if !ok {
		return State{}
	}
	now := t.now()
	return State{
		Failures:  e.failures,
		Level:     e.level,
		Until:     e.until,
		Suspended: now.Before(e.until),
		LastError: e.lastError,
	}
}

// Snapshot returns the state of every engine that has ever failed.
func (t *Tracker) Snapshot() map[string]State {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.now()
	out := make(map[string]State, len(t.entries))
	for name, e := range t.entries {
		out[name] = State{
			Failures:  e.failures,
			Level:     e.level,
			Until:     e.until,
			Suspended: now.Before(e.until),
			LastError: e.lastError,
		}
	}
	return out
}

// Suspended lists the engines currently suspended, for the UI and metrics.
func (t *Tracker) Suspended() map[string]time.Duration {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.now()
	out := map[string]time.Duration{}
	for name, e := range t.entries {
		if now.Before(e.until) {
			out[name] = e.until.Sub(now).Round(time.Second)
		}
	}
	return out
}
