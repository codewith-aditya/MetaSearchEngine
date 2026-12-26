package suspension

import (
	"sync"
	"testing"
	"time"
)

// clock is an injectable time source.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *clock {
	return &clock{t: time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC)}
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newTracker(t *testing.T, cfg Config) (*Tracker, *clock) {
	t.Helper()
	tr := New(cfg)
	clk := newClock()
	tr.SetClock(clk.Now)
	return tr, clk
}

func TestHealthyEngineIsAllowed(t *testing.T) {
	tr, _ := newTracker(t, Config{})
	if ok, wait := tr.Allowed("google"); !ok || wait != 0 {
		t.Fatalf("Allowed = %v, %v; want true, 0", ok, wait)
	}
	if st := tr.State("google"); st.Failures != 0 || st.Suspended {
		t.Fatalf("unexpected state: %+v", st)
	}
}

func TestSuspendsAfterThreshold(t *testing.T) {
	tr, _ := newTracker(t, Config{BanTime: 10 * time.Second})

	for i := 1; i < Threshold; i++ {
		st := tr.Failure("google", "timeout")
		if st.Suspended {
			t.Fatalf("suspended after %d failures, want %d", i, Threshold)
		}
		if ok, _ := tr.Allowed("google"); !ok {
			t.Fatalf("not allowed after %d failures", i)
		}
	}

	st := tr.Failure("google", "timeout")
	if !st.Suspended {
		t.Fatal("engine must be suspended at the threshold")
	}
	if st.LastError != "timeout" {
		t.Fatalf("LastError = %q", st.LastError)
	}

	ok, wait := tr.Allowed("google")
	if ok {
		t.Fatal("suspended engine must not be allowed")
	}
	if wait <= 0 || wait > 10*time.Second {
		t.Fatalf("wait = %v, want about 10s", wait)
	}
}

func TestSuspensionExpiresAndRetries(t *testing.T) {
	tr, clk := newTracker(t, Config{BanTime: 10 * time.Second})
	for i := 0; i < Threshold; i++ {
		tr.Failure("google", "timeout")
	}

	clk.Advance(11 * time.Second)
	if ok, _ := tr.Allowed("google"); !ok {
		t.Fatal("the engine must be retried after the suspension expires")
	}
	if st := tr.State("google"); st.Suspended {
		t.Fatal("state still reports suspended after expiry")
	}
}

func TestSuccessClearsBackoff(t *testing.T) {
	tr, _ := newTracker(t, Config{BanTime: 10 * time.Second})
	for i := 0; i < Threshold; i++ {
		tr.Failure("google", "timeout")
	}
	tr.Success("google")

	if ok, _ := tr.Allowed("google"); !ok {
		t.Fatal("a success must close the circuit")
	}
	if st := tr.State("google"); st.Failures != 0 || st.Level != 0 || st.Suspended {
		t.Fatalf("state after success: %+v", st)
	}
}

func TestBackoffDoublesAndCaps(t *testing.T) {
	tr, clk := newTracker(t, Config{BanTime: time.Second, MaxTime: 4 * time.Second})

	// First suspension: 1s.
	for i := 0; i < Threshold; i++ {
		tr.Failure("e", "boom")
	}
	if _, wait := tr.Allowed("e"); wait != time.Second {
		t.Fatalf("first backoff = %v, want 1s", wait)
	}

	// Second: 2s.
	clk.Advance(2 * time.Second)
	for i := 0; i < Threshold; i++ {
		tr.Failure("e", "boom")
	}
	if _, wait := tr.Allowed("e"); wait != 2*time.Second {
		t.Fatalf("second backoff = %v, want 2s", wait)
	}

	// Third: 4s (cap).
	clk.Advance(3 * time.Second)
	for i := 0; i < Threshold; i++ {
		tr.Failure("e", "boom")
	}
	if _, wait := tr.Allowed("e"); wait != 4*time.Second {
		t.Fatalf("third backoff = %v, want the 4s cap", wait)
	}

	// Fourth: still capped at 4s, never above MaxTime.
	clk.Advance(5 * time.Second)
	for i := 0; i < Threshold; i++ {
		tr.Failure("e", "boom")
	}
	if _, wait := tr.Allowed("e"); wait > 4*time.Second {
		t.Fatalf("backoff %v exceeded the cap", wait)
	}
}

func TestEnginesAreIndependent(t *testing.T) {
	tr, _ := newTracker(t, Config{BanTime: 10 * time.Second})
	for i := 0; i < Threshold; i++ {
		tr.Failure("bad", "timeout")
	}
	if ok, _ := tr.Allowed("bad"); ok {
		t.Fatal("bad engine should be suspended")
	}
	if ok, _ := tr.Allowed("good"); !ok {
		t.Fatal("a healthy engine must not be affected")
	}
}

func TestSnapshotAndSuspendedList(t *testing.T) {
	tr, _ := newTracker(t, Config{BanTime: 30 * time.Second})
	tr.Failure("a", "timeout")
	for i := 0; i < Threshold; i++ {
		tr.Failure("b", "access denied")
	}

	snap := tr.Snapshot()
	if len(snap) != 2 {
		t.Fatalf("snapshot = %v", snap)
	}
	if snap["a"].Suspended || !snap["b"].Suspended {
		t.Fatalf("snapshot suspension flags are wrong: %+v", snap)
	}
	if snap["b"].LastError != "access denied" {
		t.Fatalf("last error = %q", snap["b"].LastError)
	}

	suspended := tr.Suspended()
	if _, ok := suspended["a"]; ok {
		t.Fatal("healthy engine listed as suspended")
	}
	if wait, ok := suspended["b"]; !ok || wait <= 0 {
		t.Fatalf("suspended map = %v", suspended)
	}
}

func TestNilTrackerIsSafe(t *testing.T) {
	var tr *Tracker
	if ok, _ := tr.Allowed("x"); !ok {
		t.Fatal("nil tracker must allow")
	}
	_ = tr.Failure("x", "e")
	tr.Success("x")
	_ = tr.State("x")
	if tr.Snapshot() != nil || tr.Suspended() != nil {
		t.Fatal("nil tracker must return nil maps")
	}
}

func TestConcurrentUse(t *testing.T) {
	tr, _ := newTracker(t, Config{BanTime: time.Second, Threshold: 2})

	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				switch (i + j) % 3 {
				case 0:
					tr.Failure("shared", "timeout")
				case 1:
					tr.Success("shared")
				default:
					tr.Allowed("shared")
					_ = tr.State("shared")
					_ = tr.Suspended()
				}
			}
		}(i)
	}
	wg.Wait()
}
