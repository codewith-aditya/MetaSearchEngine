package netx

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// ProxyStrategy decides which proxy a request uses.
type ProxyStrategy string

// Supported strategies.
const (
	// StrategyRoundRobin cycles through the pool in order.
	StrategyRoundRobin ProxyStrategy = "round_robin"
	// StrategyRandom picks uniformly at random.
	StrategyRandom ProxyStrategy = "random"
	// StrategyLeastUsed prefers the proxy with the fewest requests.
	StrategyLeastUsed ProxyStrategy = "least_used"
)

// ParseProxyStrategy validates a strategy name.
func ParseProxyStrategy(raw string) (ProxyStrategy, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "round_robin", "roundrobin", "round-robin":
		return StrategyRoundRobin, nil
	case "random":
		return StrategyRandom, nil
	case "least_used", "least-used", "leastused":
		return StrategyLeastUsed, nil
	}
	return "", fmt.Errorf("netx: unknown proxy strategy %q", raw)
}

// proxyCtxKey carries the per-request proxy override.
type proxyCtxKey struct{}

// WithProxy attaches a proxy to one request. An empty URL means "no override".
func WithProxy(ctx context.Context, proxy *url.URL) context.Context {
	if proxy == nil {
		return ctx
	}
	return context.WithValue(ctx, proxyCtxKey{}, proxy)
}

// ProxyFromContext returns the per-request proxy, if any.
func ProxyFromContext(ctx context.Context) (*url.URL, bool) {
	if ctx == nil {
		return nil, false
	}
	value, ok := ctx.Value(proxyCtxKey{}).(*url.URL)
	if !ok || value == nil {
		return nil, false
	}
	return value, true
}

// proxyFunc is the single Transport.Proxy used by every client: a per-request
// override wins, otherwise the environment (HTTP_PROXY/HTTPS_PROXY/NO_PROXY).
func proxyFunc() func(*http.Request) (*url.URL, error) {
	return func(r *http.Request) (*url.URL, error) {
		if proxy, ok := ProxyFromContext(r.Context()); ok {
			return proxy, nil
		}
		return http.ProxyFromEnvironment(r)
	}
}

// ProxyEntry is one proxy with its health and usage.
type ProxyEntry struct {
	// Raw is the full URL, credentials included. Never log it.
	Raw string
	// Display is the redacted form, safe for logs and /stats.
	Display string
	// Scheme is normalized to "http" or "socks5" (socks5h is a DNS hint, not
	// a separate transport in Go).
	Scheme string

	url *url.URL

	failures  int
	until     time.Time
	requests  int64
	bytes     int64
	lastError string
}

// ProxyStat is the redacted snapshot served by /stats and /metrics.
type ProxyStat struct {
	Display     string  `json:"display"`
	Scheme      string  `json:"scheme"`
	Requests    int64   `json:"requests"`
	Bytes       int64   `json:"bytes"`
	Failures    int     `json:"failures"`
	CoolingDown bool    `json:"cooling_down"`
	CooldownSec float64 `json:"cooldown_seconds,omitempty"`
	LastError   string  `json:"last_error,omitempty"`
}

// ProxyOptions configures a pool.
type ProxyOptions struct {
	Strategy    ProxyStrategy
	Cooldown    time.Duration
	MaxFailures int
	// BudgetBytes stops routing once the pool has spent this many bytes; zero
	// means unlimited.
	BudgetBytes int64
	// Now is injectable for tests.
	Now func() time.Time
}

// ProxyPool is a bounded, health-aware set of proxies. Safe for concurrent use.
type ProxyPool struct {
	opts    ProxyOptions
	mu      sync.Mutex
	entries []*ProxyEntry
	cursor  int
	skipped []string // invalid entries, reported once at start-up
}

// NewProxyPool parses the given proxy URLs. Invalid entries are skipped and
// reported through Skipped(), so a typo degrades to "direct" instead of taking
// the instance down.
func NewProxyPool(rawURLs []string, opts ProxyOptions) *ProxyPool {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Cooldown <= 0 {
		opts.Cooldown = 2 * time.Minute
	}
	if opts.MaxFailures <= 0 {
		opts.MaxFailures = 3
	}
	if opts.Strategy == "" {
		opts.Strategy = StrategyRoundRobin
	}

	pool := &ProxyPool{opts: opts}
	seen := map[string]bool{}
	for _, raw := range rawURLs {
		raw = ExpandProxy(raw)
		if raw == "" || seen[raw] {
			continue
		}
		entry, err := parseProxyEntry(raw)
		if err != nil {
			pool.skipped = append(pool.skipped, DisplayProxy(raw))
			continue
		}
		seen[raw] = true
		pool.entries = append(pool.entries, entry)
	}
	return pool
}

// parseProxyEntry validates one proxy URL.
func parseProxyEntry(raw string) (*ProxyEntry, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if parsed.Host == "" {
		return nil, errors.New("proxy URL has no host")
	}
	scheme := strings.ToLower(parsed.Scheme)
	switch scheme {
	case "http", "https":
		parsed.Scheme = "http"
		scheme = "http"
	case "socks5", "socks5h":
		// Go's transport understands "socks5"; it sends the hostname to the
		// proxy, which is the socks5h behaviour (no local DNS leak).
		parsed.Scheme = "socks5"
		scheme = "socks5"
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q", parsed.Scheme)
	}
	return &ProxyEntry{
		Raw:     parsed.String(),
		Display: DisplayProxy(parsed.String()),
		Scheme:  scheme,
		url:     parsed,
	}, nil
}

// ExpandProxy resolves an "env:NAME" reference and trims the value.
func ExpandProxy(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "env:") {
		return strings.TrimSpace(os.Getenv(strings.TrimPrefix(raw, "env:")))
	}
	return raw
}

// DisplayProxy redacts the credentials of a proxy URL for logs and UI.
func DisplayProxy(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "(invalid proxy)"
	}
	if parsed.User != nil {
		// Build the string by hand: url.String() percent-encodes the mask into
		// %2A%2A%2A, which looks like a broken URL in logs.
		user := parsed.User.Username()
		if user == "" {
			user = "…"
		}
		return parsed.Scheme + "://" + user + ":***@" + parsed.Host + parsed.Path
	}
	return parsed.String()
}

// Len is the number of usable proxies.
func (p *ProxyPool) Len() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.entries)
}

// Skipped lists the entries that failed to parse (already redacted).
func (p *ProxyPool) Skipped() []string {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, len(p.skipped))
	copy(out, p.skipped)
	return out
}

// Pick selects a proxy for one request. A nil result means "go direct".
func (p *ProxyPool) Pick() (*ProxyEntry, *url.URL) {
	if p == nil {
		return nil, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(p.entries) == 0 {
		return nil, nil
	}
	if p.opts.BudgetBytes > 0 && p.totalBytesLocked() >= p.opts.BudgetBytes {
		return nil, nil
	}

	now := p.opts.Now()
	available := make([]*ProxyEntry, 0, len(p.entries))
	for _, entry := range p.entries {
		if now.Before(entry.until) {
			continue
		}
		available = append(available, entry)
	}
	if len(available) == 0 {
		return nil, nil
	}

	var chosen *ProxyEntry
	switch p.opts.Strategy {
	case StrategyRandom:
		index, err := rand.Int(rand.Reader, big.NewInt(int64(len(available))))
		if err != nil {
			chosen = available[0]
		} else {
			chosen = available[int(index.Int64())]
		}
	case StrategyLeastUsed:
		chosen = available[0]
		for _, entry := range available[1:] {
			if entry.requests < chosen.requests {
				chosen = entry
			}
		}
	default: // round robin
		chosen = available[p.cursor%len(available)]
		p.cursor = (p.cursor + 1) % maxInt(len(available), 1)
	}

	chosen.requests++
	return chosen, chosen.url
}

// Report records the outcome of a request that used entry.
func (p *ProxyPool) Report(entry *ProxyEntry, bytes int64, err error) {
	if p == nil || entry == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	entry.bytes += bytes
	if err != nil {
		entry.failures++
		entry.lastError = proxyErrorLabel(err)
		if entry.failures >= p.opts.MaxFailures {
			entry.until = p.opts.Now().Add(p.opts.Cooldown)
			entry.failures = 0
		}
		return
	}
	entry.failures = 0
	entry.lastError = ""
}

// proxyErrorLabel keeps the reason short and free of URLs/credentials.
func proxyErrorLabel(err error) string {
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "timeout"):
		return "timeout"
	case strings.Contains(message, "blocked"), strings.Contains(message, "403"), strings.Contains(message, "429"):
		return "blocked"
	case strings.Contains(message, "proxyconnect"), strings.Contains(message, "socks"), strings.Contains(message, "407"):
		return "proxy error"
	case strings.Contains(message, "refused"):
		return "refused"
	default:
		return "error"
	}
}

// totalBytesLocked sums usage. Caller holds the lock.
func (p *ProxyPool) totalBytesLocked() int64 {
	var total int64
	for _, entry := range p.entries {
		total += entry.bytes
	}
	return total
}

// Snapshot returns the redacted state of every proxy.
func (p *ProxyPool) Snapshot() []ProxyStat {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.opts.Now()
	out := make([]ProxyStat, 0, len(p.entries))
	for _, entry := range p.entries {
		stat := ProxyStat{
			Display:  entry.Display,
			Scheme:   entry.Scheme,
			Requests: entry.requests,
			Bytes:    entry.bytes,
			Failures: entry.failures,
		}
		if now.Before(entry.until) {
			stat.CoolingDown = true
			stat.CooldownSec = entry.until.Sub(now).Seconds()
		}
		if entry.failures > 0 {
			stat.LastError = entry.lastError
		}
		out = append(out, stat)
	}
	return out
}

// BytesUsed is the total traffic that went through the pool.
func (p *ProxyPool) BytesUsed() int64 {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.totalBytesLocked()
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// SingleProxy parses one proxy URL for a per-engine override, expanding an
// "env:NAME" reference and normalising socks5h to the scheme Go understands.
func SingleProxy(raw string) (*url.URL, error) {
	raw = ExpandProxy(raw)
	if raw == "" {
		return nil, nil
	}
	entry, err := parseProxyEntry(raw)
	if err != nil {
		return nil, err
	}
	return entry.url, nil
}
