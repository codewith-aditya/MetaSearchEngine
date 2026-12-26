package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"metasucherengine/internal/config"
)

// TestLimiterTokenDisabled ensures the endpoint is not a way to probe a
// limiter that is switched off.
func TestLimiterTokenDisabled(t *testing.T) {
	h := newLimiterHandler(t, func(cfg *config.Config) {
		cfg.Server.Limiter = false
	})

	rec := request(t, h, http.MethodGet, "/limiter_token", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

// TestLimiterTokenBypassesBucket is the contract: a client holding a fresh
// token bound to its address is not throttled.
func TestLimiterTokenBypassesBucket(t *testing.T) {
	h := newLimiterHandler(t, func(cfg *config.Config) {
		cfg.Server.Limiter = true
		cfg.Server.LimiterBurst = 1
		cfg.Server.LimiterRate = 1
		cfg.Server.LimiterBotCheck = false
	})

	const ip = "203.0.113.60:1111"

	rec := limitedRequest(t, h, http.MethodGet, "/limiter_token", ip, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("token status = %d", rec.Code)
	}

	var payload struct {
		Token     string `json:"token"`
		ExpiresIn int64  `json:"expires_in"`
		BoundTo   string `json:"bound_to"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("token payload is not JSON: %v", err)
	}
	if payload.Token == "" || payload.ExpiresIn <= 0 {
		t.Fatalf("payload = %+v", payload)
	}
	if payload.BoundTo == "" || len(payload.BoundTo) > 12 {
		t.Fatalf("bound_to should be redacted, got %q", payload.BoundTo)
	}

	// Burn the single token.
	if got := limitedRequest(t, h, http.MethodGet, "/search?q=x", ip, nil); got.Code != http.StatusOK {
		t.Fatalf("first request = %d", got.Code)
	}
	if got := limitedRequest(t, h, http.MethodGet, "/search?q=x", ip, nil); got.Code != http.StatusTooManyRequests {
		t.Fatalf("second request = %d, want 429", got.Code)
	}

	// The same request with the token passes.
	withToken := "/search?q=x&token=" + url.QueryEscape(payload.Token)
	if got := limitedRequest(t, h, http.MethodGet, withToken, ip, nil); got.Code != http.StatusOK {
		t.Fatalf("token request = %d, want 200", got.Code)
	}

	// The cookie form works too.
	if got := limitedRequest(t, h, http.MethodGet, "/search?q=x", ip,
		map[string]string{"Cookie": tokenCookieName + "=" + payload.Token}); got.Code != http.StatusOK {
		t.Fatalf("cookie token request = %d, want 200", got.Code)
	}
}

// TestLimiterTokenIsBoundToAddress proves a leaked token is useless elsewhere.
func TestLimiterTokenIsBoundToAddress(t *testing.T) {
	h := newLimiterHandler(t, func(cfg *config.Config) {
		cfg.Server.Limiter = true
		cfg.Server.LimiterBurst = 1
		cfg.Server.LimiterRate = 1
		cfg.Server.LimiterBotCheck = false
	})

	const owner = "203.0.113.70:1111"
	const thief = "198.51.100.70:2222"

	rec := limitedRequest(t, h, http.MethodGet, "/limiter_token", owner, nil)
	var payload struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("token payload: %v", err)
	}

	// Exhaust the thief's bucket first.
	limitedRequest(t, h, http.MethodGet, "/search?q=x", thief, nil)
	if got := limitedRequest(t, h, http.MethodGet, "/search?q=x", thief, nil); got.Code != http.StatusTooManyRequests {
		t.Fatalf("thief pre-check = %d, want 429", got.Code)
	}

	// A token minted for another address must not help.
	withToken := "/search?q=x&token=" + url.QueryEscape(payload.Token)
	if got := limitedRequest(t, h, http.MethodGet, withToken, thief, nil); got.Code != http.StatusTooManyRequests {
		t.Fatalf("stolen token = %d, want 429", got.Code)
	}
}

// TestLimiterTokenRejectsGarbage keeps hostile input cheap.
func TestLimiterTokenRejectsGarbage(t *testing.T) {
	h := newLimiterHandler(t, func(cfg *config.Config) {
		cfg.Server.Limiter = true
		cfg.Server.LimiterBurst = 1
		cfg.Server.LimiterRate = 1
		cfg.Server.LimiterBotCheck = false
	})

	const ip = "203.0.113.80:1111"
	limitedRequest(t, h, http.MethodGet, "/search?q=x", ip, nil)

	for _, token := range []string{"", "garbage", "a.b", "AAAA.BBBB", "%00"} {
		target := "/search?q=x"
		if token != "" {
			target += "?token=" + url.QueryEscape(token)
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.RemoteAddr = ip
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("token %q -> %d, want 429", token, rec.Code)
		}
	}
}
