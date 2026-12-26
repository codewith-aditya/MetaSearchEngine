// SPDX-License-Identifier: AGPL-3.0-or-later

package scheduler

// Tests for the refresh loop and for HTTPRefresher.  Nothing here reaches the
// network: the loop is driven by fake refreshers and HTTPRefresher is pointed at
// an httptest.Server that serves a two-engine document in the upstream shape.
//
// Timing: every wait is a poll with a deadline rather than a fixed sleep, so the
// tests pass on a loaded machine.  The sleeps that do appear assert a *negative*
// ("nothing happened for a while"), which is the only way to check that a loop
// stopped.

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine/traits"
	"metasucherengine/internal/netx"
)

// recorder is a Refresher that counts its calls and delegates to fn.  The count is
// how every test here observes the loop: it went up (the loop runs) or it stayed
// put (the loop is stopped, or the tick was skipped).
type recorder struct {
	calls atomic.Int64
	fn    func(ctx context.Context, call int64) (map[string]traits.Table, error)
}

func (r *recorder) refresh(ctx context.Context) (map[string]traits.Table, error) {
	n := r.calls.Add(1)
	if r.fn == nil {
		return map[string]traits.Table{
			"google": {Languages: map[string]string{"de": "refreshed_de"}},
		}, nil
	}
	return r.fn(ctx, n)
}

func (r *recorder) count() int64 { return r.calls.Load() }

// quietLogger discards the loop's per-run log lines; the intervals below are
// milliseconds apart, so the default logger would drown the test output.
func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
}

// waitFor polls cond until it holds, and fails the test if it never does.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// TestSchedulerRefreshesAtStartAndEveryInterval is the happy path: one run when the
// loop starts, more runs after that, the overlay installed, and a Stop that really
// stops.
func TestSchedulerRefreshesAtStartAndEveryInterval(t *testing.T) {
	t.Cleanup(func() { traits.ReplaceOverlay(nil) })

	rec := &recorder{}
	s := New(10*time.Millisecond, rec.refresh, quietLogger())
	if !s.LastRun().IsZero() {
		t.Fatalf("LastRun before the first run = %v, want the zero time", s.LastRun())
	}
	if got := s.LastError(); got != "" {
		t.Fatalf("LastError before the first run = %q, want empty", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Start(ctx)
	defer s.Stop()

	waitFor(t, "the first refresh", func() bool { return rec.count() >= 1 })
	waitFor(t, "the periodic refreshes", func() bool { return rec.count() >= 3 })

	if s.LastRun().IsZero() {
		t.Fatal("LastRun is still zero after successful runs")
	}
	if got := s.LastError(); got != "" {
		t.Fatalf("LastError after successful runs = %q, want empty", got)
	}
	if code, ok := traits.Language("google", "de"); !ok || code != "refreshed_de" {
		t.Fatalf("Language(google, de) = %q, %v; the scheduler must install what the refresher returned", code, ok)
	}

	s.Stop()
	settled := rec.count()
	time.Sleep(50 * time.Millisecond)
	if got := rec.count(); got != settled {
		t.Fatalf("%d refreshes after Stop, want the count to stay at %d", got, settled)
	}
}

// TestSchedulerKeepsLoopingAfterFailures: an error is logged and recorded, the
// installed overlay is left alone, and the next tick tries again.
func TestSchedulerKeepsLoopingAfterFailures(t *testing.T) {
	t.Cleanup(func() { traits.ReplaceOverlay(nil) })

	boom := errors.New("upstream is down")
	rec := &recorder{fn: func(context.Context, int64) (map[string]traits.Table, error) {
		return nil, boom
	}}
	s := New(5*time.Millisecond, rec.refresh, quietLogger())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Start(ctx)
	defer s.Stop()

	waitFor(t, "three failed attempts", func() bool { return rec.count() >= 3 })
	if got := s.LastError(); !strings.Contains(got, "upstream is down") {
		t.Fatalf("LastError = %q, want it to mention the failure", got)
	}
	if s.LastRun().IsZero() {
		t.Fatal("LastRun is zero after failed runs; it records attempts, not successes")
	}
	if got := traits.Overlay(); got != nil {
		t.Fatalf("failed refreshes installed an overlay: %v", got)
	}
}

// TestSchedulerEmptyRefreshKeepsInstalledTables: a valid but empty document must
// not wipe the tables that are working right now.
func TestSchedulerEmptyRefreshKeepsInstalledTables(t *testing.T) {
	t.Cleanup(func() { traits.ReplaceOverlay(nil) })
	traits.ReplaceOverlay(map[string]traits.Table{
		"google": {Languages: map[string]string{"de": "kept_de"}},
	})

	rec := &recorder{fn: func(context.Context, int64) (map[string]traits.Table, error) {
		return map[string]traits.Table{}, nil
	}}
	s := New(5*time.Millisecond, rec.refresh, quietLogger())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Start(ctx)
	defer s.Stop()

	waitFor(t, "the empty run to finish", func() bool { return !s.LastRun().IsZero() })
	if got := s.LastError(); !strings.Contains(got, "no engine tables") {
		t.Fatalf("LastError = %q, want it to report the empty refresh", got)
	}
	if code, ok := traits.Language("google", "de"); !ok || code != "kept_de" {
		t.Fatalf("Language(google, de) = %q, %v; an empty refresh must keep the installed table", code, ok)
	}
}

// TestSchedulerRecoversFromRefresherPanic: a bug in a refresher is contained, and
// the loop keeps running.
func TestSchedulerRecoversFromRefresherPanic(t *testing.T) {
	rec := &recorder{fn: func(context.Context, int64) (map[string]traits.Table, error) {
		panic("refresher exploded")
	}}
	s := New(5*time.Millisecond, rec.refresh, quietLogger())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Start(ctx)
	defer s.Stop()

	waitFor(t, "a second run after the panic", func() bool {
		return rec.count() >= 2 && strings.Contains(s.LastError(), "panicked")
	})
	if got := s.LastError(); !strings.Contains(got, "refresher exploded") {
		t.Fatalf("LastError = %q, want it to carry the panic value", got)
	}
}

// TestSchedulerSkipsOverlappingRuns blocks a run and lets the interval tick many
// times: the count must stay at one, so runs cannot stack.
func TestSchedulerSkipsOverlappingRuns(t *testing.T) {
	entered := make(chan int64, 8)
	release := make(chan struct{})
	rec := &recorder{fn: func(_ context.Context, n int64) (map[string]traits.Table, error) {
		select {
		case entered <- n:
		default:
		}
		<-release
		return map[string]traits.Table{"bing": {Regions: map[string]string{"de-DE": "de-de"}}}, nil
	}}
	s := New(5*time.Millisecond, rec.refresh, quietLogger())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Start(ctx)
	defer s.Stop()

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the first refresh never started")
	}

	// Ten intervals pass while the first run is still blocked; not one of them may
	// start a second run.
	time.Sleep(50 * time.Millisecond)
	if got := rec.count(); got != 1 {
		t.Fatalf("%d refreshes while one was blocked, want 1 (ticks must be skipped)", got)
	}

	close(release)
	waitFor(t, "a run after the blocked one returned", func() bool { return rec.count() >= 2 })
}

// TestSchedulerRunOnceDoesNotOverlap exercises the overlap guard itself, with two
// goroutines calling the same run slot.  The loop never needs this (it is
// single-goroutine), but a manual trigger would.
func TestSchedulerRunOnceDoesNotOverlap(t *testing.T) {
	entered := make(chan struct{}, 8)
	release := make(chan struct{})
	rec := &recorder{fn: func(context.Context, int64) (map[string]traits.Table, error) {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-release
		return map[string]traits.Table{"google": {Languages: map[string]string{"de": "ran_de"}}}, nil
	}}
	// No Start: the run slot is driven directly, with no interval involved.
	s := New(time.Minute, rec.refresh, quietLogger())

	go s.runOnce(context.Background())
	<-entered

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.runOnce(context.Background())
		}()
	}
	finished := make(chan struct{})
	go func() {
		wg.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("extra runOnce calls blocked instead of returning")
	}
	if got := rec.count(); got != 1 {
		t.Fatalf("%d refreshes from five triggers, want 1", got)
	}

	// Once the run has returned, the slot is free again.
	close(release)
	waitFor(t, "the blocked run to finish and free the slot", func() bool {
		return !s.busy.Load() && !s.LastRun().IsZero()
	})
	s.runOnce(context.Background())
	waitFor(t, "a run after the slot was released", func() bool { return rec.count() >= 2 })
}

// TestSchedulerStopIsSafe covers the states Stop can be called in: never started,
// started, already stopped, and racing with Start.
func TestSchedulerStopIsSafe(t *testing.T) {
	rec := &recorder{}
	s := New(5*time.Millisecond, rec.refresh, quietLogger())

	s.Stop() // never started: must not block
	s.Stop()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Start(ctx)
	waitFor(t, "the first refresh", func() bool { return rec.count() >= 1 })

	s.Stop()
	s.Stop() // already stopped: must not block either
	settled := rec.count()
	time.Sleep(40 * time.Millisecond)
	if got := rec.count(); got != settled {
		t.Fatalf("%d refreshes after a double Stop, want the count to stay at %d", got, settled)
	}

	// A stopped scheduler can be started again.
	s.Start(ctx)
	waitFor(t, "a refresh after restarting", func() bool { return rec.count() > settled })
	s.Stop()
}

// TestSchedulerContextCancelTerminates: cancelling the context passed to Start ends
// the loop, and the scheduler is reusable afterwards.
func TestSchedulerContextCancelTerminates(t *testing.T) {
	rec := &recorder{}
	s := New(5*time.Millisecond, rec.refresh, quietLogger())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Start(ctx)
	waitFor(t, "the first refresh", func() bool { return rec.count() >= 1 })

	cancel()
	waitFor(t, "the loop to forget its run", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.cancel == nil
	})
	settled := rec.count()
	time.Sleep(40 * time.Millisecond)
	if got := rec.count(); got != settled {
		t.Fatalf("%d refreshes after the context was cancelled, want %d", got, settled)
	}

	// A new context starts a new generation.
	s.Start(context.Background())
	defer s.Stop()
	waitFor(t, "a refresh after restarting with a new context", func() bool { return rec.count() > settled })
}

// TestSchedulerStartStopIsConcurrencySafe hammers Start/Stop/LastRun/LastError from
// several goroutines.  Run with -race, it is the proof that the run state is not
// raced; on its own it is the proof that nothing deadlocks.
func TestSchedulerStartStopIsConcurrencySafe(t *testing.T) {
	rec := &recorder{}
	s := New(time.Millisecond, rec.refresh, quietLogger())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 25 {
				s.Start(ctx)
				s.Stop()
				_ = s.LastRun()
				_ = s.LastError()
				_ = traits.Overlay()
			}
		}()
	}

	finished := make(chan struct{})
	go func() {
		wg.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(20 * time.Second):
		t.Fatal("concurrent Start/Stop calls deadlocked")
	}

	s.Stop()
	settled := rec.count()
	time.Sleep(20 * time.Millisecond)
	if got := rec.count(); got != settled {
		t.Fatalf("%d refreshes after the last Stop, want %d", got, settled)
	}
}

// TestSchedulerZeroValues: nil receivers, a nil refresher and a zero interval are
// all documented no-ops rather than panics.
func TestSchedulerZeroValues(t *testing.T) {
	var nilScheduler *Scheduler
	nilScheduler.Start(context.Background())
	nilScheduler.Stop()
	if !nilScheduler.LastRun().IsZero() {
		t.Fatalf("nil LastRun = %v, want the zero time", nilScheduler.LastRun())
	}
	if got := nilScheduler.LastError(); got != "" {
		t.Fatalf("nil LastError = %q, want empty", got)
	}

	// A nil refresher disables the feature without the caller needing a branch.
	disabled := New(time.Second, nil, nil)
	disabled.Start(context.Background())
	disabled.Stop()
	if !disabled.LastRun().IsZero() {
		t.Fatal("a scheduler without a refresher ran anyway")
	}

	// A zero interval means "once, at start".
	rec := &recorder{}
	once := New(0, rec.refresh, quietLogger())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	once.Start(ctx)
	defer once.Stop()
	waitFor(t, "the single run", func() bool { return rec.count() >= 1 })
	time.Sleep(40 * time.Millisecond)
	if got := rec.count(); got != 1 {
		t.Fatalf("%d runs with a zero interval, want exactly 1", got)
	}
}

// upstreamDoc is a two-engine document in the shape of
// searx/data/engine_traits.json: the keys HTTPRefresher has to understand, nothing
// else.  (The real file is trimmed into traits/testdata for the parser tests.)
const upstreamDoc = `{
  "google": {
    "all_locale": "ZZ",
    "custom": {},
    "data_type": "traits_v1",
    "languages": {"de": "lang_de", "ak": "lang_ak"},
    "regions": {"de-DE": "DE"}
  },
  "example engine": {
    "all_locale": "",
    "custom": {},
    "data_type": "traits_v1",
    "languages": {},
    "regions": {"de-DE": "de_DE"}
  }
}`

// TestHTTPRefresher fetches the document, parses it, and the result is usable as an
// overlay straight away.
func TestHTTPRefresher(t *testing.T) {
	t.Cleanup(func() { traits.ReplaceOverlay(nil) })

	var mu sync.Mutex
	var accept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		accept = r.Header.Get("Accept")
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, upstreamDoc)
	}))
	defer srv.Close()

	refresh := HTTPRefresher(netx.NewClient(config.Outgoing{}), srv.URL)
	tables, err := refresh(context.Background())
	if err != nil {
		t.Fatalf("HTTPRefresher: %v", err)
	}
	if len(tables) != 2 {
		t.Fatalf("parsed %d engines, want 2: %v", len(tables), tables)
	}
	if got := tables["google"].Languages["ak"]; got != "lang_ak" {
		t.Errorf("google languages[ak] = %q, want lang_ak", got)
	}
	if got := tables["example_engine"].Regions["de-DE"]; got != "de_DE" {
		t.Errorf("example_engine regions[de-DE] = %q, want de_DE (the name must be normalised)", got)
	}

	mu.Lock()
	gotAccept := accept
	mu.Unlock()
	if !strings.Contains(gotAccept, "application/json") {
		t.Errorf("request Accept = %q, want it to ask for JSON", gotAccept)
	}

	traits.ReplaceOverlay(tables)
	if code, ok := traits.Language("google", "ak"); !ok || code != "lang_ak" {
		t.Fatalf("Language(google, ak) = %q, %v after installing the fetched tables", code, ok)
	}
}

// TestHTTPRefresherErrors: every way a refresh can fail ends as an error and no
// tables, so the loop keeps whatever is installed.
func TestHTTPRefresherErrors(t *testing.T) {
	client := netx.NewClient(config.Outgoing{})
	ctx := context.Background()

	status := func(code int, body string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			_, _ = io.WriteString(w, body)
		}))
	}

	t.Run("nil client", func(t *testing.T) {
		if tables, err := HTTPRefresher(nil, "http://example.invalid/traits.json")(ctx); err == nil {
			t.Fatalf("got %v, want an error", tables)
		}
	})
	t.Run("empty url", func(t *testing.T) {
		if tables, err := HTTPRefresher(client, "   ")(ctx); err == nil {
			t.Fatalf("got %v, want an error", tables)
		}
	})
	t.Run("server error", func(t *testing.T) {
		srv := status(http.StatusInternalServerError, "boom")
		defer srv.Close()
		if tables, err := HTTPRefresher(client, srv.URL)(ctx); err == nil {
			t.Fatalf("got %v, want an error", tables)
		}
	})
	t.Run("not json", func(t *testing.T) {
		srv := status(http.StatusOK, "<html>this is not the trait table</html>")
		defer srv.Close()
		if tables, err := HTTPRefresher(client, srv.URL)(ctx); err == nil {
			t.Fatalf("got %v, want an error", tables)
		}
	})
	t.Run("cancelled context", func(t *testing.T) {
		srv := status(http.StatusOK, upstreamDoc)
		defer srv.Close()
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if tables, err := HTTPRefresher(client, srv.URL)(cancelled); err == nil {
			t.Fatalf("got %v, want an error", tables)
		}
	})
}

// TestTextOfError keeps LastError bounded and single-line, because it ends up in a
// /stats payload and in a log attribute.
func TestTextOfError(t *testing.T) {
	if got := textOfError(nil); got != "" {
		t.Fatalf("textOfError(nil) = %q, want empty", got)
	}
	if got := textOfError(errors.New("line one\nline two\tend")); got != "line one line two end" {
		t.Fatalf("textOfError collapsed to %q", got)
	}
	long := textOfError(errors.New(strings.Repeat("ü", 400)))
	if len(long) > maxErrorLength+3 {
		t.Fatalf("textOfError kept %d bytes, want at most %d", len(long), maxErrorLength+3)
	}
	if !strings.HasSuffix(long, "...") {
		t.Fatalf("textOfError = %q, want a truncation marker", long)
	}
	if strings.ContainsRune(long, '\uFFFD') {
		t.Fatalf("textOfError split a rune: %q", long)
	}
}
