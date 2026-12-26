package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"metasucherengine/internal/config"
)

// TestImageProxyDisabled covers the default: the proxy is off, so the route
// must not be a way to make the instance fetch arbitrary URLs.
func TestImageProxyDisabled(t *testing.T) {
	h := newPrefsHandler(t)

	rec := request(t, h, http.MethodGet, "/image?url=https%3A%2F%2Fexample.com%2Fa.png", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 when image_proxy is off", rec.Code)
	}
}

// TestImageProxyRejectsBadURL covers the validation that happens before any
// network call.
func TestImageProxyRejectsBadURL(t *testing.T) {
	h := newLimiterHandler(t, func(cfg *config.Config) {
		cfg.Server.ImageProxy = true
	})

	tests := []struct {
		name   string
		target string
		want   int
	}{
		{"missing url", "/image", http.StatusBadRequest},
		{"file scheme", "/image?url=file%3A%2F%2F%2Fetc%2Fpasswd", http.StatusBadRequest},
		{"javascript scheme", "/image?url=javascript%3Aalert(1)", http.StatusBadRequest},
		{"credentials in url", "/image?url=http%3A%2F%2Fuser%3Apass%40example.com%2Fa.png", http.StatusBadRequest},
		// Loopback is refused by the SSRF rules, not by URL syntax.
		{"loopback", "/image?url=http%3A%2F%2F127.0.0.1%3A9%2Fa.png", http.StatusForbidden},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := request(t, h, http.MethodGet, tc.target, nil)
			if rec.Code != tc.want {
				t.Fatalf("%s: status = %d, want %d (body %q)", tc.name, rec.Code, tc.want, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "root:") {
				t.Fatal("file contents leaked into the response")
			}
		})
	}
}

// TestImageProxyJSONErrors checks the machine readable shape.
func TestImageProxyJSONErrors(t *testing.T) {
	h := newLimiterHandler(t, func(cfg *config.Config) {
		cfg.Server.ImageProxy = true
	})

	rec := request(t, h, http.MethodGet, "/image?url=file%3A%2F%2F%2Fetc%2Fpasswd",
		map[string]string{"Accept": "application/json"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	var payload map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("error body is not JSON: %v (%q)", err, rec.Body.String())
	}
	if payload["error"] == "" {
		t.Fatalf("error payload = %v", payload)
	}
}

// TestImageProxyIsNotRateLimited guards the decision that thumbnails do not
// consume a client's search burst: a results page can request dozens.
func TestImageProxyIsNotRateLimited(t *testing.T) {
	h := newLimiterHandler(t, func(cfg *config.Config) {
		cfg.Server.ImageProxy = true
		cfg.Server.Limiter = true
		cfg.Server.LimiterBurst = 1
		cfg.Server.LimiterRate = 1
		cfg.Server.LimiterBotCheck = false
	})

	for i := 0; i < 5; i++ {
		rec := request(t, h, http.MethodGet, "/image?url=http%3A%2F%2F127.0.0.1%3A9%2Fa.png", nil)
		if rec.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d was rate limited; /image must be exempt", i)
		}
	}
}
