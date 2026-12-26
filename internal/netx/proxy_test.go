package netx

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"metasucherengine/internal/config"
)

// testClock drives cooldown logic without sleeping.
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func newTestClock() *testClock {
	return &testClock{t: time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func TestProxyPoolRotation(t *testing.T) {
	pool := NewProxyPool([]string{
		"http://u:p@proxy-a.test:3128",
		"socks5h://u:p@proxy-b.test:1080",
	}, ProxyOptions{Now: newTestClock().Now})

	if pool.Len() != 2 {
		t.Fatalf("Len = %d, want 2", pool.Len())
	}

	var displays []string
	for i := 0; i < 4; i++ {
		entry, proxyURL := pool.Pick()
		if entry == nil || proxyURL == nil {
			t.Fatalf("pick %d returned nil", i)
		}
		displays = append(displays, entry.Display)
	}
	if displays[0] != displays[2] || displays[1] != displays[3] || displays[0] == displays[1] {
		t.Fatalf("round robin order = %v", displays)
	}
	for _, display := range displays {
		if !strings.Contains(display, "***") {
			t.Fatalf("display must be redacted: %q", display)
		}
	}
}

func TestProxyPoolCooldown(t *testing.T) {
	clock := newTestClock()
	pool := NewProxyPool([]string{"http://u:p@a.test:3128", "http://u:p@b.test:3128"}, ProxyOptions{
		Strategy:    StrategyRoundRobin,
		Cooldown:    time.Minute,
		MaxFailures: 2,
		Now:         clock.Now,
	})

	sick, _ := pool.Pick()
	pool.Report(sick, 10, io.ErrUnexpectedEOF)
	pool.Report(sick, 10, io.ErrUnexpectedEOF) // reaches MaxFailures

	for i := 0; i < 6; i++ {
		next, _ := pool.Pick()
		if next == nil {
			t.Fatal("the healthy proxy must stay usable")
		}
		if next.Display == sick.Display {
			t.Fatalf("cooling proxy was picked: %s", next.Display)
		}
	}

	clock.Advance(2 * time.Minute)
	seen := map[string]bool{}
	for i := 0; i < 4; i++ {
		next, _ := pool.Pick()
		seen[next.Display] = true
	}
	if !seen[sick.Display] {
		t.Fatal("cooldown did not expire")
	}
}

func TestProxyPoolBudgetStopsRouting(t *testing.T) {
	pool := NewProxyPool([]string{"http://u:p@a.test:3128"}, ProxyOptions{
		BudgetBytes: 100,
		Now:         newTestClock().Now,
	})

	entry, _ := pool.Pick()
	if entry == nil {
		t.Fatal("expected a proxy")
	}
	pool.Report(entry, 100, nil)

	if entry, _ := pool.Pick(); entry != nil {
		t.Fatal("budget exhausted: pick must return nil")
	}
	if used := pool.BytesUsed(); used != 100 {
		t.Fatalf("BytesUsed = %d, want 100", used)
	}
}

func TestProxyPoolRejectsInvalid(t *testing.T) {
	pool := NewProxyPool([]string{
		"http://u:p@ok.test:3128",
		"ftp://bad.test:21",
		"not a url",
		"",
	}, ProxyOptions{Now: newTestClock().Now})

	if pool.Len() != 1 {
		t.Fatalf("Len = %d, want 1 usable proxy", pool.Len())
	}
	skipped := pool.Skipped()
	if len(skipped) != 2 {
		t.Fatalf("skipped = %v, want 2", skipped)
	}
	for _, entry := range skipped {
		if strings.Contains(entry, "u:p") {
			t.Fatalf("skipped entry leaked credentials: %q", entry)
		}
	}
}

func TestProxySchemeNormalisation(t *testing.T) {
	pool := NewProxyPool([]string{"socks5h://user:pass@gw.test:1080"}, ProxyOptions{Now: newTestClock().Now})
	entry, proxyURL := pool.Pick()
	if entry == nil {
		t.Fatal("expected a proxy")
	}
	if entry.Scheme != "socks5" || proxyURL.Scheme != "socks5" {
		t.Fatalf("scheme = %q / %q, want socks5", entry.Scheme, proxyURL.Scheme)
	}
	if entry.Display != "socks5://user:***@gw.test:1080" {
		t.Fatalf("display = %q", entry.Display)
	}
}

func TestDisplayProxyRedacts(t *testing.T) {
	got := DisplayProxy("http://res-us-sid-123:super-secret@gw.example.com:443")
	if strings.Contains(got, "super-secret") || !strings.Contains(got, "***") {
		t.Fatalf("DisplayProxy leaked the password: %q", got)
	}
	if DisplayProxy("not a url") != "(invalid proxy)" {
		t.Fatal("invalid input must not be echoed back")
	}
}

func TestExpandProxyEnv(t *testing.T) {
	t.Setenv("METASUCHERENGINE_TEST_PROXY", "http://env.test:3128")
	if got := ExpandProxy("env:METASUCHERENGINE_TEST_PROXY"); got != "http://env.test:3128" {
		t.Fatalf("ExpandProxy = %q", got)
	}
	if got := ExpandProxy("env:METASUCHERENGINE_MISSING_PROXY"); got != "" {
		t.Fatalf("missing env must expand to empty, got %q", got)
	}
	if got := ExpandProxy("  http://direct.test:1  "); got != "http://direct.test:1" {
		t.Fatalf("ExpandProxy should trim, got %q", got)
	}
}

func TestParseProxyStrategy(t *testing.T) {
	for _, raw := range []string{"", "round_robin", "RANDOM", "least-used"} {
		if _, err := ParseProxyStrategy(raw); err != nil {
			t.Fatalf("ParseProxyStrategy(%q): %v", raw, err)
		}
	}
	if _, err := ParseProxyStrategy("magic"); err == nil {
		t.Fatal("unknown strategy must fail")
	}
}

// startConnectProxy runs a minimal HTTP CONNECT proxy and records the targets
// it was asked to reach.
func startConnectProxy(t *testing.T) (string, *sync.Map) {
	t.Helper()
	targets := &sync.Map{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "connect only", http.StatusMethodNotAllowed)
			return
		}
		targets.Store(r.Host, true)

		upstream, err := net.DialTimeout("tcp", r.Host, 5*time.Second)
		if err != nil {
			http.Error(w, "dial failed", http.StatusBadGateway)
			return
		}
		defer upstream.Close()

		hijacker, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		client, _, err := hijacker.Hijack()
		if err != nil {
			return
		}
		defer client.Close()

		_, _ = io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n")
		go func() { _, _ = io.Copy(upstream, client) }()
		_, _ = io.Copy(client, upstream)
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://"), targets
}

func TestClientUsesPerRequestProxy(t *testing.T) {
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "through the proxy")
	}))
	t.Cleanup(target.Close)

	proxyAddr, targets := startConnectProxy(t)

	opts := config.Default().Outgoing
	verify := false
	opts.Verify = &verify
	client := NewClient(opts)

	proxyURL, err := SingleProxy("http://user:pass@" + proxyAddr)
	if err != nil {
		t.Fatalf("SingleProxy: %v", err)
	}

	var reported atomic.Int64
	req := NewRequest(http.MethodGet, target.URL)
	req.Proxy = proxyURL
	req.ProxyReport = func(bytes int64, err error) {
		if err == nil {
			reported.Add(bytes)
		}
	}

	resp, err := client.Do(context.Background(), req)
	if err != nil {
		t.Fatalf("Do through proxy: %v", err)
	}
	if !strings.Contains(resp.Text(), "through the proxy") {
		t.Fatalf("body = %q", resp.Text())
	}

	host := strings.TrimPrefix(target.URL, "https://")
	if _, ok := targets.Load(host); !ok {
		t.Fatalf("proxy was not asked for %q", host)
	}
	if reported.Load() == 0 {
		t.Fatal("ProxyReport was not called with the body size")
	}
}

func TestClientDirectWithoutProxy(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "direct")
	}))
	t.Cleanup(target.Close)

	client := NewClient(config.Default().Outgoing)
	resp, err := client.Do(context.Background(), NewRequest(http.MethodGet, target.URL))
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if resp.Text() != "direct" {
		t.Fatalf("body = %q", resp.Text())
	}
}

func TestProxySnapshotRedactsAndReports(t *testing.T) {
	pool := NewProxyPool([]string{"http://u:p@a.test:3128"}, ProxyOptions{
		MaxFailures: 1,
		Cooldown:    time.Minute,
		Now:         newTestClock().Now,
	})
	entry, _ := pool.Pick()
	pool.Report(entry, 42, io.ErrClosedPipe)

	stats := pool.Snapshot()
	if len(stats) != 1 {
		t.Fatalf("snapshot = %v", stats)
	}
	if stats[0].Requests != 1 || stats[0].Bytes != 42 || !stats[0].CoolingDown {
		t.Fatalf("stat = %+v", stats[0])
	}
	if strings.Contains(stats[0].Display, ":p@") {
		t.Fatalf("snapshot leaked credentials: %+v", stats[0])
	}
}

func TestNilProxyPoolIsSafe(t *testing.T) {
	var pool *ProxyPool
	if entry, proxyURL := pool.Pick(); entry != nil || proxyURL != nil {
		t.Fatalf("nil pool must not pick: %v %v", entry, proxyURL)
	}
	if pool.Len() != 0 || pool.BytesUsed() != 0 || pool.Snapshot() != nil || pool.Skipped() != nil {
		t.Fatal("nil pool accessors must be zero values")
	}
	pool.Report(nil, 0, nil)
}
