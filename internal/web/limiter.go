package web

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"metasucherengine/internal/limiter"
)

// limiterExempt lists paths that must keep working while a client is being
// throttled: monitoring, static assets, the search-engine description and the
// pages that explain the block. Throttling /healthz would take the instance out
// of a load balancer; throttling /static would make the block page unreadable.
var limiterExempt = map[string]bool{
	"/healthz":        true,
	"/robots.txt":     true,
	"/opensearch.xml": true,
	// Scraping is exactly what Prometheus does; throttling it would blind the
	// operator during an incident.
	"/metrics": true,
	// The image proxy is a resource endpoint: one results page can request
	// seventy thumbnails, which would burn a client's whole burst at once. It
	// has its own limits (5 MB, 5 s, SSRF checks, cache).
	"/image": true,
	// Minting a token is the escape hatch itself; throttling it would make the
	// hatch impossible to open.
	"/limiter_token": true,
	"/favicon.ico":   true,
	"/about":         true,
	"/preferences":   true,
	"/clear_cookies": true,
}

// limit is the middleware that applies the limiter policy: API key bypass,
// bot heuristics for document requests, then the per-client token bucket.
func (srv *Server) limit(next http.Handler) http.Handler {
	if srv.limiter == nil || !srv.limiter.Enabled() {
		return next
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if limiterExempt[r.URL.Path] || strings.HasPrefix(r.URL.Path, "/static/") {
			next.ServeHTTP(w, r)
			return
		}

		// A configured API key lets its holder through without consuming a
		// token, so monitoring and personal automation never compete with
		// browser traffic.
		if limiter.ValidAPIKey(limiter.APIKeyFromRequest(r), srv.cfg.Server.APIKey) {
			next.ServeHTTP(w, r)
			return
		}

		// A link token is an address-bound passphrase minted by /limiter_token.
		// It buys a bypass rather than a bigger burst: the point is to let a
		// client that already proved it is a browser (or a trusted script) keep
		// working while a scraper shares the same bucket.
		ip := srv.limiter.ClientIP(r)
		if srv.tokens != nil {
			token := r.URL.Query().Get("token")
			if token == "" {
				if cookie, err := r.Cookie("limiter_token"); err == nil {
					token = cookie.Value
				}
			}
			if ok, _ := srv.tokens.Validate(token, ip); ok {
				next.ServeHTTP(w, r)
				return
			}
		}

		// Bot heuristics only apply to rendered pages: a script asking for
		// JSON is a supported client, not an attack.
		if srv.cfg.Server.LimiterBotCheck && limiter.IsDocumentRequest(r) {
			if blocked, reason := limiter.LooksLikeBot(r); blocked {
				srv.limiter.NoteBot()
				srv.writeRateLimited(w, r, limiter.Decision{Reason: "bot", RetryAfter: time.Minute}, reason)
				return
			}
		}

		decision := srv.limiter.Allow(ip)
		writeRateHeaders(w, decision)
		if !decision.Allowed {
			srv.writeRateLimited(w, r, decision, "")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// writeRateHeaders publishes the bucket state. Remaining and Reset follow the
// convention tools already understand (GitHub, Stripe), which is friendlier
// than making every client parse Retry-After.
func writeRateHeaders(w http.ResponseWriter, d limiter.Decision) {
	if d.Limit > 0 {
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(d.Limit))
	}
	w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(maxInt(d.Remaining, 0)))
	if !d.ResetAt.IsZero() {
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(d.ResetAt.Unix(), 10))
	}
}

// writeRateLimited answers 429 in the shape the client asked for: JSON for API
// clients, an HTML page for browsers, always with Retry-After.
func (srv *Server) writeRateLimited(w http.ResponseWriter, r *http.Request, d limiter.Decision, detail string) {
	retry := d.RetryAfter
	if retry < time.Second {
		retry = time.Second
	}
	seconds := int(retry/time.Second) + 1
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	if d.Reason != "" {
		w.Header().Set("X-RateLimit-Reason", d.Reason)
	}

	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	wantsJSON := format == "json" || strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json")

	if wantsJSON {
		srv.writeJSONStatus(w, http.StatusTooManyRequests, map[string]any{
			"error":       "too many requests",
			"reason":      d.Reason,
			"retry_after": seconds,
		})
		return
	}

	message := "Too many requests. Please wait " + strconv.Itoa(seconds) + " second(s) and try again."
	if d.Reason == "bot" {
		message = "This instance serves browser requests only. " + detail
	}
	srv.renderError(w, r, message, http.StatusTooManyRequests)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
