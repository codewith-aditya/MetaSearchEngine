package web

import (
	"net/http"
	"time"

	"metasucherengine/internal/limiter"
)

// tokenCookieName carries the link token between requests.
const tokenCookieName = "limiter_token"

// handleLimiterToken mints an address-bound passphrase. A client that can
// reach this endpoint already passed the limiter once, so the token is a way to
// keep a legitimate session alive, not a way around the gate.
func (srv *Server) handleLimiterToken(w http.ResponseWriter, r *http.Request) {
	if !srv.limiter.Enabled() || srv.tokens == nil {
		srv.writeJSONStatus(w, http.StatusNotFound, map[string]string{
			"error": "the limiter is disabled on this instance",
		})
		return
	}

	ip := srv.limiter.ClientIP(r)
	token := srv.tokens.Issue(ip)
	if token == "" {
		srv.writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{
			"error": "link tokens are unavailable",
		})
		return
	}

	ttl := srv.tokens.TTL()
	http.SetCookie(w, &http.Cookie{
		Name:     tokenCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(ttl / time.Second),
		HttpOnly: true,
		Secure:   srv.cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
	})

	w.Header().Set("Cache-Control", "no-store")
	srv.writeJSON(w, map[string]any{
		"token":      token,
		"expires_in": int64(ttl / time.Second),
		"bound_to":   limiter.Redact(ip),
	})
}
