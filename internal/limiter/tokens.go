package limiter

// Link tokens: SearXNG's "limiter passphrase" mechanism.
//
// A token bucket alone cannot tell an operator's browser from a scraper that
// keeps its rate under the limit, and it cannot be tightened without locking
// real users out. SearXNG solves this by handing a short-lived signed token to
// a client that has shown it is a browser, and treating a request that carries
// a valid token as proof of human traffic. This file is that mechanism, with
// one addition: the token is bound to the client address, so a token leaked in
// a shared URL is useless from anywhere else.
//
// The construction is deliberately boring — HMAC-SHA256 over a plain-text
// payload, base64url-encoded, no JSON and no parser:
//
//	token   = base64url(payload) "." base64url(hmacSHA256(payload))
//	payload = "<expiry-unix>:<client-ip>"
//
// Nothing in the token is secret (the expiry is readable by anyone), and
// nothing in it needs to be: the MAC makes both fields unforgeable, and the
// expiry is checked against the injected clock rather than against a database.
// That means no state, no Redis — consistent with the rest of this package,
// where every counter is in-process.
//
// The zero value and a nil *TokenIssuer are both safe to use: they never issue
// and never accept, so a misconfigured deployment fails closed instead of
// panicking on the request path.

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"strconv"
	"time"
)

const (
	// MaxTokenLength bounds what Validate will look at. A token is short by
	// construction (~80 bytes for an IPv4 client), so anything longer is
	// either an attack or a bug; refusing it before any decoding keeps the
	// cost of hostile input constant.
	MaxTokenLength = 512

	// DefaultTokenTTL is the lifetime used when NewTokenIssuer is handed a
	// non-positive ttl. A token that never expires would be a permanent
	// bypass for whoever obtains one, so "no lifetime given" means "the
	// default lifetime", never "forever".
	DefaultTokenTTL = 24 * time.Hour

	// tokenSeparator splits the two base64url halves.
	tokenSeparator = "."
)

// TokenIssuer mints and checks link tokens. It is immutable once built and
// therefore safe for concurrent use without a lock: rotating the secret means
// building a new issuer, which is also how a rotation invalidates every token
// issued under the old secret.
type TokenIssuer struct {
	// secret keys the MAC. Empty means "not configured": Issue returns "" and
	// Validate rejects everything, so a deployment without a secret cannot
	// hand out tokens that any client could forge.
	secret []byte
	ttl    time.Duration
	// now is the clock; tests inject it so expiry is exercised without
	// sleeping. Never mutated after construction, hence no synchronisation.
	now func() time.Time
}

// NewTokenIssuer builds an issuer.
//
// secret comes from server.secret_key (see config.ResolveSecretKey). A ttl of
// zero or less selects DefaultTokenTTL; a nil clock selects the wall clock.
func NewTokenIssuer(secret string, ttl time.Duration, now func() time.Time) *TokenIssuer {
	if ttl <= 0 {
		ttl = DefaultTokenTTL
	}
	if now == nil {
		now = time.Now
	}
	return &TokenIssuer{
		secret: []byte(secret),
		ttl:    ttl,
		now:    now,
	}
}

// TTL is the lifetime this issuer grants, after defaults are applied.
func (i *TokenIssuer) TTL() time.Duration {
	if i == nil {
		return 0
	}
	return i.lifetime()
}

// lifetime applies the default to a zero value that was not built by
// NewTokenIssuer.
func (i *TokenIssuer) lifetime() time.Duration {
	if i.ttl > 0 {
		return i.ttl
	}
	return DefaultTokenTTL
}

// clock reads the injected clock, tolerating a struct literal with no clock.
func (i *TokenIssuer) clock() time.Time {
	if i.now != nil {
		return i.now()
	}
	return time.Now()
}

// Issue mints a token for clientIP, valid for the issuer's TTL.
//
// It returns "" in three cases, all of which mean "do not hand this out":
// no secret configured (a token nobody can verify is worse than none), an
// empty clientIP (an unbound token defeats the point of the binding), and a
// clientIP so long that the resulting token would exceed MaxTokenLength and be
// rejected by Validate anyway.
func (i *TokenIssuer) Issue(clientIP string) string {
	if i == nil || len(i.secret) == 0 || clientIP == "" {
		return ""
	}

	payload := tokenPayload(i.clock().Add(i.lifetime()), clientIP)
	token := base64.RawURLEncoding.EncodeToString(payload) +
		tokenSeparator +
		base64.RawURLEncoding.EncodeToString(tokenMAC(i.secret, payload))
	if len(token) > MaxTokenLength {
		return ""
	}
	return token
}

// Validate checks a token against the client address and the issuer's clock.
//
// It reports ok=false for every rejection — malformed, over-long, wrong shape,
// bad signature, wrong address, expired — and leaves remaining at zero, so a
// caller cannot mistake the fraction of a TTL left for permission to proceed.
// A nil issuer, an issuer without a secret and an empty client address all fail
// closed rather than guess. On success remaining is how long the token stays
// usable.
//
// The comparisons are constant time. That is defence in depth rather than a
// requirement here: the MAC gates every other field, so an attacker cannot step
// past it to probe the address comparison.
func (i *TokenIssuer) Validate(token, clientIP string) (ok bool, remaining time.Duration) {
	if i == nil || len(i.secret) == 0 {
		return false, 0
	}
	if len(token) == 0 || len(token) > MaxTokenLength || clientIP == "" {
		return false, 0
	}

	// Exactly two non-empty halves, both canonical base64url.
	payloadPart, signaturePart, ok := splitToken(token)
	if !ok {
		return false, 0
	}

	payload, err := base64.RawURLEncoding.DecodeString(payloadPart)
	if err != nil {
		return false, 0
	}
	signature, err := base64.RawURLEncoding.DecodeString(signaturePart)
	if err != nil {
		return false, 0
	}
	// A short or long signature is rejected before the MAC comparison, which
	// would otherwise cost a full SHA-256 round for every hostile request.
	if len(signature) != sha256.Size {
		return false, 0
	}
	if subtle.ConstantTimeCompare(signature, tokenMAC(i.secret, payload)) != 1 {
		return false, 0
	}

	expiry, boundIP, ok := parseTokenPayload(payload)
	if !ok {
		return false, 0
	}
	// Byte-exact binding: no trimming, no case folding, no net.ParseIP
	// normalisation. The address arrives from Limiter.ClientIP, and a token
	// minted for "1.2.3.4" must not be usable by "1.2.3.4 " or "::ffff:1.2.3.4".
	if subtle.ConstantTimeCompare([]byte(boundIP), []byte(clientIP)) != 1 {
		return false, 0
	}

	left := time.Unix(expiry, 0).Sub(i.clock())
	if left <= 0 {
		return false, 0
	}
	return true, left
}

// splitToken cuts the token at its single separator and checks the alphabet.
//
// The alphabet check is explicit rather than delegated to the decoder, because
// encoding/base64 silently skips \r and \n: without this pass a token with a
// trailing newline would decode to a perfectly valid value, and a token that
// travels in a URL, a cookie and a header should have exactly one spelling.
// '=', '+' and '/' are rejected for the same reason — one canonical form only.
func splitToken(token string) (payload, signature string, ok bool) {
	dot := -1
	for idx := 0; idx < len(token); idx++ {
		c := token[idx]
		switch {
		case c == '.':
			if dot >= 0 {
				return "", "", false
			}
			dot = idx
		case isBase64URLByte(c):
		default:
			return "", "", false
		}
	}
	if dot <= 0 || dot == len(token)-1 {
		return "", "", false
	}
	return token[:dot], token[dot+1:], true
}

// isBase64URLByte reports whether c belongs to the unpadded base64url alphabet.
func isBase64URLByte(c byte) bool {
	switch {
	case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		return true
	case c == '-', c == '_':
		return true
	default:
		return false
	}
}

// tokenPayload renders the signed portion: "<expiry-unix>:<clientIP>".
//
// The expiry is a whole second on purpose — a token is not a timer, and second
// granularity keeps the payload short and the clock-injection tests exact. The
// address is appended verbatim so the round trip is lossless even for IPv6,
// whose colons are unambiguous because the expiry never contains one and the
// payload is split at the first colon only.
func tokenPayload(expiry time.Time, clientIP string) []byte {
	buf := make([]byte, 0, 24+len(clientIP))
	buf = strconv.AppendInt(buf, expiry.Unix(), 10)
	buf = append(buf, ':')
	buf = append(buf, clientIP...)
	return buf
}

// parseTokenPayload is the inverse of tokenPayload. It rejects a payload with
// no colon, an empty address, a non-numeric or non-positive expiry.
func parseTokenPayload(payload []byte) (expiry int64, clientIP string, ok bool) {
	colon := bytes.IndexByte(payload, ':')
	if colon <= 0 || colon == len(payload)-1 {
		return 0, "", false
	}
	expiry, err := strconv.ParseInt(string(payload[:colon]), 10, 64)
	if err != nil || expiry <= 0 {
		return 0, "", false
	}
	return expiry, string(payload[colon+1:]), true
}

// tokenMAC is HMAC-SHA256(secret, payload).
func tokenMAC(secret, payload []byte) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write(payload)
	return mac.Sum(nil)
}

// Redact hides the host part of an address for display, so a diagnostic
// response never echoes a full IP back to the caller.
func Redact(ip string) string {
	if ip == "" {
		return ""
	}
	// Keep only the /24 or /64 shape: enough to debug, not enough to track.
	if i := lastSeparator(ip); i > 0 {
		return ip[:i] + "…"
	}
	return "…"
}

func lastSeparator(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '.' || s[i] == ':' {
			return i
		}
	}
	return 0
}
