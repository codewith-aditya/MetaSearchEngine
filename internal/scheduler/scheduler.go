// SPDX-License-Identifier: AGPL-3.0-or-later

// Package scheduler ports the one job of SearXNG's searx/scheduler.py that this
// port needs: keeping the per-engine locale tables fresh at run time
// (fetch_traits).
//
// Upstream regenerates searx/data/engine_traits.json from the origin engines
// periodically and reads it back; a Go binary cannot rewrite its own compiled
// tables, so instead a [Scheduler] fetches upstream's already-generated JSON,
// parses it with traits.ParseUpstreamTraitJSON and installs it as the runtime
// overlay (traits.ReplaceOverlay) on every successful run.  Lookups keep working
// while that happens: the overlay is swapped atomically and falls through to the
// static tables on a miss, so a failed refresh costs nothing but a log line.
//
// The contract, in one place:
//
//   - one run when the loop starts, then one run per interval;
//   - runs never overlap.  A tick that arrives while a refresh is still in flight
//     is skipped, and the ticker keeps at most one pending tick, so a slow
//     refresher costs one catch-up run at most instead of a growing queue;
//   - a failed run is logged, recorded for /stats and retried on the next tick --
//     it never stops the loop and never clears the installed overlay;
//   - cancelling the context passed to [Scheduler.Start], or calling
//     [Scheduler.Stop], ends the loop and waits for a run that is in flight.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"metasucherengine/internal/engine/traits"
	"metasucherengine/internal/netx"
)

const (
	// RefreshTimeout bounds one fetch of the upstream trait table.
	RefreshTimeout = 10 * time.Second
	// MaxRefreshBody caps how much of the trait document is held in memory.  The
	// real file is ~200 KB, so 8 MiB leaves room for upstream growth and still
	// bounds a broken or hostile response.
	MaxRefreshBody = 8 << 20 // 8 MiB
	// maxErrorLength keeps LastError small enough to sit in a /stats payload; a
	// JSON decode error carries a byte offset and a snippet, not a novel.
	maxErrorLength = 200
)

// Refresher produces a new set of engine trait tables.  It must respect ctx:
// [Scheduler.Stop] cancels the context of a run that is in flight and waits for
// the run to return, so a Refresher that ignores its context can hold Stop up.
// An error means "keep the tables that are installed"; the scheduler logs it,
// records it and tries again on the next tick.  A non-nil, empty map is treated
// as an error too: an empty refresh must not wipe a working overlay.
type Refresher func(ctx context.Context) (map[string]traits.Table, error)

// Scheduler refreshes the trait overlay on a fixed interval.  The zero value is
// not usable; build one with [New].
type Scheduler struct {
	interval time.Duration
	refresh  Refresher
	log      *slog.Logger

	// busy is the overlap guard: false means "no run in flight".  It is an atomic
	// so that the check costs nothing and cannot block the loop.
	busy atomic.Bool

	// mu guards the run state below, which is read by other goroutines (/stats,
	// Stop) while the loop writes it.
	mu        sync.Mutex
	cancel    context.CancelFunc
	done      chan struct{}
	lastRun   time.Time
	lastError string
}

// New returns a scheduler that runs refresh every interval and logs through log.
//
// A nil log falls back to slog.Default and a nil refresh makes [Scheduler.Start] a
// no-op, so a disabled feature needs no guard at the call site.  An interval of
// zero (or less) means "run once at start and never again": this package does not
// invent a default period, settings.yml owns that decision.
func New(interval time.Duration, refresh Refresher, log *slog.Logger) *Scheduler {
	if log == nil {
		log = slog.Default()
	}
	return &Scheduler{interval: interval, refresh: refresh, log: log}
}

// Start launches the refresh loop in its own goroutine and returns immediately.
// It is idempotent: calling it while the loop is already running does nothing.
//
// The loop stops when ctx is cancelled or when [Scheduler.Stop] is called,
// whichever happens first.  Once it has stopped, Start may be called again with a
// fresh context.
func (s *Scheduler) Start(ctx context.Context) {
	if s == nil || s.refresh == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		s.logger().Debug("engine traits scheduler already running", "interval", s.interval)
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	s.cancel, s.done = cancel, done
	s.mu.Unlock()

	s.logger().Debug("engine traits scheduler started", "interval", s.interval)
	go func() {
		// Release the derived context and the running marker on every exit path.
		defer cancel()
		defer s.markStopped(done)
		s.loop(runCtx)
	}()
}

// Stop ends the loop and waits for it to return, including a refresh that is in
// flight (which sees its context cancelled).  It is safe on a scheduler that was
// never started and safe to call from several goroutines at once.
//
// Stop must not be called from inside a Refresher: it waits for that very run.
func (s *Scheduler) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	s.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
}

// LastRun is when the most recent refresh attempt finished, successful or not;
// LastError carries the outcome.  The zero time means "no attempt yet".
func (s *Scheduler) LastRun() time.Time {
	if s == nil {
		return time.Time{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastRun
}

// LastError is the message of the most recent failed refresh, or "" when that
// attempt succeeded.  Both accessors exist for /stats: the pair says when the
// installed overlay was last confirmed and whether the loop is currently healthy.
func (s *Scheduler) LastError() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastError
}

// loop is the whole scheduling policy: one run, then one run per tick.
func (s *Scheduler) loop(ctx context.Context) {
	s.runOnce(ctx)

	if s.interval <= 0 {
		// Nothing to schedule.  Park until Stop or the parent context ends, so the
		// shutdown path is identical to the periodic case.
		<-ctx.Done()
		return
	}

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.runOnce(ctx)
		}
	}
}

// runOnce performs one refresh unless one is already in flight.
//
// The loop calls this synchronously, and the CAS makes the "never overlap" rule
// hold even if a second trigger ever appears (a manual kick from /stats, say):
// the second caller returns immediately instead of queueing behind the first.
func (s *Scheduler) runOnce(ctx context.Context) {
	if !s.busy.CompareAndSwap(false, true) {
		s.logger().Debug("engine traits refresh skipped: the previous run is still in flight")
		return
	}
	defer s.busy.Store(false)

	started := time.Now()
	tables, err := s.call(ctx)
	if err == nil && len(tables) == 0 {
		// Valid JSON with nothing in it: installing it would clear a working
		// overlay, so it counts as a failed run.
		err = errors.New("refresher returned no engine tables")
	}
	if err == nil {
		traits.ReplaceOverlay(tables)
	}

	s.mu.Lock()
	s.lastRun = time.Now()
	s.lastError = textOfError(err)
	s.mu.Unlock()

	if err != nil {
		s.logger().Warn("engine traits refresh failed", "error", err, "took", time.Since(started).Round(time.Millisecond))
		return
	}
	s.logger().Info("engine traits refreshed", "engines", len(tables), "took", time.Since(started).Round(time.Millisecond))
}

// call runs the refresher, turning a panic into an error: a bug in a refresher
// must not take the process down from a background goroutine.
func (s *Scheduler) call(ctx context.Context) (tables map[string]traits.Table, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			tables = nil
			err = fmt.Errorf("refresher panicked: %v", recovered)
		}
	}()
	return s.refresh(ctx)
}

// markStopped forgets the current run and releases [Scheduler.Stop].  The fields
// are cleared before done is closed, so a Start that races with the end of the
// loop sees a free scheduler and can begin a new generation.
func (s *Scheduler) markStopped(done chan struct{}) {
	s.mu.Lock()
	s.cancel, s.done = nil, nil
	s.mu.Unlock()
	close(done)
}

// logger never returns nil, so the zero value does not panic on its first log
// line even though only [New] fills the field in.
func (s *Scheduler) logger() *slog.Logger {
	if s.log == nil {
		return slog.Default()
	}
	return s.log
}

// textOfError formats err for LastError, bounded and single-line: the value ends
// up in a JSON payload and in a log attribute.
func textOfError(err error) string {
	if err == nil {
		return ""
	}
	text := strings.Join(strings.Fields(err.Error()), " ")
	if len(text) > maxErrorLength {
		cut := text[:maxErrorLength]
		// Do not split a multi-byte rune in half: back off to the last complete one.
		for len(cut) > 0 && !utf8.ValidString(cut) {
			cut = cut[:len(cut)-1]
		}
		text = cut + "..."
	}
	return text
}

// HTTPRefresher returns a Refresher that fetches url through client and parses the
// response as SearXNG's searx/data/engine_traits.json.
//
// The client is the pool the engines already use, so a refresh inherits its TLS
// impersonation, proxy routing and error classification instead of opening a
// second path to the outside world.  The request gets its own deadline
// ([RefreshTimeout]) on top of whatever the context carries, and its body is
// capped at [MaxRefreshBody].
func HTTPRefresher(client *netx.Client, url string) Refresher {
	url = strings.TrimSpace(url)
	return func(ctx context.Context) (map[string]traits.Table, error) {
		if client == nil {
			return nil, errors.New("no http client")
		}
		if url == "" {
			return nil, errors.New("no trait table url")
		}
		ctx, cancel := context.WithTimeout(ctx, RefreshTimeout)
		defer cancel()

		req := netx.NewRequest(http.MethodGet, url)
		req.MaxBody = MaxRefreshBody
		req.SetHeader("Accept", "application/json")

		resp, err := client.Do(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("fetch %s: %w", url, err)
		}
		tables, err := traits.ParseUpstreamTraitJSON(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", url, err)
		}
		return tables, nil
	}
}
