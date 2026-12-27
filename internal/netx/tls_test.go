package netx

import (
	"compress/gzip"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	utls "github.com/refraction-networking/utls"

	"metasucherengine/internal/config"
)

// net/http reads the TLS state of a custom-dialer connection through this
// interface, using crypto/tls's type. impersonatedConn must satisfy it or the
// transport silently speaks HTTP/1.1 over an h2 connection.
var _ interface{ ConnectionState() tls.ConnectionState } = (*impersonatedConn)(nil)

func verifyPtr(v bool) *bool { return &v }

// testOutgoing is a realistic outgoing section: keep-alive pools on, the same
// numbers settings.yml ships.
func testOutgoing(verify, http2 bool) config.Outgoing {
	return config.Outgoing{
		RequestTimeout:    4,
		MaxRequestTimeout: 8,
		PoolConnections:   100,
		PoolMaxSize:       20,
		Verify:            verifyPtr(verify),
		EnableHTTP2:       http2,
	}
}

// observedHello is a copy of the parts of tls.ClientHelloInfo that outlive the
// callback (crypto/tls only guarantees the original during the call).
type observedHello struct {
	ServerName        string
	CipherSuites      []uint16
	SupportedProtos   []string
	SupportedVersions []uint16
	SignatureSchemes  []tls.SignatureScheme
	SupportedCurves   []tls.CurveID
}

// recorder collects what the test server saw: the ClientHello of every
// connection plus the protocol/ALPN of every request.
type recorder struct {
	mu      sync.Mutex
	hellos  []observedHello
	hits    []string // r.Proto
	alpns   []string // r.TLS.NegotiatedProtocol
	accepts []string // r.Header.Get("Accept-Encoding")
}

func (r *recorder) recordHello(h *tls.ClientHelloInfo) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hellos = append(r.hellos, observedHello{
		ServerName:        h.ServerName,
		CipherSuites:      append([]uint16(nil), h.CipherSuites...),
		SupportedProtos:   append([]string(nil), h.SupportedProtos...),
		SupportedVersions: append([]uint16(nil), h.SupportedVersions...),
		SignatureSchemes:  append([]tls.SignatureScheme(nil), h.SignatureSchemes...),
		SupportedCurves:   append([]tls.CurveID(nil), h.SupportedCurves...),
	})
}

func (r *recorder) recordRequest(req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hits = append(r.hits, req.Proto)
	if req.TLS != nil {
		r.alpns = append(r.alpns, req.TLS.NegotiatedProtocol)
	} else {
		r.alpns = append(r.alpns, "")
	}
	r.accepts = append(r.accepts, req.Header.Get("Accept-Encoding"))
}

func (r *recorder) snapshot() (hellos []observedHello, hits, alpns, accepts []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]observedHello(nil), r.hellos...),
		append([]string(nil), r.hits...),
		append([]string(nil), r.alpns...),
		append([]string(nil), r.accepts...)
}

// newTestTLSServer starts an HTTPS test server that records the ClientHello it
// receives and every request it serves. enableHTTP2 mirrors httptest's flag:
// true leaves h2 as the only offered ALPN protocol on the server side, false
// leaves http/1.1.
func newTestTLSServer(t *testing.T, enableHTTP2 bool, handler http.Handler) (*httptest.Server, *recorder) {
	t.Helper()
	rec := &recorder{}
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.recordRequest(r)
		handler.ServeHTTP(w, r)
	}))
	ts.EnableHTTP2 = enableHTTP2
	ts.TLS = &tls.Config{
		GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
			rec.recordHello(h)
			return nil, nil
		},
	}
	ts.StartTLS()
	t.Cleanup(ts.Close)
	return ts, rec
}

// newPlainTestServer is a cleartext http:// server, for the paths that never
// reach the TLS dialer.
func newPlainTestServer(t *testing.T, handler http.Handler) (*httptest.Server, *recorder) {
	t.Helper()
	rec := &recorder{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.recordRequest(r)
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts, rec
}

// isGREASE reports whether a cipher suite value is a GREASE placeholder.
func isGREASE(v uint16) bool { return v&0x0f0f == 0x0a0a && byte(v>>8) == byte(v) }

// presetCiphers returns the cipher suite list the preset puts on the wire,
// without the GREASE placeholder uTLS randomises per connection.
func presetCiphers(t *testing.T, preset utls.ClientHelloID) []uint16 {
	t.Helper()
	spec, err := utls.UTLSIdToSpec(preset)
	if err != nil {
		t.Fatalf("UTLSIdToSpec(%s): %v", preset.Str(), err)
	}
	out := make([]uint16, 0, len(spec.CipherSuites))
	for _, cs := range spec.CipherSuites {
		if cs == utls.GREASE_PLACEHOLDER {
			continue
		}
		out = append(out, cs)
	}
	return out
}

func withoutGREASE(in []uint16) []uint16 {
	out := make([]uint16, 0, len(in))
	for _, v := range in {
		if isGREASE(v) {
			continue
		}
		out = append(out, v)
	}
	return out
}

func TestParseProfile(t *testing.T) {
	cases := []struct {
		in      string
		want    Profile
		wantErr bool
	}{
		{in: "", want: ProfileNone},
		{in: "none", want: ProfileNone},
		{in: "chrome", want: ProfileChrome},
		{in: "firefox", want: ProfileFirefox},
		{in: "safari", want: ProfileSafari},
		{in: "edge", want: ProfileEdge},
		{in: "random", want: ProfileRandom},
		{in: "  Chrome  ", want: ProfileChrome},
		{in: "FIREFOX", want: ProfileFirefox},
		{in: "opera", wantErr: true},
		{in: "chromium", wantErr: true},
		{in: "chrome-133", wantErr: true},
		{in: "enabled", wantErr: true},
		{in: "true", wantErr: true},
	}
	for _, tc := range cases {
		got, err := ParseProfile(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseProfile(%q) = %q, want an error for an unsupported profile", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseProfile(%q): unexpected error %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseProfile(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestProfileUserAgentFamily(t *testing.T) {
	// Each impersonating profile must advertise the browser it imitates, so a
	// Chrome handshake never travels with a Firefox header.
	cases := map[Profile]string{
		ProfileChrome:  "Chrome/",
		ProfileFirefox: "Firefox/",
		ProfileSafari:  "Version/16.0 Safari/",
		ProfileEdge:    "Edg/",
	}
	for profile, marker := range cases {
		ua := profile.UserAgent()
		if !strings.Contains(ua, marker) {
			t.Errorf("%s.UserAgent() = %q, want it to contain %q", profile, ua, marker)
		}
		if !strings.HasPrefix(ua, "Mozilla/5.0 ") {
			t.Errorf("%s.UserAgent() = %q, want a Mozilla/5.0 prefix", profile, ua)
		}
	}
	for _, profile := range []Profile{ProfileNone, ProfileRandom} {
		if ua := profile.UserAgent(); ua != "" {
			t.Errorf("%s.UserAgent() = %q, want an empty string", profile, ua)
		}
	}
}

func TestImpersonatingClientEveryProfile(t *testing.T) {
	// One server for every profile: each dial must produce the preset's
	// ClientHello, and the request must complete over it.
	ts, rec := newTestTLSServer(t, true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "utls-ok")
	}))

	profiles := []Profile{ProfileChrome, ProfileFirefox, ProfileSafari, ProfileEdge}
	for _, profile := range profiles {
		t.Run(string(profile), func(t *testing.T) {
			client := NewImpersonatingClient(testOutgoing(false, true), profile)

			resp, err := client.Do(context.Background(), NewRequest(http.MethodGet, ts.URL+"/"+string(profile)))
			if err != nil {
				t.Fatalf("Do: %v", err)
			}
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			if got := resp.Text(); got != "utls-ok" {
				t.Fatalf("body = %q, want %q", got, "utls-ok")
			}

			hellos, hits, _, _ := rec.snapshot()
			if len(hellos) == 0 {
				t.Fatal("server saw no ClientHello")
			}
			// The last hello belongs to this subtest: a fresh client means a
			// fresh connection.
			hello := hellos[len(hellos)-1]

			preset, ok := profile.helloPreset()
			if !ok {
				t.Fatalf("%s has no preset", profile)
			}
			want := presetCiphers(t, preset)
			if diff := diffUint16(withoutGREASE(hello.CipherSuites), want); diff != "" {
				t.Errorf("ClientHello cipher suites differ from preset %s:\n%s", preset.Str(), diff)
			}
			if !hasUint16(hello.SupportedVersions, tls.VersionTLS13) {
				t.Errorf("ClientHello supported versions = %v, want TLS 1.3 in the list", hello.SupportedVersions)
			}
			if got, want := hello.SupportedProtos, []string{"h2", "http/1.1"}; !equalStrings(got, want) {
				t.Errorf("ClientHello ALPN offer = %v, want %v", got, want)
			}

			if !hasCurve(hello.SupportedCurves, tls.X25519) {
				t.Errorf("ClientHello groups = %v, want X25519 among them", hello.SupportedCurves)
			}
			if len(hello.SignatureSchemes) < 5 {
				t.Errorf("ClientHello signature schemes = %v, want a browser-sized list", hello.SignatureSchemes)
			}
			// h2 was negotiated by ALPN and Go's transport must actually speak
			// it over the uTLS connection.
			if last := hits[len(hits)-1]; last != "HTTP/2.0" {
				t.Errorf("request protocol = %q, want HTTP/2.0", last)
			}
		})
	}
}

func TestImpersonatingClientSNI(t *testing.T) {
	// SNI must carry the dialled host: the transport hands the dialer host:port
	// only, so without it most vhosts would answer with their default
	// certificate and verification would fail on real sites.
	ts, rec := newTestTLSServer(t, true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "sni-ok")
	}))
	port := ts.Listener.Addr().(*net.TCPAddr).Port
	url := fmt.Sprintf("https://localhost:%d/sni", port)

	for _, profile := range []Profile{ProfileChrome, ProfileFirefox, ProfileSafari, ProfileEdge} {
		client := NewImpersonatingClient(testOutgoing(false, true), profile)
		resp, err := client.Do(context.Background(), NewRequest(http.MethodGet, url))
		if err != nil {
			t.Fatalf("%s: Do: %v", profile, err)
		}
		if got := resp.Text(); got != "sni-ok" {
			t.Fatalf("%s: body = %q, want %q", profile, got, "sni-ok")
		}
		hellos, _, _, _ := rec.snapshot()
		if len(hellos) == 0 {
			t.Fatalf("%s: server saw no ClientHello", profile)
		}
		if got := hellos[len(hellos)-1].ServerName; got != "localhost" {
			t.Errorf("%s: ClientHello SNI = %q, want localhost", profile, got)
		}
	}
}

func TestImpersonatingClientRandomProfile(t *testing.T) {
	// ProfileRandom resolves to one of the four verified presets per client, so
	// the transport behaves like that preset and the UA describes the same
	// browser. (uTLS's HelloRandomized* is deliberately not used: it can build
	// a curve list Go refuses.)
	ts, rec := newTestTLSServer(t, true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "random-ok")
	}))

	// enable_http2: false narrows the ALPN offer for a resolved preset.
	narrowed := NewImpersonatingClient(testOutgoing(false, false), ProfileRandom).hc.Transport.(*http.Transport)
	if narrowed.ForceAttemptHTTP2 {
		t.Error("random profile transport keeps HTTP/2 enabled although the settings disable it")
	}

	client := NewImpersonatingClient(testOutgoing(false, true), ProfileRandom)
	for i := 0; i < 2; i++ {
		resp, err := client.Do(context.Background(), NewRequest(http.MethodGet, ts.URL+"/random"))
		if err != nil {
			t.Fatalf("Do #%d: %v", i+1, err)
		}
		if got := resp.Text(); got != "random-ok" {
			t.Fatalf("body = %q, want %q", got, "random-ok")
		}
	}

	// The resolved preset must describe one real browser, TLS side and UA side.
	if got := client.ua; !strings.HasPrefix(got, "Mozilla/") ||
		(!strings.Contains(got, "Chrome/") && !strings.Contains(got, "Firefox/") &&
			!strings.Contains(got, "Version/") && !strings.Contains(got, "Edg/")) {
		t.Errorf("random profile UA = %q, want a browser identity", got)
	}

	hellos, hits, _, _ := rec.snapshot()
	if len(hellos) == 0 {
		t.Fatal("server saw no ClientHello")
	}
	// A browser-sized cipher list, never Go's three TLS 1.3 suites.
	if got := len(withoutGREASE(hellos[0].CipherSuites)); got <= 3 {
		t.Errorf("ClientHello offered %d cipher suites, want a browser-sized list", got)
	}
	for i, proto := range hits {
		if proto != "HTTP/2.0" && proto != "HTTP/1.1" {
			t.Errorf("request #%d protocol = %q, want HTTP/2.0 or HTTP/1.1", i+1, proto)
		}
	}
}

func TestImpersonatingClientWithoutHTTP2(t *testing.T) {
	// enable_http2: false must narrow the ALPN offer instead of letting the
	// server pick a protocol this transport cannot speak.
	ts, rec := newTestTLSServer(t, false, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "http1-ok")
	}))

	client := NewImpersonatingClient(testOutgoing(false, false), ProfileChrome)
	resp, err := client.Do(context.Background(), NewRequest(http.MethodGet, ts.URL+"/http1"))
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if got := resp.Text(); got != "http1-ok" {
		t.Fatalf("body = %q, want %q", got, "http1-ok")
	}

	hellos, hits, alpns, _ := rec.snapshot()
	if len(hellos) == 0 {
		t.Fatal("server saw no ClientHello")
	}
	if got, want := hellos[len(hellos)-1].SupportedProtos, []string{"http/1.1"}; !equalStrings(got, want) {
		t.Errorf("ALPN offer = %v, want %v when HTTP/2 is disabled", got, want)
	}
	if got := hits[len(hits)-1]; got != "HTTP/1.1" {
		t.Errorf("request protocol = %q, want HTTP/1.1", got)
	}
	if got := alpns[len(alpns)-1]; got != "" && got != "http/1.1" {
		t.Errorf("negotiated ALPN = %q, want empty or http/1.1", got)
	}
}

func TestImpersonatingClientTransportParity(t *testing.T) {
	// The impersonating transport must differ from NewClient in the dialer only.
	cases := []config.Outgoing{
		{},
		testOutgoing(true, true),
		testOutgoing(false, true),
	}
	for i, opts := range cases {
		plain := NewClient(opts).hc.Transport.(*http.Transport)
		imp := NewImpersonatingClient(opts, ProfileChrome).hc.Transport.(*http.Transport)

		if plain.DialTLSContext != nil {
			t.Errorf("case %d: NewClient gained a DialTLSContext; it must stay untouched", i)
		}
		if imp.DialTLSContext == nil {
			t.Errorf("case %d: impersonating transport has no DialTLSContext", i)
		}
		if imp.DialContext == nil {
			t.Errorf("case %d: impersonating transport has no DialContext", i)
		}
		if imp.Proxy == nil {
			t.Errorf("case %d: impersonating transport has no proxy function", i)
		}
		if imp.MaxIdleConns != plain.MaxIdleConns || imp.MaxIdleConnsPerHost != plain.MaxIdleConnsPerHost {
			t.Errorf("case %d: pool = %d/%d, want %d/%d",
				i, imp.MaxIdleConns, imp.MaxIdleConnsPerHost, plain.MaxIdleConns, plain.MaxIdleConnsPerHost)
		}
		if imp.IdleConnTimeout != plain.IdleConnTimeout ||
			imp.TLSHandshakeTimeout != plain.TLSHandshakeTimeout ||
			imp.ExpectContinueTimeout != plain.ExpectContinueTimeout ||
			imp.ResponseHeaderTimeout != plain.ResponseHeaderTimeout {
			t.Errorf("case %d: timeouts differ from NewClient: %+v vs %+v", i, imp, plain)
		}
		if imp.ForceAttemptHTTP2 != plain.ForceAttemptHTTP2 {
			t.Errorf("case %d: ForceAttemptHTTP2 = %v, want %v", i, imp.ForceAttemptHTTP2, plain.ForceAttemptHTTP2)
		}
		if imp.TLSClientConfig == nil || plain.TLSClientConfig == nil {
			t.Fatalf("case %d: TLSClientConfig is nil", i)
		}
		if imp.TLSClientConfig.InsecureSkipVerify != plain.TLSClientConfig.InsecureSkipVerify {
			t.Errorf("case %d: InsecureSkipVerify = %v, want %v",
				i, imp.TLSClientConfig.InsecureSkipVerify, plain.TLSClientConfig.InsecureSkipVerify)
		}
	}

	// Zero-value settings must fall back to the same defaults as NewClient.
	plain := NewClient(config.Outgoing{}).hc.Transport.(*http.Transport)
	imp := NewImpersonatingClient(config.Outgoing{}, ProfileChrome).hc.Transport.(*http.Transport)
	if plain.MaxIdleConns != 100 || plain.MaxIdleConnsPerHost != 20 {
		t.Fatalf("NewClient defaults = %d/%d, want 100/20", plain.MaxIdleConns, plain.MaxIdleConnsPerHost)
	}
	if imp.MaxIdleConns != plain.MaxIdleConns || imp.MaxIdleConnsPerHost != plain.MaxIdleConnsPerHost {
		t.Errorf("impersonating defaults = %d/%d, want %d/%d",
			imp.MaxIdleConns, imp.MaxIdleConnsPerHost, plain.MaxIdleConns, plain.MaxIdleConnsPerHost)
	}
}

func TestImpersonatingClientDisabledFallsBackToPlainClient(t *testing.T) {
	ts, _ := newTestTLSServer(t, true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "plain-ok")
	}))

	for _, profile := range []Profile{ProfileNone, "", Profile("opera")} {
		client := NewImpersonatingClient(testOutgoing(false, true), profile)
		transport, ok := client.hc.Transport.(*http.Transport)
		if !ok {
			t.Fatalf("profile %q: transport is %T, want *http.Transport", profile, client.hc.Transport)
		}
		if transport.DialTLSContext != nil {
			t.Errorf("profile %q: got a uTLS dialer, want the plain crypto/tls client", profile)
		}
		resp, err := client.Do(context.Background(), NewRequest(http.MethodGet, ts.URL+"/plain"))
		if err != nil {
			t.Fatalf("profile %q: Do: %v", profile, err)
		}
		if got := resp.Text(); got != "plain-ok" {
			t.Errorf("profile %q: body = %q, want %q", profile, got, "plain-ok")
		}
	}
}

func TestImpersonatingClientVerify(t *testing.T) {
	ts, _ := newTestTLSServer(t, true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "verified-ok")
	}))

	// Verify: false accepts the self-signed test certificate.
	relaxed := NewImpersonatingClient(testOutgoing(false, true), ProfileChrome)
	resp, err := relaxed.Do(context.Background(), NewRequest(http.MethodGet, ts.URL+"/skip"))
	if err != nil {
		t.Fatalf("Verify=false: Do: %v", err)
	}
	if got := resp.Text(); got != "verified-ok" {
		t.Fatalf("Verify=false: body = %q, want %q", got, "verified-ok")
	}

	// Verify: true (and the nil default) must reject it: impersonation must not
	// quietly disable certificate checks.
	for name, opts := range map[string]config.Outgoing{
		"verify true": testOutgoing(true, true),
		"verify unset": func() config.Outgoing {
			o := testOutgoing(true, true)
			o.Verify = nil
			return o
		}(),
	} {
		client := NewImpersonatingClient(opts, ProfileChrome)
		if _, err := client.Do(context.Background(), NewRequest(http.MethodGet, ts.URL+"/verify")); err == nil {
			t.Fatalf("%s: Do succeeded against an untrusted certificate, want a verification error", name)
		} else if !strings.Contains(err.Error(), "certificate") && !strings.Contains(err.Error(), "x509") {
			t.Fatalf("%s: error = %v, want a certificate verification error", name, err)
		}
	}
}

func TestImpersonatingClientDoSemantics(t *testing.T) {
	// Do() itself is shared with NewClient; this pins the parts a custom
	// transport can break: transparent gzip, redirects, the cookie jar and the
	// error classification.
	mux := http.NewServeMux()
	mux.HandleFunc("/gzip", func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			_, _ = io.WriteString(w, "uncompressed")
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		_, _ = io.WriteString(gz, "gzip-body")
		_ = gz.Close()
	})
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/final", http.StatusFound)
	})
	mux.HandleFunc("/final", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "final")
	})
	mux.HandleFunc("/cookie", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("session"); err == nil {
			_, _ = io.WriteString(w, "seen:"+c.Value)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc123", Path: "/"})
		_, _ = io.WriteString(w, "set")
	})
	mux.HandleFunc("/forbidden", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	})
	mux.HandleFunc("/broken", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	ts, rec := newTestTLSServer(t, true, mux)

	for _, tc := range []struct {
		name    string
		profile Profile
	}{
		{"utls", ProfileChrome},
		{"plain", ProfileNone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := NewImpersonatingClient(testOutgoing(false, true), tc.profile)

			resp, err := client.Do(context.Background(), NewRequest(http.MethodGet, ts.URL+"/gzip"))
			if err != nil {
				t.Fatalf("gzip: Do: %v", err)
			}
			if got := resp.Text(); got != "gzip-body" {
				t.Fatalf("gzip: body = %q, want the decompressed %q", got, "gzip-body")
			}

			resp, err = client.Do(context.Background(), NewRequest(http.MethodGet, ts.URL+"/redirect"))
			if err != nil {
				t.Fatalf("redirect: Do: %v", err)
			}
			if want := ts.URL + "/final"; resp.URL != want {
				t.Fatalf("redirect: URL = %q, want %q", resp.URL, want)
			}
			if got := resp.Text(); got != "final" {
				t.Fatalf("redirect: body = %q, want %q", got, "final")
			}

			if _, err := client.Do(context.Background(), NewRequest(http.MethodGet, ts.URL+"/cookie")); err != nil {
				t.Fatalf("cookie set: Do: %v", err)
			}
			resp, err = client.Do(context.Background(), NewRequest(http.MethodGet, ts.URL+"/cookie"))
			if err != nil {
				t.Fatalf("cookie read: Do: %v", err)
			}
			if got := resp.Text(); got != "seen:abc123" {
				t.Fatalf("cookie read: body = %q, want %q", got, "seen:abc123")
			}

			resp, err = client.Do(context.Background(), NewRequest(http.MethodGet, ts.URL+"/forbidden"))
			if !errors.Is(err, ErrBlocked) {
				t.Fatalf("403: err = %v, want ErrBlocked", err)
			}
			if resp == nil || resp.StatusCode != http.StatusForbidden {
				t.Fatalf("403: response = %+v, want status 403 alongside the error", resp)
			}

			var httpErr *HTTPError
			if _, err := client.Do(context.Background(), NewRequest(http.MethodGet, ts.URL+"/broken")); !errors.As(err, &httpErr) {
				t.Fatalf("500: err = %v, want *HTTPError", err)
			} else if httpErr.StatusCode != http.StatusInternalServerError {
				t.Fatalf("500: status = %d, want 500", httpErr.StatusCode)
			}
		})
	}

	// Plain http:// URLs skip the TLS dialer entirely: the request must still
	// go out through the impersonating client's transport.
	plain, _ := newPlainTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "cleartext-ok")
	}))
	resp, err := NewImpersonatingClient(testOutgoing(false, true), ProfileChrome).
		Do(context.Background(), NewRequest(http.MethodGet, plain.URL+"/plain"))
	if err != nil {
		t.Fatalf("cleartext: Do: %v", err)
	}
	if got := resp.Text(); got != "cleartext-ok" {
		t.Fatalf("cleartext: body = %q, want %q", got, "cleartext-ok")
	}

	// Accept-Encoding must stay net/http's business: a hand-set header would
	// hand compressed bytes to the parsers.
	if _, _, _, accepts := rec.snapshot(); len(accepts) > 0 {
		for i, accept := range accepts {
			if !strings.Contains(accept, "gzip") {
				t.Fatalf("request #%d sent Accept-Encoding %q, want gzip", i+1, accept)
			}
		}
	}
}

func TestImpersonatingClientContextTimeout(t *testing.T) {
	release := make(chan struct{})
	ts, _ := newTestTLSServer(t, true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer close(release)

	client := NewImpersonatingClient(testOutgoing(false, true), ProfileChrome)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	_, err := client.Do(ctx, NewRequest(http.MethodGet, ts.URL+"/slow"))
	if err == nil {
		t.Fatal("Do succeeded, want a timeout error")
	}
	if !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("err = %v, want a timeout classification", err)
	}
}

// peetReport is the subset of https://tls.peet.ws/api/all this package cares
// about: the fingerprint the endpoint actually observed on the wire.
type peetReport struct {
	HTTPVersion string `json:"http_version"`
	UserAgent   string `json:"user_agent"`
	TLS         struct {
		Ciphers    []string `json:"ciphers"`
		Extensions []struct {
			Name string `json:"name"`
		} `json:"extensions"`
		JA3                  string `json:"ja3"`
		JA3Hash              string `json:"ja3_hash"`
		JA4                  string `json:"ja4"`
		JA4R                 string `json:"ja4_r"`
		Peetprint            string `json:"peetprint"`
		PeetprintHash        string `json:"peetprint_hash"`
		TLSVersionNegotiated string `json:"tls_version_negotiated"`
	} `json:"tls"`
	HTTP2 struct {
		AkamaiFingerprint     string `json:"akamai_fingerprint"`
		AkamaiFingerprintHash string `json:"akamai_fingerprint_hash"`
	} `json:"http2"`
}

func parsePeetReport(t *testing.T, body []byte) peetReport {
	t.Helper()
	var report peetReport
	if err := json.Unmarshal(body, &report); err != nil {
		t.Fatalf("parse tls.peet.ws report: %v (body: %.200s)", err, body)
	}
	return report
}

// cipherNames reports the cipher list the endpoint saw, for failure messages.
func (r peetReport) cipherNames() []string { return r.TLS.Ciphers }

func TestParsePeetChromeFixture(t *testing.T) {
	// Offline proof that the report format is read correctly: the saved live
	// answer for ProfileChrome must describe a real Chrome handshake. No network
	// in this path — the fixture is the wire truth recorded by TestLivePeetReport.
	path := filepath.Join("testdata", "peet_chrome.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v (record it with METASUCHERENGINE_LIVE_TESTS=1 METASUCHERENGINE_UPDATE_FIXTURE=1 go test ./internal/netx -run TestLivePeetReport)", path, err)
	}
	report := parsePeetReport(t, body)

	if report.UserAgent == "" {
		t.Error("user_agent is empty")
	}
	if !strings.Contains(report.UserAgent, "Chrome/") {
		t.Errorf("user_agent = %q, want a Chrome user agent", report.UserAgent)
	}

	// JA3: TLS 1.3, GREASE stripped by the endpoint, browser cipher order.
	if report.TLS.JA3 == "" {
		t.Fatal("tls.ja3 is empty, want the reported JA3 string")
	}
	if !strings.HasPrefix(report.TLS.JA3, "771,") {
		t.Errorf("tls.ja3 = %q, want it to start with 771 (TLS 1.3, no SSLVersion 769)", report.TLS.JA3)
	}
	if got := len(report.TLS.JA3Hash); got != 32 {
		t.Errorf("tls.ja3_hash = %q (%d chars), want a 32 character MD5", report.TLS.JA3Hash, got)
	}

	// JA4: TLS 1.3, HTTP/2 in the ALPN slot, non-zero extension/signature counts.
	if report.TLS.JA4 == "" {
		t.Fatal("tls.ja4 is empty, want the reported JA4 string")
	}
	if !strings.HasPrefix(report.TLS.JA4, "t13d") {
		t.Errorf("tls.ja4 = %q, want a TLS 1.3 JA4 (t13d...)", report.TLS.JA4)
	}
	if !strings.Contains(report.TLS.JA4, "h2") {
		t.Errorf("tls.ja4 = %q, want h2 in the ALPN slot", report.TLS.JA4)
	}
	if report.TLS.JA4R == "" || report.TLS.PeetprintHash == "" {
		t.Errorf("ja4_r/peetprint_hash are empty (%q/%q), want the full report parsed",
			report.TLS.JA4R, report.TLS.PeetprintHash)
	}

	// The negotiated version is TLS 1.3 (772), as advertised by the preset.
	if report.TLS.TLSVersionNegotiated != "772" {
		t.Errorf("tls.tls_version_negotiated = %q, want 772 (TLS 1.3)", report.TLS.TLSVersionNegotiated)
	}

	// Cipher suites: a browser offers legacy TLS 1.2 CBC suites, crypto/tls
	// never does. This is what separates a Chrome hello from Go's.
	if len(report.TLS.Ciphers) < 12 {
		t.Errorf("tls.ciphers has %d entries, want a browser-sized list: %v", len(report.TLS.Ciphers), report.cipherNames())
	}
	if !containsString(report.TLS.Ciphers, "TLS_ECDHE_RSA_WITH_AES_128_CBC_SHA") {
		t.Errorf("tls.ciphers = %v, want the legacy CBC suite a Chrome hello carries", report.cipherNames())
	}

	// Extensions: GREASE, ALPS and ALPN are Chrome signatures.
	var extNames []string
	for _, ext := range report.TLS.Extensions {
		extNames = append(extNames, ext.Name)
	}
	for _, want := range []string{"TLS_GREASE", "application_settings (17613)", "application_layer_protocol_negotiation (16)"} {
		if !containsSubstring(extNames, want) {
			t.Errorf("tls.extensions = %v, want an entry containing %q", extNames, want)
		}
	}

	// The request was served over HTTP/2, so the ALPN result reached net/http.
	if report.HTTPVersion != "h2" {
		t.Errorf("http_version = %q, want h2", report.HTTPVersion)
	}
	if report.HTTP2.AkamaiFingerprint == "" || report.HTTP2.AkamaiFingerprintHash == "" {
		t.Errorf("http2 fingerprint is empty (akamai=%q hash=%q), want the h2 fingerprint the endpoint saw",
			report.HTTP2.AkamaiFingerprint, report.HTTP2.AkamaiFingerprintHash)
	}

	t.Logf("fixture: ua=%q version=%s ja3_hash=%s ja4=%s ciphers=%d akamai=%s",
		report.UserAgent, report.TLS.TLSVersionNegotiated, report.TLS.JA3Hash, report.TLS.JA4,
		len(report.TLS.Ciphers), report.HTTP2.AkamaiFingerprintHash)
}

const peetURL = "https://tls.peet.ws/api/all"

// fetchPeet asks tls.peet.ws what fingerprint it observed for this client.
func fetchPeet(t *testing.T, client *Client, userAgent string) (peetReport, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	req := NewRequest(http.MethodGet, peetURL)
	if userAgent != "" {
		req.SetHeader("User-Agent", userAgent)
	}
	resp, err := client.Do(ctx, req)
	if err != nil {
		t.Fatalf("GET %s: %v", peetURL, err)
	}
	return parsePeetReport(t, resp.Body), resp.Body
}

func TestLivePeetReport(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to fingerprint a real endpoint")
	}

	opts := testOutgoing(true, true)

	// The baseline: crypto/tls, which is what a bot wall sees today.
	goReport, _ := fetchPeet(t, NewClient(opts), "")
	t.Logf("go crypto/tls: ja3_hash=%s ja4=%s ua=%q", goReport.TLS.JA3Hash, goReport.TLS.JA4, goReport.UserAgent)
	if goReport.TLS.JA3Hash == "" {
		t.Fatal("baseline ja3_hash is empty, cannot compare")
	}

	families := map[Profile]string{
		ProfileChrome:  "Chrome/",
		ProfileFirefox: "Firefox/",
		ProfileSafari:  "Version/",
		ProfileEdge:    "Edg/",
	}
	seen := map[string]Profile{goReport.TLS.JA3Hash: ProfileNone}

	for _, profile := range []Profile{ProfileChrome, ProfileFirefox, ProfileSafari, ProfileEdge, ProfileRandom} {
		profile := profile
		t.Run(string(profile), func(t *testing.T) {
			client := NewImpersonatingClient(opts, profile)
			report, body := fetchPeet(t, client, profile.UserAgent())

			t.Logf("%s: tls=%s ja3=%s ja3_hash=%s ja4=%s ciphers=%d h2=%s",
				profile, report.TLS.TLSVersionNegotiated, report.TLS.JA3, report.TLS.JA3Hash,
				report.TLS.JA4, len(report.TLS.Ciphers), report.HTTP2.AkamaiFingerprintHash)

			if report.TLS.JA3Hash == "" || report.TLS.JA3 == "" {
				t.Fatalf("report has no JA3 (ja3=%q ja3_hash=%q)", report.TLS.JA3, report.TLS.JA3Hash)
			}
			if report.TLS.JA4 == "" {
				t.Fatal("report has no JA4")
			}
			if report.TLS.JA3Hash == goReport.TLS.JA3Hash {
				t.Errorf("ja3_hash equals crypto/tls's (%s): the preset did not reach the wire", report.TLS.JA3Hash)
			}
			if marker, ok := families[profile]; ok {
				if !strings.Contains(report.UserAgent, marker) {
					t.Errorf("user_agent = %q, want it to mention %q", report.UserAgent, marker)
				}
				if prev, dup := seen[report.TLS.JA3Hash]; dup {
					t.Errorf("ja3_hash %s is shared with %s: profiles must differ", report.TLS.JA3Hash, prev)
				}
				seen[report.TLS.JA3Hash] = profile
			}
			if profile == ProfileChrome {
				if !strings.Contains(report.TLS.JA4, "h2") {
					t.Errorf("ja4 = %q, want h2 in the ALPN position (HTTP/2 negotiated over uTLS)", report.TLS.JA4)
				}
				if report.HTTP2.AkamaiFingerprint == "" {
					t.Error("no HTTP/2 fingerprint: the request fell back to HTTP/1.1")
				}
				if os.Getenv("METASUCHERENGINE_UPDATE_FIXTURE") == "1" {
					if err := os.MkdirAll("testdata", 0o755); err != nil {
						t.Fatalf("create testdata: %v", err)
					}
					path := filepath.Join("testdata", "peet_chrome.json")
					if err := os.WriteFile(path, body, 0o644); err != nil {
						t.Fatalf("write %s: %v", path, err)
					}
					t.Logf("recorded %s (%d bytes)", path, len(body))
				}
			}
		})
	}
}

func containsString(haystack []string, needle string) bool {
	for _, v := range haystack {
		if v == needle {
			return true
		}
	}
	return false
}

func containsSubstring(haystack []string, needle string) bool {
	for _, v := range haystack {
		if strings.Contains(v, needle) {
			return true
		}
	}
	return false
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func hasCurve(haystack []tls.CurveID, needle tls.CurveID) bool {
	for _, v := range haystack {
		if v == needle {
			return true
		}
	}
	return false
}

func hasUint16(haystack []uint16, needle uint16) bool {
	for _, v := range haystack {
		if v == needle {
			return true
		}
	}
	return false
}

// diffUint16 renders the first difference between two cipher suite lists.
func diffUint16(got, want []uint16) string {
	if len(got) != len(want) {
		return fmt.Sprintf("\tgot %d suites %#04x\n\twant %d suites %#04x", len(got), got, len(want), want)
	}
	for i := range got {
		if got[i] != want[i] {
			return fmt.Sprintf("\tindex %d: got %#04x, want %#04x\n\tgot  %#04x\n\twant %#04x", i, got[i], want[i], got, want)
		}
	}
	return ""
}
