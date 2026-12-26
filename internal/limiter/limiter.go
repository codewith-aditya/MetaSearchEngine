// Package limiter protects a public instance from runaway clients: search
// engines are expensive, so an unprotected endpoint is both a privacy and an
// availability problem.
//
// It combines two independent gates:
//
//   - a per-client token bucket (burst + refill rate) that bounds how fast one
//     address can search;
//   - optional bot heuristics that reject clients which do not look like a
//     browser at all.
//
// The state is bounded on purpose: a map of every address that ever visited
// would be a memory exhaustion vector, so clients are evicted least-recently
// used once MaxClients is reached and dropped when idle for IdleTTL.
//
// The package holds no HTTP knowledge beyond reading headers, which keeps it
// testable and lets the web layer decide the response shape.
package limiter

import (
	"container/list"
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Defaults applied when a value is left at zero.
const (
	DefaultBurst         = 30
	DefaultRatePerMinute = 60
	DefaultWindow        = time.Minute
	DefaultWindowMax     = 60
	DefaultMaxClients    = 10_000
	DefaultIdleTTL       = 10 * time.Minute
	DefaultCleanupPeriod = 2 * time.Minute
)

// Config is the limiter policy. Zero values mean "use the default", so a
// caller only sets what it cares about.
type Config struct {
	// Enabled turns the whole gate on.
	Enabled bool
	// Burst is the number of requests a client may make back to back.
	Burst int
	// RatePerMinute is the sustained refill rate.
	RatePerMinute int
	// Window and WindowMax add a hard cap per window on top of the bucket, so
	// a burst cannot be repeated by waiting a moment.
	Window    time.Duration
	WindowMax int
	// MaxClients bounds memory; the least recently used client is evicted.
	MaxClients int
	// IdleTTL drops clients that have not been seen for that long.
	IdleTTL time.Duration
	// CleanupPeriod is how often the janitor sweeps idle clients.
	CleanupPeriod time.Duration
	// TrustedProxies lists CIDR ranges whose X-Forwarded-For header is
	// believed. Empty means the header is ignored entirely, which is the safe
	// default: a client can set any header, but not its socket address.
	TrustedProxies []string
	// APIKey, when set, lets a client bypass the limiter with X-API-Key or
	// Authorization: Bearer.
	APIKey string
	// BotDetection enables the browser-likeness heuristics.
	BotDetection bool
}

// withDefaults fills zero values.
func (c Config) withDefaults() Config {
	if c.Burst <= 0 {
		c.Burst = DefaultBurst
	}
	if c.RatePerMinute <= 0 {
		c.RatePerMinute = DefaultRatePerMinute
	}
	if c.Window <= 0 {
		c.Window = DefaultWindow
	}
	if c.WindowMax <= 0 {
		c.WindowMax = DefaultWindowMax
	}
	if c.MaxClients <= 0 {
		c.MaxClients = DefaultMaxClients
	}
	if c.IdleTTL <= 0 {
		c.IdleTTL = DefaultIdleTTL
	}
	if c.CleanupPeriod <= 0 {
		c.CleanupPeriod = DefaultCleanupPeriod
	}
	return c
}

// Decision is the outcome of one check.
type Decision struct {
	// Allowed reports whether the request may proceed.
	Allowed bool
	// Reason is "" when allowed, otherwise "rate", "window" or "bot".
	Reason string
	// RetryAfter is how long the client should wait; zero when allowed.
	RetryAfter time.Duration
	// Limit is the burst size, for X-RateLimit-Limit.
	Limit int
	// Remaining is the number of tokens left, for X-RateLimit-Remaining.
	Remaining int
	// ResetAt is when the bucket is full again.
	ResetAt time.Time
}

// Stats are the counters exposed on /stats.
type Stats struct {
	Clients int   `json:"clients"`
	Allowed int64 `json:"allowed"`
	Blocked int64 `json:"blocked"`
	Bots    int64 `json:"bots"`
	Evicted int64 `json:"evicted"`
}

// client is the per-address bucket.
type client struct {
	tokens      float64
	lastRefill  time.Time
	windowStart time.Time
	windowCount int
	lastSeen    time.Time
	elem        *list.Element
}

// Limiter is safe for concurrent use.
type Limiter struct {
	cfg     Config
	proxies []*net.IPNet

	now func() time.Time

	mu      sync.Mutex
	clients map[string]*client
	lru     *list.List
	stats   Stats

	stopOnce sync.Once
	stop     chan struct{}
	done     chan struct{}
}

// New validates the configuration and starts the janitor. A returned error
// means the policy itself is broken (a malformed CIDR, for instance), which
// should stop start-up rather than silently weaken protection.
func New(cfg Config) (*Limiter, error) {
	cfg = cfg.withDefaults()

	proxies := make([]*net.IPNet, 0, len(cfg.TrustedProxies))
	for _, raw := range cfg.TrustedProxies {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		_, network, err := net.ParseCIDR(raw)
		if err != nil {
			return nil, &ConfigError{Value: raw, Err: err}
		}
		proxies = append(proxies, network)
	}

	l := &Limiter{
		cfg:     cfg,
		proxies: proxies,
		now:     time.Now,
		clients: make(map[string]*client),
		lru:     list.New(),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	go l.janitor()
	return l, nil
}

// ConfigError reports an invalid limiter setting.
type ConfigError struct {
	Value string
	Err   error
}

func (e *ConfigError) Error() string {
	return "limiter: invalid trusted proxy " + quote(e.Value) + ": " + e.Err.Error()
}

// Unwrap exposes the underlying parse error.
func (e *ConfigError) Unwrap() error { return e.Err }

func quote(s string) string { return `"` + s + `"` }

// Enabled reports whether the gate is active.
func (l *Limiter) Enabled() bool { return l != nil && l.cfg.Enabled }

// Config returns the effective policy.
func (l *Limiter) Config() Config {
	if l == nil {
		return Config{}
	}
	return l.cfg
}

// Close stops the janitor. Safe to call more than once.
func (l *Limiter) Close() {
	if l == nil {
		return
	}
	l.stopOnce.Do(func() {
		close(l.stop)
		<-l.done
	})
}

// janitor drops idle clients so memory follows traffic, not history.
func (l *Limiter) janitor() {
	defer close(l.done)
	ticker := time.NewTicker(l.cfg.CleanupPeriod)
	defer ticker.Stop()

	for {
		select {
		case <-l.stop:
			return
		case <-ticker.C:
			l.sweep()
		}
	}
}

// sweep removes clients idle beyond IdleTTL.
func (l *Limiter) sweep() {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	cutoff := now.Add(-l.cfg.IdleTTL)
	for key, c := range l.clients {
		if c.lastSeen.Before(cutoff) {
			l.removeLocked(key, c)
		}
	}
}

// removeLocked drops a client. Caller holds the lock.
func (l *Limiter) removeLocked(key string, c *client) {
	if c.elem != nil {
		l.lru.Remove(c.elem)
		c.elem = nil
	}
	delete(l.clients, key)
}

// Allow checks one request for the given client key (usually an IP address).
func (l *Limiter) Allow(key string) Decision {
	if l == nil || !l.cfg.Enabled {
		return Decision{Allowed: true}
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	c, ok := l.clients[key]
	if !ok {
		c = &client{
			tokens:      float64(l.cfg.Burst),
			lastRefill:  now,
			windowStart: now,
			lastSeen:    now,
		}
		l.clients[key] = c
		c.elem = l.lru.PushFront(key)
		l.evictLocked()
	} else {
		c.lastSeen = now
		l.lru.MoveToFront(c.elem)
	}

	// Refill: tokens accrue at RatePerMinute, capped at Burst.
	elapsed := now.Sub(c.lastRefill).Seconds()
	if elapsed > 0 {
		refill := elapsed * (float64(l.cfg.RatePerMinute) / 60.0)
		c.tokens += refill
		if c.tokens > float64(l.cfg.Burst) {
			c.tokens = float64(l.cfg.Burst)
		}
		c.lastRefill = now
	}

	// Hard window cap on top of the bucket.
	if now.Sub(c.windowStart) >= l.cfg.Window {
		c.windowStart = now
		c.windowCount = 0
	}

	decision := Decision{
		Limit:     l.cfg.Burst,
		Remaining: int(c.tokens),
		ResetAt:   now.Add(time.Duration(float64(time.Minute) * float64(l.cfg.Burst) / float64(l.cfg.RatePerMinute))),
	}

	if c.windowCount >= l.cfg.WindowMax {
		decision.Allowed = false
		decision.Reason = "window"
		decision.RetryAfter = c.windowStart.Add(l.cfg.Window).Sub(now)
		l.stats.Blocked++
		return decision
	}

	if c.tokens < 1 {
		decision.Allowed = false
		decision.Reason = "rate"
		// Time until one token is available.
		needed := (1 - c.tokens) / (float64(l.cfg.RatePerMinute) / 60.0)
		decision.RetryAfter = time.Duration(needed * float64(time.Second))
		l.stats.Blocked++
		return decision
	}

	c.tokens--
	c.windowCount++
	decision.Allowed = true
	decision.Remaining = int(c.tokens)
	l.stats.Allowed++
	return decision
}

// evictLocked keeps the map bounded. Caller holds the lock.
func (l *Limiter) evictLocked() {
	for len(l.clients) > l.cfg.MaxClients {
		back := l.lru.Back()
		if back == nil {
			return
		}
		key, _ := back.Value.(string)
		if victim, ok := l.clients[key]; ok {
			l.removeLocked(key, victim)
		} else {
			l.lru.Remove(back)
		}
		l.stats.Evicted++
	}
}

// NoteBot counts a request rejected by the bot heuristics. It is separate from
// Allow because bot rejection happens before the bucket is consulted.
func (l *Limiter) NoteBot() {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.stats.Bots++
	l.stats.Blocked++
	l.mu.Unlock()
}

// Snapshot returns the counters, with the live client count.
func (l *Limiter) Snapshot() Stats {
	if l == nil {
		return Stats{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.stats
	out.Clients = len(l.clients)
	return out
}

// ClientIP resolves the address to limit. X-Forwarded-For is only consulted
// when the direct peer is a trusted proxy, and the chain is walked from the
// right, skipping trusted hops: the leftmost value is attacker controlled.
func (l *Limiter) ClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	remote := hostOnly(r.RemoteAddr)
	if l == nil || len(l.proxies) == 0 {
		return remote
	}
	if !l.trusted(remote) {
		return remote
	}

	header := r.Header.Get("X-Forwarded-For")
	if header == "" {
		return remote
	}
	parts := strings.Split(header, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		candidate := hostOnly(strings.TrimSpace(parts[i]))
		if candidate == "" {
			continue
		}
		if l.trusted(candidate) {
			continue
		}
		return candidate
	}
	return remote
}

// trusted reports whether ip is inside a configured proxy range.
func (l *Limiter) trusted(ip string) bool {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return false
	}
	for _, network := range l.proxies {
		if network.Contains(parsed) {
			return true
		}
	}
	return false
}

// hostOnly strips the port from an address.
func hostOnly(address string) string {
	if host, _, err := net.SplitHostPort(address); err == nil {
		return host
	}
	return strings.Trim(address, "[]")
}

// ValidAPIKey compares keys in constant time. An empty configured key never
// matches, so "no key configured" cannot be satisfied by sending nothing.
func ValidAPIKey(provided, configured string) bool {
	if configured == "" || provided == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(configured)) == 1
}

// StartJanitor is exposed for tests that need deterministic sweeping; callers
// normally rely on New.
func (l *Limiter) StartJanitor() { go l.janitor() }

// SetClock replaces the clock. Tests use it; it must be called before the
// first request.
func (l *Limiter) SetClock(now func() time.Time) {
	if l == nil || now == nil {
		return
	}
	l.mu.Lock()
	l.now = now
	l.mu.Unlock()
}

// Wait blocks until the janitor has stopped, for a graceful shutdown.
func (l *Limiter) Wait(ctx context.Context) error {
	if l == nil {
		return nil
	}
	select {
	case <-l.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
