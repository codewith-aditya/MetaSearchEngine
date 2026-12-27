package netx

// Browser TLS impersonation.
//
// Engines fingerprint the TLS handshake: crypto/tls sends a ClientHello no
// browser ever sends, so a fresh Go process is easy to spot before the first
// byte of HTML is parsed. This file keeps the entire netx contract — one
// pooled transport, shared cookie jar, the same timeouts, transparent gzip,
// the same 8 MiB body cap and the same error classification — and replaces
// only the handshake with a uTLS preset that reproduces a real browser's
// ClientHello (cipher order, extensions, curves, GREASE, ALPS, ALPN).
//
// netx.NewClient is untouched: impersonation is opt-in per client.
//
// Two limits are deliberate and written down rather than hidden: with an HTTP
// proxy, the hop to the proxy uses the impersonated hello but net/http TLSes the
// CONNECT tunnel to the target itself with crypto/tls, and the HTTP/2 layer
// stays net/http's, so h2 SETTINGS and frame order are Go's, not Chrome's. The
// TLS fingerprint (JA3/JA4, the thing bot walls actually hash) is the browser's,
// measured against https://tls.peet.ws — see tls_test.go.

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"time"

	utls "github.com/refraction-networking/utls"

	"metasucherengine/internal/config"
)

// impersonationHandshakeTimeout mirrors the TLSHandshakeTimeout NewClient puts
// on *http.Transport. net/http does not apply that field to a custom dialer, so
// the dialer has to enforce the same ceiling itself.
const impersonationHandshakeTimeout = 6 * time.Second

// Profile selects the browser whose TLS fingerprint is imitated.
type Profile string

const (
	// ProfileNone keeps crypto/tls: no impersonation, exactly NewClient.
	ProfileNone Profile = "none"
	// ProfileChrome imitates a recent Chrome (utls.HelloChrome_Auto).
	ProfileChrome Profile = "chrome"
	// ProfileFirefox imitates Firefox (utls.HelloFirefox_Auto).
	ProfileFirefox Profile = "firefox"
	// ProfileSafari imitates Safari (utls.HelloSafari_Auto).
	ProfileSafari Profile = "safari"
	// ProfileEdge imitates Edge (utls.HelloEdge_Auto; uTLS maps that to its
	// Chromium-85 Edge preset, so it fingerprints older than the other
	// profiles — prefer ProfileChrome unless an Edge UA is required).
	ProfileEdge Profile = "edge"
	// ProfileRandom picks one of the four verified presets at random per client.
	// It deliberately does not use uTLS's HelloRandomized*: those can build a
	// curve list Go refuses ("CurvePreferences includes unsupported curve"),
	// which made the profile fail intermittently on Linux.
	// (utls.HelloRandomizedALPN). Fingerprints are not stable by design.
	ProfileRandom Profile = "random"
)

// ParseProfile maps the outgoing.impersonate setting onto a Profile. The empty
// string and "none" both mean "no impersonation". Matching is
// case-insensitive and ignores surrounding spaces.
func ParseProfile(s string) (Profile, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", string(ProfileNone):
		return ProfileNone, nil
	case string(ProfileChrome):
		return ProfileChrome, nil
	case string(ProfileFirefox):
		return ProfileFirefox, nil
	case string(ProfileSafari):
		return ProfileSafari, nil
	case string(ProfileEdge):
		return ProfileEdge, nil
	case string(ProfileRandom):
		return ProfileRandom, nil
	}
	return ProfileNone, fmt.Errorf("unknown impersonation profile %q: want chrome, firefox, safari, edge, random or empty", s)
}

// helloPreset returns the uTLS presets that back the profile and whether the
// profile impersonates at all.
func (p Profile) helloPreset() (utls.ClientHelloID, bool) {
	switch p {
	case ProfileChrome:
		return utls.HelloChrome_Auto, true
	case ProfileFirefox:
		return utls.HelloFirefox_Auto, true
	case ProfileSafari:
		return utls.HelloSafari_Auto, true
	case ProfileEdge:
		return utls.HelloEdge_Auto, true
	case ProfileRandom:
		// Resolved before this point; kept for exhaustiveness.
		return utls.HelloChrome_Auto, true
	}
	return utls.ClientHelloID{}, false
}

// profilePool is what ProfileRandom chooses from: every preset here is a real
// browser fingerprint that Go and uTLS both support.
var profilePool = []Profile{ProfileChrome, ProfileFirefox, ProfileSafari, ProfileEdge}

// resolve turns ProfileRandom into one concrete preset, so the TLS hello and
// the User-Agent always describe the same browser.
func (p Profile) resolve() Profile {
	if p != ProfileRandom {
		return p
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(profilePool))))
	if err != nil {
		return ProfileChrome
	}
	return profilePool[n.Int64()]
}

// UserAgent returns a user agent that belongs to the profile's browser family,
// so a request is never a Chrome handshake with a Firefox header. It returns ""
// for ProfileNone and ProfileRandom, where the caller keeps its own pool.
//
// The versions are pinned to the uTLS presets behind them (Chrome 133,
// Firefox 120, Safari 16, Edge 85); bump both together.
func (p Profile) UserAgent() string {
	switch p {
	case ProfileChrome:
		return "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36"
	case ProfileFirefox:
		return "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:120.0) Gecko/20100101 Firefox/120.0"
	case ProfileSafari:
		return "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/16.0 Safari/605.1.15"
	case ProfileEdge:
		return "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/85.0.4183.121 Safari/537.36 Edg/85.0.564.68"
	}
	return ""
}

// NewImpersonatingClient builds a client that behaves exactly like NewClient
// but performs the TLS handshake with uTLS using the preset behind profile.
//
// An empty, unknown or disabled profile falls back to NewClient, so a bad
// settings value degrades to "no impersonation" instead of failing to start.
func NewImpersonatingClient(opts config.Outgoing, profile Profile) *Client {
	if parsed, err := ParseProfile(string(profile)); err == nil {
		profile = parsed
	}
	profile = profile.resolve()
	// Resolve first: the UA must describe the preset actually used, and
	// ProfileRandom has no UA of its own.
	profileUA := profile.UserAgent()
	preset, ok := profile.helloPreset()
	if !ok {
		return NewClient(opts)
	}

	jar, _ := cookiejar.New(nil)

	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}

	perHost := opts.PoolMaxSize
	if perHost <= 0 {
		perHost = 20
	}
	pool := opts.PoolConnections
	if pool <= 0 {
		pool = 100
	}

	verify := true
	if opts.Verify != nil {
		verify = *opts.Verify
	}

	// Every preset offers ALPN ["h2", "http/1.1"]. net/http only drives HTTP/2
	// over a custom DialTLSContext connection when HTTP/2 is enabled on the
	// transport, and a server that answered "h2" cannot be talked to in
	// HTTP/1.1 — so when the settings disable HTTP/2 the offer is narrowed to
	// http/1.1 and the server falls back cleanly. HelloRandomizedALPN builds its
	// ALPN list inside the handshake, where it cannot be narrowed; that profile
	// therefore keeps HTTP/2 available.
	enableHTTP2 := opts.EnableHTTP2
	alpn := []string{"h2", "http/1.1"}
	if !enableHTTP2 {
		alpn = []string{"http/1.1"}
	}

	transport := &http.Transport{
		Proxy:                 proxyFunc(),
		DialContext:           dialer.DialContext,
		DialTLSContext:        impersonatingDialer(dialer, preset, alpn, verify),
		ForceAttemptHTTP2:     enableHTTP2,
		MaxIdleConns:          pool,
		MaxIdleConnsPerHost:   perHost,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   impersonationHandshakeTimeout,
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: time.Duration(opts.MaxRequestTimeout * float64(time.Second)),
		// Used only for the hop net/http owns: with a proxy it TLSes the CONNECT
		// tunnel to the target with crypto/tls, so verification must follow
		// Verify exactly like NewClient.
		TLSClientConfig: &tls.Config{InsecureSkipVerify: !verify}, //nolint:gosec // opt-in, same as NewClient
	}

	return &Client{
		hc: &http.Client{
			Transport: transport,
			Jar:       jar,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return errors.New("stopped after 10 redirects")
				}
				return nil
			},
		},
		opts: opts,
		// The TLS hello and the User-Agent must agree, or the fingerprint is a
		// Chrome handshake announcing itself as Firefox.
		ua: profileUA,
	}
}

// impersonatingDialer returns a DialTLSContext that dials TCP itself and runs a
// uTLS handshake on top of the raw connection.
func impersonatingDialer(dialer *net.Dialer, preset utls.ClientHelloID, alpn []string, verify bool) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		raw, err := dialer.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		conn, err := impersonate(ctx, raw, addr, preset, alpn, verify)
		if err != nil {
			_ = raw.Close()
			return nil, err
		}
		return conn, nil
	}
}

// impersonate performs the uTLS handshake on raw and returns a connection
// net/http can drive: the uTLS connection wrapped so that the negotiated state
// is visible in crypto/tls's type, which is what net/http inspects.
func impersonate(ctx context.Context, raw net.Conn, addr string, preset utls.ClientHelloID, alpn []string, verify bool) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}

	cfg := &utls.Config{
		ServerName:         host,
		InsecureSkipVerify: !verify, //nolint:gosec // opt-in, same as NewClient
	}

	// Bound the handshake the way Transport.TLSHandshakeTimeout bounds the
	// built-in one; the deadline is cleared again once it is over.
	if err := raw.SetDeadline(time.Now().Add(impersonationHandshakeTimeout)); err != nil {
		return nil, fmt.Errorf("set handshake deadline: %w", err)
	}

	uconn, err := newUTLSConn(raw, cfg, preset, alpn)
	if err != nil {
		return nil, err
	}
	if err := uconn.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	if err := raw.SetDeadline(time.Time{}); err != nil {
		return nil, fmt.Errorf("clear handshake deadline: %w", err)
	}

	return &impersonatedConn{UConn: uconn, state: tlsState(uconn.ConnectionState())}, nil
}

// newUTLSConn builds the uTLS client for one connection. A fresh ClientHello
// spec is built per connection on purpose: uTLS warns that a spec shared
// between connections shares extension state.
func newUTLSConn(raw net.Conn, cfg *utls.Config, preset utls.ClientHelloID, alpn []string) (*utls.UConn, error) {
	if preset.Client == utls.HelloRandomizedALPN.Client {
		// The randomized preset generates its own spec, ALPN list included, at
		// handshake time.
		return utls.UClient(raw, cfg, preset), nil
	}

	spec, err := utls.UTLSIdToSpec(preset)
	if err != nil {
		return nil, fmt.Errorf("client hello spec for %s: %w", preset.Str(), err)
	}
	if err := restrictALPN(&spec, alpn); err != nil {
		return nil, fmt.Errorf("%s: %w", preset.Str(), err)
	}

	uconn := utls.UClient(raw, cfg, utls.HelloCustom)
	if err := uconn.ApplyPreset(&spec); err != nil {
		return nil, fmt.Errorf("apply %s hello preset: %w", preset.Str(), err)
	}
	return uconn, nil
}

// restrictALPN replaces the preset's ALPN list with the protocols this
// transport can actually speak. The list lives in the ALPN extension, and uTLS
// copies it into Config.NextProtos during the handshake, so the negotiated
// protocol and the client's own list stay consistent.
func restrictALPN(spec *utls.ClientHelloSpec, alpn []string) error {
	for _, ext := range spec.Extensions {
		if e, ok := ext.(*utls.ALPNExtension); ok {
			e.AlpnProtocols = append([]string(nil), alpn...)
			return nil
		}
	}
	return errors.New("client hello spec has no ALPN extension")
}

// impersonatedConn is a uTLS connection with the handshake state exposed as
// crypto/tls's type. net/http reads ConnectionState() to decide whether the
// server negotiated h2 and what to report in http.Response.TLS; uTLS's own
// ConnectionState is a distinct struct, so the bare *utls.UConn would silently
// look like "no TLS state" and the transport would fall back to HTTP/1.1 on an
// h2 connection.
type impersonatedConn struct {
	*utls.UConn
	state tls.ConnectionState
}

// ConnectionState reports the handshake in the type net/http asserts on. It is
// a snapshot taken at the end of the handshake, so it is also race-free.
func (c *impersonatedConn) ConnectionState() tls.ConnectionState { return c.state }

// tlsState converts uTLS's copy of crypto/tls.ConnectionState into the real one.
func tlsState(in utls.ConnectionState) tls.ConnectionState {
	return tls.ConnectionState{
		Version:                     in.Version,
		HandshakeComplete:           in.HandshakeComplete,
		DidResume:                   in.DidResume,
		CipherSuite:                 in.CipherSuite,
		NegotiatedProtocol:          in.NegotiatedProtocol,
		NegotiatedProtocolIsMutual:  in.NegotiatedProtocolIsMutual,
		ServerName:                  in.ServerName,
		PeerCertificates:            in.PeerCertificates,
		VerifiedChains:              in.VerifiedChains,
		SignedCertificateTimestamps: in.SignedCertificateTimestamps,
		OCSPResponse:                in.OCSPResponse,
		TLSUnique:                   in.TLSUnique,
		ECHAccepted:                 in.ECHAccepted,
	}
}
