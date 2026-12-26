package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
	"metasucherengine/internal/search"
)

// newLimiterHandler builds a server with the limiter configured by mutate.
func newLimiterHandler(t *testing.T, mutate func(*config.Config)) http.Handler {
	t.Helper()

	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "https://example.test/one|Alpha|snippet\n")
	}))
	t.Cleanup(endpoint.Close)

	cfg := config.Default()
	cfg.Server.SecretKey = prefsTestSecret
	cfg.Engines = []config.EngineConfig{{
		Name:       "fake",
		Engine:     webFakeEngineKey,
		Shortcut:   "fk",
		Categories: []string{models.CategoryGeneral},
		Extra:      map[string]any{"url": endpoint.URL + "/results"},
	}}
	if mutate != nil {
		mutate(cfg)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}

	searcher, err := search.New(cfg, nil)
	if err != nil {
		t.Fatalf("searcher: %v", err)
	}
	srv, err := New(cfg, searcher, nil)
	if err != nil {
		t.Fatalf("server: %v", err)
	}
	t.Cleanup(srv.Close)
	return srv.Handler()
}

// limitedRequest performs a request with an explicit peer address, which is
// what per-client limiting keys on.
func limitedRequest(t *testing.T, h http.Handler, method, target, remote string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	if remote != "" {
		req.RemoteAddr = remote
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// browserUA is a realistic header set, used where bot detection is enabled.
var browserUA = map[string]string{
	"User-Agent":                "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
	"Accept":                    "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
	"Accept-Language":           "en-US,en;q=0.9",
	"Sec-Fetch-Mode":            "navigate",
	"Upgrade-Insecure-Requests": "1",
}

func TestLimiterBlocksAfterBurst(t *testing.T) {
	h := newLimiterHandler(t, func(cfg *config.Config) {
		cfg.Server.Limiter = true
		cfg.Server.LimiterBurst = 2
		cfg.Server.LimiterRate = 1
		cfg.Server.LimiterBotCheck = false
	})

	for i := 0; i < 2; i++ {
		rec := limitedRequest(t, h, http.MethodGet, "/search?q=golang", "203.0.113.1:1111", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d status = %d, want 200", i, rec.Code)
		}
		if got := rec.Header().Get("X-RateLimit-Limit"); got != "2" {
			t.Fatalf("X-RateLimit-Limit = %q, want 2", got)
		}
	}

	rec := limitedRequest(t, h, http.MethodGet, "/search?q=golang", "203.0.113.1:1111", nil)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", rec.Code)
	}
	if retry := rec.Header().Get("Retry-After"); retry == "" || retry == "0" {
		t.Fatalf("Retry-After = %q, want a positive number of seconds", retry)
	}
	if reason := rec.Header().Get("X-RateLimit-Reason"); reason != "rate" {
		t.Fatalf("X-RateLimit-Reason = %q, want rate", reason)
	}
	if !strings.Contains(rec.Body.String(), "Too many requests") {
		t.Fatalf("body does not explain the block: %q", rec.Body.String()[:min(120, rec.Body.Len())])
	}

	// A different client is not affected.
	other := limitedRequest(t, h, http.MethodGet, "/search?q=golang", "198.51.100.7:2222", nil)
	if other.Code != http.StatusOK {
		t.Fatalf("a different client was blocked: %d", other.Code)
	}
}

func TestLimiterBlocksWithJSONForAPIClients(t *testing.T) {
	h := newLimiterHandler(t, func(cfg *config.Config) {
		cfg.Server.Limiter = true
		cfg.Server.LimiterBurst = 1
		cfg.Server.LimiterRate = 1
		cfg.Server.LimiterBotCheck = false
	})

	limitedRequest(t, h, http.MethodGet, "/search?q=x&format=json", "203.0.113.5:1111", nil)
	rec := limitedRequest(t, h, http.MethodGet, "/search?q=x&format=json", "203.0.113.5:1111", nil)

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want JSON", ct)
	}

	var payload struct {
		Error      string `json:"error"`
		Reason     string `json:"reason"`
		RetryAfter int    `json:"retry_after"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("body is not JSON: %v (%q)", err, rec.Body.String())
	}
	if payload.Error != "too many requests" || payload.Reason != "rate" || payload.RetryAfter <= 0 {
		t.Fatalf("payload = %+v", payload)
	}
}

func TestLimiterExemptPathsStayReachable(t *testing.T) {
	h := newLimiterHandler(t, func(cfg *config.Config) {
		cfg.Server.Limiter = true
		cfg.Server.LimiterBurst = 1
		cfg.Server.LimiterRate = 1
		cfg.Server.LimiterBotCheck = false
	})

	for _, target := range []string{"/healthz", "/robots.txt", "/static/style.css", "/about", "/preferences", "/opensearch.xml"} {
		for i := 0; i < 5; i++ {
			rec := limitedRequest(t, h, http.MethodGet, target, "203.0.113.9:1111", nil)
			if rec.Code >= 500 || rec.Code == http.StatusTooManyRequests {
				t.Fatalf("%s was throttled or failed: %d", target, rec.Code)
			}
		}
	}
}

func TestLimiterAPIKeyBypass(t *testing.T) {
	h := newLimiterHandler(t, func(cfg *config.Config) {
		cfg.Server.Limiter = true
		cfg.Server.LimiterBurst = 1
		cfg.Server.LimiterRate = 1
		cfg.Server.LimiterBotCheck = false
		cfg.Server.APIKey = "top-secret"
	})

	for i := 0; i < 5; i++ {
		rec := limitedRequest(t, h, http.MethodGet, "/search?q=x", "203.0.113.20:1111",
			map[string]string{"X-API-Key": "top-secret"})
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d with a valid API key got %d", i, rec.Code)
		}
	}

	// Bearer works too.
	rec := limitedRequest(t, h, http.MethodGet, "/search?q=x", "203.0.113.21:1111",
		map[string]string{"Authorization": "Bearer top-secret"})
	if rec.Code != http.StatusOK {
		t.Fatalf("bearer key got %d", rec.Code)
	}

	// A wrong key is treated as no key at all: the bucket applies.
	limitedRequest(t, h, http.MethodGet, "/search?q=x", "203.0.113.22:1111",
		map[string]string{"X-API-Key": "wrong"})
	rec = limitedRequest(t, h, http.MethodGet, "/search?q=x", "203.0.113.22:1111",
		map[string]string{"X-API-Key": "wrong"})
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("an invalid key must not bypass the limiter, got %d", rec.Code)
	}
}

func TestLimiterBotCheckOnlyForDocuments(t *testing.T) {
	h := newLimiterHandler(t, func(cfg *config.Config) {
		cfg.Server.Limiter = true
		cfg.Server.LimiterBurst = 50
		cfg.Server.LimiterRate = 60
		cfg.Server.LimiterBotCheck = true
	})

	bot := map[string]string{"User-Agent": "curl/8.5.0"}

	rec := limitedRequest(t, h, http.MethodGet, "/search?q=golang", "203.0.113.30:1111", bot)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("a curl user agent got %d, want 429", rec.Code)
	}
	if reason := rec.Header().Get("X-RateLimit-Reason"); reason != "bot" {
		t.Fatalf("reason = %q, want bot", reason)
	}

	// The same automation asking for JSON is a supported client.
	rec = limitedRequest(t, h, http.MethodGet, "/search?q=golang&format=json", "203.0.113.30:1111", bot)
	if rec.Code != http.StatusOK {
		t.Fatalf("JSON API access with a tool user agent got %d", rec.Code)
	}

	// And a browser passes.
	rec = limitedRequest(t, h, http.MethodGet, "/search?q=golang", "203.0.113.31:1111", browserUA)
	if rec.Code != http.StatusOK {
		t.Fatalf("a browser got %d", rec.Code)
	}
}

func TestLimiterTrustsForwardedForOnlyBehindProxy(t *testing.T) {
	// Without trusted proxies the header is ignored: both requests share the
	// socket address, so the second is blocked.
	plain := newLimiterHandler(t, func(cfg *config.Config) {
		cfg.Server.Limiter = true
		cfg.Server.LimiterBurst = 1
		cfg.Server.LimiterRate = 1
		cfg.Server.LimiterBotCheck = false
	})
	limitedRequest(t, plain, http.MethodGet, "/search?q=x", "127.0.0.1:1111",
		map[string]string{"X-Forwarded-For": "203.0.113.40"})
	rec := limitedRequest(t, plain, http.MethodGet, "/search?q=x", "127.0.0.1:1111",
		map[string]string{"X-Forwarded-For": "203.0.113.41"})
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("an untrusted X-Forwarded-For must not create a separate bucket: %d", rec.Code)
	}

	// With the proxy trusted, each forwarded client gets its own bucket.
	proxied := newLimiterHandler(t, func(cfg *config.Config) {
		cfg.Server.Limiter = true
		cfg.Server.LimiterBurst = 1
		cfg.Server.LimiterRate = 1
		cfg.Server.LimiterBotCheck = false
		cfg.Server.TrustedProxies = []string{"127.0.0.0/8"}
	})
	first := limitedRequest(t, proxied, http.MethodGet, "/search?q=x", "127.0.0.1:1111",
		map[string]string{"X-Forwarded-For": "203.0.113.40"})
	second := limitedRequest(t, proxied, http.MethodGet, "/search?q=x", "127.0.0.1:1111",
		map[string]string{"X-Forwarded-For": "203.0.113.41"})
	if first.Code != http.StatusOK || second.Code != http.StatusOK {
		t.Fatalf("forwarded clients must be limited separately: %d, %d", first.Code, second.Code)
	}
	repeat := limitedRequest(t, proxied, http.MethodGet, "/search?q=x", "127.0.0.1:1111",
		map[string]string{"X-Forwarded-For": "203.0.113.40"})
	if repeat.Code != http.StatusTooManyRequests {
		t.Fatalf("the same forwarded client must be throttled: %d", repeat.Code)
	}
}

func TestLimiterCountersInStats(t *testing.T) {
	h := newLimiterHandler(t, func(cfg *config.Config) {
		cfg.Server.Limiter = true
		cfg.Server.LimiterBurst = 2
		cfg.Server.LimiterRate = 1
		cfg.Server.LimiterBotCheck = false
	})

	limitedRequest(t, h, http.MethodGet, "/search?q=x", "203.0.113.50:1111", nil)
	limitedRequest(t, h, http.MethodGet, "/search?q=x", "203.0.113.50:1111", nil)
	limitedRequest(t, h, http.MethodGet, "/search?q=x", "203.0.113.50:1111", nil)

	// /stats is itself limited, so read it from a fresh client.
	rec := limitedRequest(t, h, http.MethodGet, "/stats", "203.0.113.51:1111", nil)
	var payload struct {
		Limiter struct {
			Clients int   `json:"clients"`
			Allowed int64 `json:"allowed"`
			Blocked int64 `json:"blocked"`
		} `json:"limiter"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("stats is not JSON: %v", err)
	}
	// Three searches were allowed, the third was blocked, and the /stats read
	// itself consumed a token from its own bucket.
	if payload.Limiter.Blocked != 1 {
		t.Fatalf("blocked = %d, want 1", payload.Limiter.Blocked)
	}
	if payload.Limiter.Allowed < 2 {
		t.Fatalf("allowed = %d, want at least the two successful searches", payload.Limiter.Allowed)
	}
	if payload.Limiter.Clients < 2 {
		t.Fatalf("clients = %d, want the two addresses seen", payload.Limiter.Clients)
	}
}

func TestLimiterInvalidCIDRStopsStartup(t *testing.T) {
	cfg := config.Default()
	cfg.Server.TrustedProxies = []string{"nonsense"}
	if err := cfg.Validate(); err == nil {
		t.Fatal("a malformed trusted proxy must fail validation")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
