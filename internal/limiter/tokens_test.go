package limiter

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// tokenClock is a controllable clock for the token tests. It is deliberately a
// separate type from the one in limiter_test.go: the two files must not depend
// on each other's helpers, and a shared name would be a compile error.
type tokenClock struct {
	mu sync.Mutex
	t  time.Time
}

// tokenEpoch is a whole second, so expiry arithmetic in these tests is exact
// (tokens carry second granularity by design).
var tokenEpoch = time.Unix(1_800_000_000, 0).UTC()

func newTokenClock() *tokenClock { return &tokenClock{t: tokenEpoch} }

func (c *tokenClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *tokenClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// newTestTokenIssuer builds an issuer on a fake clock.
func newTestTokenIssuer(t *testing.T, secret string, ttl time.Duration) (*TokenIssuer, *tokenClock) {
	t.Helper()
	clock := newTokenClock()
	return NewTokenIssuer(secret, ttl, clock.Now), clock
}

// signTokenPayload builds a syntactically valid token for an arbitrary payload.
// It exists so the parser can be tested behind a correct MAC: a malformed
// payload must be rejected on its own merits, not by luck of a broken
// signature.
func signTokenPayload(t *testing.T, secret, payload string) string {
	t.Helper()
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) +
		"." +
		base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// tokenSummary shortens untrusted strings for failure messages, so a fuzz case
// with a megabyte of input does not print a megabyte.
func tokenSummary(s string) string {
	const max = 48
	if len(s) <= max {
		return strconv.Quote(s)
	}
	return strconv.Quote(s[:max]) + fmt.Sprintf("...(%d bytes)", len(s))
}

func TestTokenIssueValidateRoundTrip(t *testing.T) {
	const ttl = time.Hour
	issuer, _ := newTestTokenIssuer(t, "instance-secret", ttl)

	if got := issuer.TTL(); got != ttl {
		t.Fatalf("TTL() = %v, want %v", got, ttl)
	}

	for _, ip := range []string{"203.0.113.7", "127.0.0.1", "::1", "2001:db8::dead:beef"} {
		token := issuer.Issue(ip)
		if token == "" {
			t.Fatalf("Issue(%q) returned an empty token", ip)
		}
		if len(token) > MaxTokenLength {
			t.Fatalf("Issue(%q) produced %d bytes, over the %d limit", ip, len(token), MaxTokenLength)
		}
		ok, remaining := issuer.Validate(token, ip)
		if !ok {
			t.Fatalf("Validate(%q) rejected a freshly issued token", ip)
		}
		if remaining <= 0 || remaining > ttl {
			t.Fatalf("Validate(%q) remaining = %v, want in (0, %v]", ip, remaining, ttl)
		}
		if delta := ttl - remaining; delta < 0 || delta > time.Second {
			t.Fatalf("Validate(%q) remaining = %v, want ~%v", ip, remaining, ttl)
		}

		// Validation is not a one-shot: a token stays usable for its TTL.
		if ok, _ := issuer.Validate(token, ip); !ok {
			t.Fatalf("Validate(%q) rejected the token on the second call", ip)
		}
	}
}

// TestTokenFormat pins the wire format, because the token is a public contract
// (it travels in a URL): two base64url halves, and a payload of
// "<expiry-unix>:<clientIP>".
func TestTokenFormat(t *testing.T) {
	const ttl = 30 * time.Minute
	issuer, clock := newTestTokenIssuer(t, "format-secret", ttl)

	token := issuer.Issue("198.51.100.9")
	if strings.Count(token, ".") != 1 {
		t.Fatalf("token %q must contain exactly one separator", token)
	}
	// Unpadded base64url: no "+", "/" or "=".
	if strings.ContainsAny(token, "+/=") {
		t.Fatalf("token %q is not unpadded base64url", token)
	}

	parts := strings.SplitN(token, ".", 2)
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("payload half is not base64url: %v", err)
	}
	want := strconv.FormatInt(clock.Now().Add(ttl).Unix(), 10) + ":198.51.100.9"
	if string(payload) != want {
		t.Fatalf("payload = %q, want %q", payload, want)
	}

	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("signature half is not base64url: %v", err)
	}
	if len(signature) != sha256.Size {
		t.Fatalf("signature is %d bytes, want %d", len(signature), sha256.Size)
	}
	mac := hmac.New(sha256.New, []byte("format-secret"))
	mac.Write(payload)
	if !hmac.Equal(signature, mac.Sum(nil)) {
		t.Fatal("signature is not HMAC-SHA256(secret, payload)")
	}
}

func TestTokenExpiry(t *testing.T) {
	const ttl = 10 * time.Minute
	issuer, clock := newTestTokenIssuer(t, "expiry-secret", ttl)
	token := issuer.Issue("203.0.113.20")

	// One second before the deadline the token is still good...
	clock.Advance(ttl - time.Second)
	ok, remaining := issuer.Validate(token, "203.0.113.20")
	if !ok {
		t.Fatal("token rejected one second before expiry")
	}
	if remaining != time.Second {
		t.Fatalf("remaining = %v, want 1s", remaining)
	}

	// ... and at the deadline it is not: remaining <= 0 is expiry.
	clock.Advance(time.Second)
	if ok, remaining := issuer.Validate(token, "203.0.113.20"); ok || remaining != 0 {
		t.Fatalf("expired token accepted: ok=%v remaining=%v", ok, remaining)
	}

	// Long after expiry, still rejected (no wraparound, no panic).
	clock.Advance(100 * 365 * 24 * time.Hour)
	if ok, _ := issuer.Validate(token, "203.0.113.20"); ok {
		t.Fatal("token accepted a century after expiry")
	}
}

func TestTokenBindsToClientIP(t *testing.T) {
	issuer, _ := newTestTokenIssuer(t, "binding-secret", time.Hour)
	token := issuer.Issue("203.0.113.30")

	wrong := []string{
		"203.0.113.31", "203.0.113.3", "203.0.113", "203.0.113.30.0",
		" 203.0.113.30", "203.0.113.30 ", "203.0.113.30\n",
		"::ffff:203.0.113.30", "localhost", "203.0.113.30/32",
		"203.0.113.30:443",
		"",
	}
	for _, ip := range wrong {
		if ok, remaining := issuer.Validate(token, ip); ok || remaining != 0 {
			t.Fatalf("token for 203.0.113.30 accepted for %q (ok=%v remaining=%v)", ip, ok, remaining)
		}
	}

	if ok, _ := issuer.Validate(token, "203.0.113.30"); !ok {
		t.Fatal("token rejected for its own address")
	}
}

func TestTokenTamperedPayload(t *testing.T) {
	const ttl = time.Hour
	const ip = "203.0.113.40"
	issuer, clock := newTestTokenIssuer(t, "tamper-secret", ttl)
	token := issuer.Issue(ip)
	parts := strings.SplitN(token, ".", 2)

	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	expiry := strconv.FormatInt(clock.Now().Add(ttl).Unix(), 10)

	// Each variant is a rewrite of the payload with the *original* signature.
	variants := map[string][]byte{
		"later expiry":     []byte(strconv.FormatInt(clock.Now().Add(200*ttl).Unix(), 10) + ":" + ip),
		"earlier expiry":   []byte(strconv.FormatInt(clock.Now().Add(-ttl).Unix(), 10) + ":" + ip),
		"other address":    []byte(expiry + ":203.0.113.41"),
		"address suffix":   []byte(expiry + ":" + ip + " "),
		"first byte flip":  tokenFlipFirst(payload),
		"truncated":        append([]byte{}, payload[:len(payload)-1]...),
		"extended":         append(append([]byte{}, payload...), ' '),
		"prepended":        append([]byte("x"), payload...),
		"expiry separator": []byte(strings.Replace(string(payload), ":", ";", 1)),
	}

	for name, variant := range variants {
		forged := base64.RawURLEncoding.EncodeToString(variant) + "." + parts[1]
		if ok, remaining := issuer.Validate(forged, ip); ok || remaining != 0 {
			t.Fatalf("%s: tampered payload accepted (ok=%v remaining=%v)", name, ok, remaining)
		}
	}

	// The genuine token still works: the loop above worked on copies.
	if ok, _ := issuer.Validate(token, ip); !ok {
		t.Fatal("genuine token rejected after tampering attempts")
	}
}

func TestTokenTamperedSignature(t *testing.T) {
	issuer, _ := newTestTokenIssuer(t, "signature-secret", time.Hour)
	const ip = "203.0.113.50"
	token := issuer.Issue(ip)
	parts := strings.SplitN(token, ".", 2)

	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode signature: %v", err)
	}

	cases := map[string]string{
		"all zero":        base64.RawURLEncoding.EncodeToString(tokenFill(sha256.Size, 0)),
		"all 0xff":        base64.RawURLEncoding.EncodeToString(tokenFill(sha256.Size, 0xff)),
		"truncated":       base64.RawURLEncoding.EncodeToString(signature[:sha256.Size-1]),
		"extended":        base64.RawURLEncoding.EncodeToString(append(append([]byte{}, signature...), 0x00)),
		"first byte off":  base64.RawURLEncoding.EncodeToString(tokenFlipFirst(signature)),
		"reversed":        base64.RawURLEncoding.EncodeToString(tokenReverse(signature)),
		"payload as mac":  base64.RawURLEncoding.EncodeToString([]byte(parts[0])),
		"empty half":      "",
		"empty payload":   "",
		"standard plus":   "+" + parts[1][1:],
		"standard slash":  "/" + parts[1][1:],
		"unicode digits":  strings.Repeat("१", 4),
		"whitespace only": "   ",
	}

	for name, sig := range cases {
		if ok, _ := issuer.Validate(parts[0]+"."+sig, ip); ok {
			t.Fatalf("%s: forged signature accepted", name)
		}
	}

	if ok, _ := issuer.Validate(parts[0]+"."+parts[1], ip); !ok {
		t.Fatal("genuine signature rejected")
	}

	// A signature from a different secret over the same payload.
	mac := hmac.New(sha256.New, []byte("another-secret"))
	mac.Write([]byte(parts[0]))
	foreign := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if ok, _ := issuer.Validate(parts[0]+"."+foreign, ip); ok {
		t.Fatal("signature from a foreign secret accepted")
	}
}

// TestTokenRejectsHostileInput is the fuzz-ish table: 35+ malformed tokens,
// none of which may panic or be accepted.
func TestTokenRejectsHostileInput(t *testing.T) {
	const secret = "hostile-secret"
	const ip = "203.0.113.60"
	issuer, _ := newTestTokenIssuer(t, secret, time.Hour)

	valid := issuer.Issue(ip)
	if valid == "" {
		t.Fatal("Issue returned nothing; the rest of the table is relative to a valid token")
	}
	validParts := strings.SplitN(valid, ".", 2)

	// A correctly signed but long-expired token, so the table covers rejection
	// by clock as well as rejection by shape.
	expired := signTokenPayload(t, secret, "1000000000:"+ip)
	// A correctly signed far-future token: proves the MAC is the only gate and
	// that the table is not rejecting everything indiscriminately.
	future := signTokenPayload(t, secret, strconv.FormatInt(tokenEpoch.Add(10*365*24*time.Hour).Unix(), 10)+":"+ip)

	hostile := map[string]string{
		"empty":                 "",
		"single dot":            ".",
		"two dots":              "..",
		"three parts":           valid + ".extra",
		"no separator":          validParts[0] + validParts[1],
		"leading dot":           "." + valid,
		"trailing dot":          valid + ".",
		"empty payload half":    "." + validParts[1],
		"empty signature half":  validParts[0] + ".",
		"double separator":      validParts[0] + ".." + validParts[1],
		"plain word":            "not-a-token",
		"json":                  `{"ip":"203.0.113.60","exp":9999999999}`,
		"path traversal":        "../../etc/passwd",
		"sql-ish":               "' OR 1=1--",
		"null bytes":            "\x00.\x00",
		"newlines":              valid + "\r\n",
		"space inside":          validParts[0] + " ." + validParts[1],
		"tab":                   "\t." + validParts[1],
		"unicode payload":       "ключ.подпись",
		"bad base64 payload":    "!!!." + validParts[1],
		"bad base64 signature":  validParts[0] + ".???",
		"standard plus":         validParts[0] + ".+" + validParts[1][1:],
		"standard slash":        validParts[0] + "./" + validParts[1][1:],
		"padded payload":        validParts[0] + "=." + validParts[1],
		"padded signature":      validParts[0] + "." + validParts[1] + "==",
		"swapped halves":        validParts[1] + "." + validParts[0],
		"doubled token":         valid + valid,
		"unsigned payload":      base64.RawURLEncoding.EncodeToString([]byte("9999999999:"+ip)) + "." + base64.RawURLEncoding.EncodeToString(tokenFill(sha256.Size, 0)),
		"signature is payload":  base64.RawURLEncoding.EncodeToString([]byte("9999999999:"+ip)) + "." + base64.RawURLEncoding.EncodeToString([]byte("9999999999:"+ip)),
		"expired":               expired,
		"one short of max":      strings.Repeat("A", MaxTokenLength-1),
		"exactly at max":        strings.Repeat("A", MaxTokenLength),
		"one over max":          strings.Repeat("A", MaxTokenLength+1),
		"valid plus junk":       valid + strings.Repeat("A", MaxTokenLength),
		"1 MiB":                 strings.Repeat("A", 1<<20),
		"max dot at end":        strings.Repeat("A", MaxTokenLength-1) + ".",
		"max dot at start":      "." + strings.Repeat("A", MaxTokenLength-1),
		"only separators":       strings.Repeat(".", 64),
		"long signature":        validParts[0] + "." + strings.Repeat("B", 300),
		"long payload":          strings.Repeat("B", 400) + "." + validParts[1],
		"repeated valid halves": strings.Repeat(validParts[0]+".", 20) + validParts[1],
		// Valid alphabet, invalid length: one character cannot decode alone.
		"one char halves":           "A.A",
		"payload not multiple of 4": "AAA." + validParts[1],
		"sig not multiple of 4":     validParts[0] + ".AAA",
		"single char signature":     validParts[0] + ".A",
	}

	for name, token := range hostile {
		if ok, remaining := issuer.Validate(token, ip); ok || remaining != 0 {
			t.Fatalf("%s: hostile token accepted (ok=%v remaining=%v)", name, ok, remaining)
		}
	}

	if ok, remaining := issuer.Validate(future, ip); !ok || remaining <= 0 {
		t.Fatalf("correctly signed far-future token rejected: ok=%v remaining=%v", ok, remaining)
	}
}

func TestTokenUnicodeAndIPv6ClientIP(t *testing.T) {
	issuer, _ := newTestTokenIssuer(t, "unicode-secret", 6*time.Hour)

	cases := []string{
		"::1",
		"2001:db8::1",
		"2001:db8:0:0:0:0:0:1",
		"fe80::1%eth0",
		"10.0.0.1",
		"münchen.example",
		"１００.０.０.１", // full-width digits: never normalised, never matched to ASCII
		"клиент",
		"a",
	}
	issued := make(map[string]string, len(cases))
	for _, ip := range cases {
		token := issuer.Issue(ip)
		if token == "" {
			t.Fatalf("Issue(%q) returned an empty token", ip)
		}
		issued[ip] = token
		if ok, _ := issuer.Validate(token, ip); !ok {
			t.Fatalf("token for %q rejected for its own address", ip)
		}
	}

	// Every token is bound to exactly one byte string: no case folding, no
	// unicode normalisation, no IPv6 canonicalisation.
	for ip, token := range issued {
		for other, otherToken := range issued {
			if other == ip {
				continue
			}
			if ok, _ := issuer.Validate(token, other); ok {
				t.Fatalf("token issued for %q accepted for %q", ip, other)
			}
			if token == otherToken {
				t.Fatalf("tokens for %q and %q are identical", ip, other)
			}
		}
	}
}

func TestTokenSecretRotation(t *testing.T) {
	const ttl = time.Hour
	const ip = "203.0.113.70"

	clock := newTokenClock()
	old := NewTokenIssuer("first-secret", ttl, clock.Now)
	rotated := NewTokenIssuer("second-secret", ttl, clock.Now)

	stale := old.Issue(ip)
	if stale == "" {
		t.Fatal("Issue returned an empty token")
	}
	if ok, _ := old.Validate(stale, ip); !ok {
		t.Fatal("token rejected under the secret that issued it")
	}
	if ok, remaining := rotated.Validate(stale, ip); ok || remaining != 0 {
		t.Fatalf("token issued under the old secret accepted after rotation (ok=%v remaining=%v)", ok, remaining)
	}

	fresh := rotated.Issue(ip)
	if fresh == stale {
		t.Fatal("rotation produced the same token")
	}
	if ok, _ := rotated.Validate(fresh, ip); !ok {
		t.Fatal("token rejected under the secret that issued it (after rotation)")
	}
	if ok, _ := old.Validate(fresh, ip); ok {
		t.Fatal("new token accepted under the old secret")
	}

	// Validation is stateless: the secret is the only state, so going back to
	// the old issuer revives the old token. Rotation is an operator action.
	if ok, _ := old.Validate(stale, ip); !ok {
		t.Fatal("old token rejected by the old issuer; validation must be stateless")
	}

	// No secret at all: never issue, never accept, whatever is presented.
	empty := NewTokenIssuer("", ttl, clock.Now)
	if token := empty.Issue(ip); token != "" {
		t.Fatalf("issuer without a secret minted %q", token)
	}
	if ok, _ := empty.Validate(stale, ip); ok {
		t.Fatal("issuer without a secret accepted a token")
	}
	if ok, _ := empty.Validate(empty.Issue(ip), ip); ok {
		t.Fatal("issuer without a secret accepted an empty token")
	}
}

func TestTokenRemainingAccuracy(t *testing.T) {
	const ttl = 2 * time.Hour
	const ip = "203.0.113.80"
	issuer, clock := newTestTokenIssuer(t, "remaining-secret", ttl)

	token := issuer.Issue(ip)
	if token == "" {
		t.Fatal("Issue returned nothing")
	}

	elapsed := time.Duration(0)
	steps := []time.Duration{0, time.Second, 37 * time.Second, 10 * time.Minute, 30 * time.Minute, 59 * time.Minute}
	for _, step := range steps {
		clock.Advance(step)
		elapsed += step
		ok, remaining := issuer.Validate(token, ip)
		if !ok {
			t.Fatalf("%v into the TTL the token was rejected", elapsed)
		}
		want := ttl - elapsed
		if diff := remaining - want; diff < -time.Second || diff > time.Second {
			t.Fatalf("%v into the TTL remaining = %v, want %v (±1s)", elapsed, remaining, want)
		}
	}

	// Expired: remaining must not go negative, or a caller could mistake the
	// magnitude for permission.
	clock.Advance(ttl)
	if ok, remaining := issuer.Validate(token, ip); ok || remaining != 0 {
		t.Fatalf("expired token: ok=%v remaining=%v, want false/0", ok, remaining)
	}
}

func TestTokenConcurrentUse(t *testing.T) {
	const ttl = time.Hour
	issuer, _ := newTestTokenIssuer(t, "concurrent-secret", ttl)

	const goroutines = 16
	const iterations = 200

	var wg sync.WaitGroup
	errs := make(chan error, goroutines)

	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			ip := fmt.Sprintf("198.51.100.%d", g+1)
			other := fmt.Sprintf("198.51.100.%d", (g+1)%goroutines+1)
			for i := 0; i < iterations; i++ {
				token := issuer.Issue(ip)
				if token == "" {
					errs <- fmt.Errorf("goroutine %d: empty token at iteration %d", g, i)
					return
				}
				if ok, remaining := issuer.Validate(token, ip); !ok || remaining <= 0 {
					errs <- fmt.Errorf("goroutine %d: own token rejected (ok=%v remaining=%v)", g, ok, remaining)
					return
				}
				if ok, _ := issuer.Validate(token, other); ok {
					errs <- fmt.Errorf("goroutine %d: token for %s accepted for %s", g, ip, other)
					return
				}
				if ok, _ := issuer.Validate("garbage."+token, ip); ok {
					errs <- fmt.Errorf("goroutine %d: malformed token accepted", g)
					return
				}
			}
		}(g)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if t.Failed() {
		t.FailNow()
	}

	// The injected clock is read from 16 goroutines; -race covers the rest.
	if got := issuer.TTL(); got != ttl {
		t.Fatalf("TTL() = %v after concurrent use, want %v", got, ttl)
	}
}

func TestTokenZeroValueFailsClosed(t *testing.T) {
	var zero TokenIssuer
	if got := zero.TTL(); got != DefaultTokenTTL {
		t.Fatalf("zero TTL() = %v, want %v", got, DefaultTokenTTL)
	}
	if token := zero.Issue("203.0.113.90"); token != "" {
		t.Fatalf("zero issuer minted %q", token)
	}
	if ok, _ := zero.Validate(signTokenPayload(t, "", "9999999999:203.0.113.90"), "203.0.113.90"); ok {
		t.Fatal("zero issuer accepted a token")
	}

	var nilIssuer *TokenIssuer
	if got := nilIssuer.TTL(); got != 0 {
		t.Fatalf("nil TTL() = %v, want 0", got)
	}
	if token := nilIssuer.Issue("203.0.113.90"); token != "" {
		t.Fatalf("nil issuer minted %q", token)
	}
	if ok, remaining := nilIssuer.Validate("anything.at.all", "203.0.113.90"); ok || remaining != 0 {
		t.Fatalf("nil issuer accepted a token (ok=%v remaining=%v)", ok, remaining)
	}
}

func TestTokenDefaults(t *testing.T) {
	for _, ttl := range []time.Duration{0, -time.Second, -24 * time.Hour} {
		issuer := NewTokenIssuer("default-secret", ttl, nil)
		if got := issuer.TTL(); got != DefaultTokenTTL {
			t.Fatalf("NewTokenIssuer(ttl=%v).TTL() = %v, want %v", ttl, got, DefaultTokenTTL)
		}
	}

	// A nil clock means the wall clock: mint and check immediately.
	issuer := NewTokenIssuer("default-secret", time.Minute, nil)
	token := issuer.Issue("203.0.113.91")
	if token == "" {
		t.Fatal("issuer with the default clock minted nothing")
	}
	ok, remaining := issuer.Validate(token, "203.0.113.91")
	if !ok {
		t.Fatal("issuer with the default clock rejected its own token")
	}
	if remaining <= 0 || remaining > time.Minute {
		t.Fatalf("remaining = %v, want in (0, 1m]", remaining)
	}
}

// TestTokenHandBuiltIssuer covers a struct literal that bypassed the
// constructor: no ttl and no clock must still behave (default lifetime, wall
// clock), so a caller cannot accidentally mint a token with no expiry.
func TestTokenHandBuiltIssuer(t *testing.T) {
	issuer := &TokenIssuer{secret: []byte("hand-built-secret")}
	if got := issuer.TTL(); got != DefaultTokenTTL {
		t.Fatalf("TTL() = %v, want %v", got, DefaultTokenTTL)
	}

	token := issuer.Issue("203.0.113.93")
	if token == "" {
		t.Fatal("hand-built issuer minted nothing")
	}
	ok, remaining := issuer.Validate(token, "203.0.113.93")
	if !ok {
		t.Fatal("hand-built issuer rejected its own token")
	}
	if remaining <= 0 || remaining > DefaultTokenTTL {
		t.Fatalf("remaining = %v, want in (0, %v]", remaining, DefaultTokenTTL)
	}
}

func TestTokenIssueRefusesUnusableInput(t *testing.T) {
	issuer, _ := newTestTokenIssuer(t, "issue-secret", time.Hour)

	// An unbound token would be valid from anywhere, so an unknown address
	// must produce no token at all.
	if token := issuer.Issue(""); token != "" {
		t.Fatalf("Issue(\"\") = %q, want empty", token)
	}

	// An address so long that the token could not validate: refuse to mint
	// rather than hand out a token that is guaranteed to be rejected.
	huge := strings.Repeat("9", 400)
	if token := issuer.Issue(huge); token != "" {
		t.Fatalf("Issue(%d-byte address) = %q, want empty", len(huge), tokenSummary(token))
	}
	if ok, _ := issuer.Validate(issuer.Issue(huge), huge); ok {
		t.Fatal("a token for an over-long address validated")
	}

	// Just inside the limit still works and stays under MaxTokenLength.
	fits := strings.Repeat("1", 300)
	token := issuer.Issue(fits)
	if token == "" {
		t.Fatal("Issue refused a 300-byte address that fits the limit")
	}
	if len(token) > MaxTokenLength {
		t.Fatalf("token is %d bytes, over the %d limit", len(token), MaxTokenLength)
	}
	if ok, _ := issuer.Validate(token, fits); !ok {
		t.Fatal("token for a 300-byte address rejected")
	}
}

// TestTokenPayloadParsing checks structurally broken payloads behind a correct
// MAC: the parser, not the signature, must reject them.
func TestTokenPayloadParsing(t *testing.T) {
	const secret = "payload-secret"
	const ip = "203.0.113.92"
	issuer, _ := newTestTokenIssuer(t, secret, time.Hour)

	bad := []string{
		"",
		"no-colon-at-all",
		":",
		":" + ip,
		"9999999999:",
		"0:" + ip,
		"-1:" + ip,
		"notanumber:" + ip,
		"9999999999.5:" + ip,
		" 9999999999:" + ip,
		"999999999999999999999999999:" + ip, // overflow
		"9999999999::" + ip,                 // parses, but binds different bytes
	}
	for _, payload := range bad {
		token := signTokenPayload(t, secret, payload)
		if ok, remaining := issuer.Validate(token, ip); ok || remaining != 0 {
			t.Fatalf("payload %q accepted (ok=%v remaining=%v)", payload, ok, remaining)
		}
	}

	// The parser is the inverse of the renderer for legitimate payloads,
	// including IPv6 addresses whose colons must survive the round trip.
	good := signTokenPayload(t, secret, "9999999999:2001:db8::1")
	if ok, remaining := issuer.Validate(good, "2001:db8::1"); !ok || remaining <= 0 {
		t.Fatalf("IPv6 payload rejected: ok=%v remaining=%v", ok, remaining)
	}
}

// FuzzTokenValidate runs its seed corpus as part of the normal test run and
// under `go test -fuzz`: Validate and Issue must never panic, whatever arrives.
func FuzzTokenValidate(f *testing.F) {
	clock := newTokenClock()
	issuer := NewTokenIssuer("fuzz-secret", time.Hour, clock.Now)
	valid := issuer.Issue("203.0.113.99")

	f.Add(valid, "203.0.113.99")
	f.Add(valid, "203.0.113.98")
	f.Add("", "")
	f.Add(".", ".")
	f.Add("a.b", "")
	f.Add(strings.Repeat("A", MaxTokenLength+1), "203.0.113.99")
	f.Add("MTgwMDAwMDAwMDo:203.0.113.99", "203.0.113.99")
	f.Add(valid, "")

	f.Fuzz(func(t *testing.T, token, ip string) {
		ok, remaining := issuer.Validate(token, ip)
		if ok {
			if remaining <= 0 {
				t.Fatalf("accepted %s with remaining %v", tokenSummary(token), remaining)
			}
			if len(token) > MaxTokenLength {
				t.Fatalf("accepted an over-long token (%d bytes)", len(token))
			}
		} else if remaining != 0 {
			t.Fatalf("rejected %s but reported remaining %v", tokenSummary(token), remaining)
		}

		issued := issuer.Issue(ip)
		if issued == "" {
			return
		}
		if len(issued) > MaxTokenLength {
			t.Fatalf("Issue(%d-byte ip) = %d-byte token, over the limit", len(ip), len(issued))
		}
		if ok, remaining := issuer.Validate(issued, ip); !ok || remaining <= 0 {
			t.Fatalf("Issue minted a token its own issuer rejects (ip=%s)", tokenSummary(ip))
		}
	})
}

// tokenFill builds n copies of b, for signature fixtures.
func tokenFill(n int, b byte) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return out
}

func tokenFlipFirst(b []byte) []byte {
	out := append([]byte{}, b...)
	if len(out) > 0 {
		out[0] ^= 0xff
	}
	return out
}

func tokenReverse(b []byte) []byte {
	out := append([]byte{}, b...)
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}
