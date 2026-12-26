package limiter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeClock is a controllable clock, so bucket arithmetic is tested without
// sleeping.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// newLimiter builds a limiter with a fake clock and closes it on cleanup.
func newLimiter(t *testing.T, cfg Config) (*Limiter, *fakeClock) {
	t.Helper()
	cfg.Enabled = true
	l, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	clock := newClock()
	l.SetClock(clock.Now)
	t.Cleanup(l.Close)
	return l, clock
}

func TestDisabledAlwaysAllows(t *testing.T) {
	l, err := New(Config{Enabled: false})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer l.Close()

	if l.Enabled() {
		t.Fatal("limiter reports enabled")
	}
	for i := 0; i < 1000; i++ {
		if d := l.Allow("203.0.113.1"); !d.Allowed {
			t.Fatalf("request %d blocked while disabled", i)
		}
	}
	if stats := l.Snapshot(); stats.Allowed != 0 || stats.Blocked != 0 {
		t.Fatalf("a disabled limiter must not count: %+v", stats)
	}
}

func TestBurstThenRefill(t *testing.T) {
	l, clock := newLimiter(t, Config{Burst: 3, RatePerMinute: 60, WindowMax: 1000})

	for i := 0; i < 3; i++ {
		if d := l.Allow("client"); !d.Allowed {
			t.Fatalf("request %d within burst blocked: %+v", i, d)
		}
	}
	blocked := l.Allow("client")
	if blocked.Allowed {
		t.Fatal("fourth request must be blocked: the burst is exhausted")
	}
	if blocked.Reason != "rate" {
		t.Fatalf("reason = %q, want rate", blocked.Reason)
	}
	if blocked.RetryAfter <= 0 {
		t.Fatalf("RetryAfter = %v, want a positive wait", blocked.RetryAfter)
	}

	// 60/minute is one token per second.
	clock.Advance(1100 * time.Millisecond)
	if d := l.Allow("client"); !d.Allowed {
		t.Fatalf("request after one refill second blocked: %+v", d)
	}
}

func TestClientsAreIndependent(t *testing.T) {
	l, _ := newLimiter(t, Config{Burst: 1, RatePerMinute: 60, WindowMax: 1000})

	if d := l.Allow("a"); !d.Allowed {
		t.Fatal("client a must be allowed once")
	}
	if d := l.Allow("a"); d.Allowed {
		t.Fatal("client a must be blocked on the second request")
	}
	if d := l.Allow("b"); !d.Allowed {
		t.Fatal("client b must have its own bucket")
	}
}

func TestWindowCapLimitsBursts(t *testing.T) {
	// A generous bucket but a hard cap of 2 per minute: the bucket alone would
	// allow 100.
	l, clock := newLimiter(t, Config{
		Burst: 100, RatePerMinute: 600, Window: time.Minute, WindowMax: 2,
	})

	for i := 0; i < 2; i++ {
		if d := l.Allow("client"); !d.Allowed {
			t.Fatalf("request %d blocked too early", i)
		}
	}
	blocked := l.Allow("client")
	if blocked.Allowed {
		t.Fatal("the window cap must reject the third request")
	}
	if blocked.Reason != "window" {
		t.Fatalf("reason = %q, want window", blocked.Reason)
	}

	clock.Advance(61 * time.Second)
	if d := l.Allow("client"); !d.Allowed {
		t.Fatalf("request after the window reset blocked: %+v", d)
	}
}

func TestRetryAfterMatchesRefillRate(t *testing.T) {
	// 6 per minute == one token every 10 seconds.
	l, _ := newLimiter(t, Config{Burst: 1, RatePerMinute: 6, WindowMax: 1000})

	l.Allow("client")
	blocked := l.Allow("client")
	if blocked.Allowed {
		t.Fatal("expected a block")
	}
	if blocked.RetryAfter < 9*time.Second || blocked.RetryAfter > 11*time.Second {
		t.Fatalf("RetryAfter = %v, want about 10s", blocked.RetryAfter)
	}
}

func TestLRUEvictionBoundsMemory(t *testing.T) {
	l, _ := newLimiter(t, Config{Burst: 1, RatePerMinute: 600, MaxClients: 2, WindowMax: 1000})

	l.Allow("first")
	l.Allow("second")
	l.Allow("third") // evicts "first"

	stats := l.Snapshot()
	if stats.Clients != 2 {
		t.Fatalf("clients = %d, want the cap of 2", stats.Clients)
	}
	if stats.Evicted != 1 {
		t.Fatalf("evicted = %d, want 1", stats.Evicted)
	}

	// An evicted client starts fresh: it is allowed again.
	if d := l.Allow("first"); !d.Allowed {
		t.Fatal("an evicted client must start with a new bucket")
	}
}

func TestSweepDropsIdleClients(t *testing.T) {
	l, clock := newLimiter(t, Config{Burst: 10, RatePerMinute: 600, IdleTTL: time.Minute, WindowMax: 1000})

	l.Allow("idle")
	l.Allow("active")
	clock.Advance(2 * time.Minute)
	l.Allow("active")
	l.sweep()

	if stats := l.Snapshot(); stats.Clients != 1 {
		t.Fatalf("clients = %d, want only the active one", stats.Clients)
	}
}

func TestClientIP(t *testing.T) {
	trusted, err := New(Config{Enabled: true, TrustedProxies: []string{"10.0.0.0/8", "127.0.0.1/32"}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer trusted.Close()

	untrusted, err := New(Config{Enabled: true})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer untrusted.Close()

	tests := []struct {
		name    string
		limiter *Limiter
		remote  string
		xff     string
		want    string
	}{
		{"direct peer", trusted, "192.0.2.7:5555", "", "192.0.2.7"},
		{"no proxy configured ignores forwarded header", untrusted, "192.0.2.7:5555", "203.0.113.9", "192.0.2.7"},
		{"trusted proxy forwards the client", trusted, "127.0.0.1:5555", "203.0.113.9", "203.0.113.9"},
		{"spoofed leftmost is ignored behind a proxy", trusted, "127.0.0.1:5555", "1.2.3.4, 203.0.113.9", "203.0.113.9"},
		{"trusted hops are skipped", trusted, "127.0.0.1:5555", "203.0.113.9, 10.0.0.5", "203.0.113.9"},
		{"untrusted peer cannot spoof", trusted, "192.0.2.7:5555", "203.0.113.9", "192.0.2.7"},
		{"malformed entries are skipped", trusted, "127.0.0.1:5555", "garbage, 203.0.113.9", "203.0.113.9"},
		{"ipv6 peer", trusted, "[2001:db8::1]:443", "", "2001:db8::1"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/search?q=x", nil)
			r.RemoteAddr = tc.remote
			if tc.xff != "" {
				r.Header.Set("X-Forwarded-For", tc.xff)
			}
			if got := tc.limiter.ClientIP(r); got != tc.want {
				t.Fatalf("ClientIP = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNewRejectsBadCIDR(t *testing.T) {
	if _, err := New(Config{Enabled: true, TrustedProxies: []string{"not-a-network"}}); err == nil {
		t.Fatal("expected an error for a malformed trusted proxy")
	}
	if _, err := New(Config{Enabled: true, TrustedProxies: []string{"10.0.0.0/8"}}); err != nil {
		t.Fatalf("a valid CIDR must be accepted: %v", err)
	}
}

func TestValidAPIKey(t *testing.T) {
	if ValidAPIKey("", "") {
		t.Fatal("no configured key must never match")
	}
	if ValidAPIKey("anything", "") {
		t.Fatal("an empty configured key must never match")
	}
	if ValidAPIKey("", "secret") {
		t.Fatal("an empty provided key must never match")
	}
	if !ValidAPIKey("secret", "secret") {
		t.Fatal("matching keys must pass")
	}
	if ValidAPIKey("secreu", "secret") {
		t.Fatal("a near match must fail")
	}
	if ValidAPIKey("secret ", "secret") {
		t.Fatal("trailing space must fail")
	}
}

func TestLooksLikeBot(t *testing.T) {
	const chromeUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

	browserHeaders := func(r *http.Request) {
		r.Header.Set("User-Agent", chromeUA)
		r.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
		r.Header.Set("Sec-Fetch-Mode", "navigate")
		r.Header.Set("Upgrade-Insecure-Requests", "1")
	}

	tests := []struct {
		name  string
		setup func(r *http.Request)
		want  bool
	}{
		{"full browser headers", browserHeaders, false},
		{"browser with one header stripped", func(r *http.Request) {
			browserHeaders(r)
			r.Header.Del("Upgrade-Insecure-Requests")
		}, false},
		{"no user agent", func(r *http.Request) {}, true},
		{"curl", func(r *http.Request) { r.Header.Set("User-Agent", "curl/8.5.0") }, true},
		{"python requests", func(r *http.Request) { r.Header.Set("User-Agent", "python-requests/2.31") }, true},
		{"go http client", func(r *http.Request) { r.Header.Set("User-Agent", "Go-http-client/2.0") }, true},
		{"headless chrome", func(r *http.Request) {
			r.Header.Set("User-Agent", "Mozilla/5.0 HeadlessChrome/120.0.0.0")
		}, true},
		{"crawler", func(r *http.Request) {
			r.Header.Set("User-Agent", "Mozilla/5.0 (compatible; Googlebot/2.1)")
		}, true},
		{"browser ua without any other header", func(r *http.Request) {
			r.Header.Set("User-Agent", chromeUA)
		}, true},
		{"browser ua with accept only", func(r *http.Request) {
			r.Header.Set("User-Agent", chromeUA)
			r.Header.Set("Accept", "text/html")
		}, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/search?q=x", nil)
			r.Header = http.Header{}
			tc.setup(r)
			got, reason := LooksLikeBot(r)
			if got != tc.want {
				t.Fatalf("LooksLikeBot = %v (%s), want %v", got, reason, tc.want)
			}
			if got && strings.TrimSpace(reason) == "" {
				t.Fatal("a rejection must explain itself")
			}
		})
	}
}

func TestIsDocumentRequest(t *testing.T) {
	tests := []struct {
		target string
		accept string
		want   bool
	}{
		{"/search?q=x", "", true},
		{"/search?q=x&format=html", "", true},
		{"/search?q=x&format=json", "", false},
		{"/search?q=x&format=csv", "", false},
		{"/search?q=x", "application/json", false},
		{"/search?q=x", "text/html", true},
		// A wildcard Accept is what scripts send; it must be treated as a
		// document so the bot gate still applies.
		{"/search?q=x", "*/*", true},
		{"/search?q=x", "text/csv", false},
		{"/search?q=x", "application/rss+xml", false},
		{"/search?q=x", "text/html,application/xhtml+xml", true},
		{"/search?q=x", "application/json, text/html", true},
	}

	for _, tc := range tests {
		r := httptest.NewRequest(http.MethodGet, tc.target, nil)
		if tc.accept != "" {
			r.Header.Set("Accept", tc.accept)
		}
		if got := IsDocumentRequest(r); got != tc.want {
			t.Errorf("IsDocumentRequest(%q, accept=%q) = %v, want %v", tc.target, tc.accept, got, tc.want)
		}
	}
}

func TestAPIKeyFromRequest(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if got := APIKeyFromRequest(r); got != "" {
		t.Fatalf("APIKeyFromRequest = %q, want empty", got)
	}

	r.Header.Set("X-API-Key", "from-header")
	if got := APIKeyFromRequest(r); got != "from-header" {
		t.Fatalf("got %q", got)
	}

	r.Header.Del("X-API-Key")
	r.Header.Set("Authorization", "Bearer from-bearer")
	if got := APIKeyFromRequest(r); got != "from-bearer" {
		t.Fatalf("got %q", got)
	}

	r.Header.Set("Authorization", "Basic abc")
	if got := APIKeyFromRequest(r); got != "" {
		t.Fatalf("basic auth must not be read as an API key, got %q", got)
	}
}

func TestConcurrentAllowIsBounded(t *testing.T) {
	l, _ := newLimiter(t, Config{Burst: 10, RatePerMinute: 60, WindowMax: 1000, MaxClients: 100})

	const workers = 32
	const perWorker = 25

	var wg sync.WaitGroup
	allowed := make([]int, workers)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				if d := l.Allow("shared-client"); d.Allowed {
					allowed[w]++
				}
			}
		}(w)
	}
	wg.Wait()

	total := 0
	for _, n := range allowed {
		total += n
	}
	// The bucket holds 10 and refills at 1/s; the test runs in milliseconds, so
	// at most a handful of extra tokens can appear. Anything far above the burst
	// means the counter is not being decremented atomically.
	if total > 20 {
		t.Fatalf("%d requests allowed, want at most about the burst of 10", total)
	}
	if stats := l.Snapshot(); stats.Allowed != int64(total) {
		t.Fatalf("stats allowed = %d, want %d", stats.Allowed, total)
	}
}

func TestCloseIsIdempotent(t *testing.T) {
	l, err := New(Config{Enabled: true})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	l.Close()
	l.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := l.Wait(ctx); err != nil {
		t.Fatalf("Wait after Close: %v", err)
	}
}

func TestSnapshotReportsClients(t *testing.T) {
	l, _ := newLimiter(t, Config{Burst: 5, RatePerMinute: 600, WindowMax: 1000})
	l.Allow("a")
	l.Allow("b")

	stats := l.Snapshot()
	if stats.Clients != 2 || stats.Allowed != 2 {
		t.Fatalf("snapshot = %+v", stats)
	}

	l.NoteBot()
	stats = l.Snapshot()
	if stats.Bots != 1 || stats.Blocked != 1 {
		t.Fatalf("bot counters not recorded: %+v", stats)
	}
}
