// SPDX-License-Identifier: AGPL-3.0-or-later

package safefetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// testContext bounds a test. Everything here runs against httptest servers or
// address literals, so the deadline is a stuck-test breaker, not a network
// tolerance.
func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// testServer serves handler on loopback. Reaching it needs AllowPrivate: every
// address a test can listen on is refused by the production rules.
func testServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

func TestSchemeRejected(t *testing.T) {
	cases := []struct{ name, rawURL string }{
		{"file", "file:///etc/passwd"},
		{"ftp", "ftp://93.184.216.34/pub/"},
		{"gopher", "gopher://93.184.216.34:70/_test"},
		{"javascript", "javascript:alert(1)"},
		{"data", "data:text/html,<p>hi</p>"},
		{"ws", "ws://93.184.216.34/socket"},
		{"no scheme", "93.184.216.34/page"},
		{"scheme relative", "//93.184.216.34/page"},
		{"empty", ""},
		{"blank", "   "},
		{"no host", "http://"},
		{"empty host", "http:///path"},
		{"port only", "http://:8080/path"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Get(testContext(t), tc.rawURL, Options{})
			if !errors.Is(err, ErrBlocked) {
				t.Fatalf("Get(%q) error = %v, want ErrBlocked", tc.rawURL, err)
			}
		})
	}
}

// TestSchemeCaseInsensitive proves the accepted schemes are matched without
// regard to case, and that the refusal of the others is not a refusal of the
// upper-case spellings of http and https.
func TestSchemeCaseInsensitive(t *testing.T) {
	f := newFetcher(Options{})
	for _, rawURL := range []string{"HTTP://93.184.216.34/x", "HtTpS://93.184.216.34/x"} {
		if _, err := f.checkURL(rawURL); err != nil {
			t.Errorf("checkURL(%q) = %v, want nil", rawURL, err)
		}
	}
	for _, rawURL := range []string{"FILE:///etc/passwd", "Gopher://93.184.216.34/"} {
		if _, err := f.checkURL(rawURL); !errors.Is(err, ErrBlocked) {
			t.Errorf("checkURL(%q) = %v, want ErrBlocked", rawURL, err)
		}
	}
}

// TestAddressRules drives the rejection through Get with address literals, so
// no name is resolved and no socket is opened.
func TestAddressRules(t *testing.T) {
	cases := []struct{ name, rawURL string }{
		{"ipv4 loopback", "http://127.0.0.1/"},
		{"ipv4 loopback high", "http://127.0.0.53:8080/page"},
		{"ipv4 rfc1918 10", "http://10.0.0.1/"},
		{"ipv4 rfc1918 172", "http://172.16.5.4/"},
		{"ipv4 rfc1918 192", "http://192.168.1.1/"},
		{"ipv4 link-local", "http://169.254.169.254/latest/meta-data/"},
		{"ipv4 unspecified", "http://0.0.0.0/"},
		{"ipv4 multicast", "http://224.0.0.1/"},
		{"ipv6 loopback", "http://[::1]/"},
		{"ipv6 link-local", "http://[fe80::1]/"},
		{"ipv6 unique-local fc", "http://[fc00::1]/"},
		{"ipv6 unique-local fd", "http://[fd12:3456::1]/"},
		{"ipv6 unspecified", "http://[::]/"},
		{"ipv6 multicast", "http://[ff02::1]/"},
		{"ipv4 mapped loopback", "http://[::ffff:127.0.0.1]/"},
		{"ipv4 mapped private", "http://[::ffff:10.0.0.1]/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Get(testContext(t), tc.rawURL, Options{})
			if !errors.Is(err, ErrBlocked) {
				t.Fatalf("Get(%q) error = %v, want ErrBlocked", tc.rawURL, err)
			}
		})
	}
}

// TestBlockedReason covers the predicate itself, over addresses that no URL in
// a test would otherwise produce.
func TestBlockedReason(t *testing.T) {
	cases := []struct {
		addr    string
		blocked bool
	}{
		{"127.0.0.1", true},
		{"127.255.255.254", true},
		{"10.1.2.3", true},
		{"172.16.0.1", true},
		{"172.31.255.255", true},
		{"192.168.0.1", true},
		{"169.254.169.254", true},
		{"0.0.0.0", true},
		{"224.0.0.1", true},
		{"239.255.255.250", true},
		{"::1", true},
		{"fe80::1", true},
		{"fc00::1", true},
		{"fdff:ffff::1", true},
		{"::", true},
		{"ff02::1", true},
		{"::ffff:127.0.0.1", true},
		{"::ffff:192.168.1.1", true},
		{"93.184.216.34", false},
		{"172.32.0.1", false},
		{"172.15.255.255", false},
		{"8.8.8.8", false},
		{"2001:4860:4860::8888", false},
	}
	for _, tc := range cases {
		t.Run(tc.addr, func(t *testing.T) {
			ip := net.ParseIP(tc.addr)
			if ip == nil {
				t.Fatalf("net.ParseIP(%q) = nil", tc.addr)
			}
			reason := blockedReason(ip)
			if blocked := reason != ""; blocked != tc.blocked {
				t.Errorf("blockedReason(%s) = %q, want blocked = %v", tc.addr, reason, tc.blocked)
			}
		})
	}
	if reason := blockedReason(nil); reason == "" {
		t.Error("blockedReason(nil) = \"\", want a reason")
	}
}

// TestLocalhostRejected proves the loopback names are refused before anything
// is resolved: the error has to come from the name rule, not from the answer
// the name would have produced.
func TestLocalhostRejected(t *testing.T) {
	cases := []string{
		"http://localhost/",
		"http://LOCALHOST:8080/page",
		"http://foo.localhost/",
		"http://foo.localhost.:8080/",
	}
	for _, rawURL := range cases {
		t.Run(rawURL, func(t *testing.T) {
			_, err := Get(testContext(t), rawURL, Options{})
			if !errors.Is(err, ErrBlocked) {
				t.Fatalf("Get(%q) error = %v, want ErrBlocked", rawURL, err)
			}
			if msg := err.Error(); strings.Contains(msg, "resolves to") {
				t.Errorf("Get(%q) error = %q, want the name rule, not a resolution", rawURL, msg)
			}
		})
	}
}

func TestDefaultsAndCaps(t *testing.T) {
	f := newFetcher(Options{})
	if f.timeout != defaultTimeout {
		t.Errorf("timeout = %v, want %v", f.timeout, defaultTimeout)
	}
	if f.maxBytes != defaultMaxBytes {
		t.Errorf("maxBytes = %d, want %d", f.maxBytes, defaultMaxBytes)
	}
	if f.userAgent != defaultUserAgent {
		t.Errorf("userAgent = %q, want %q", f.userAgent, defaultUserAgent)
	}

	f = newFetcher(Options{Timeout: 2 * time.Second, MaxBytes: 64, UserAgent: "custom/1.0"})
	if f.timeout != 2*time.Second {
		t.Errorf("timeout = %v, want 2s", f.timeout)
	}
	if f.maxBytes != 64 {
		t.Errorf("maxBytes = %d, want 64", f.maxBytes)
	}
	if f.userAgent != "custom/1.0" {
		t.Errorf("userAgent = %q, want custom/1.0", f.userAgent)
	}

	// A caller cannot raise the ceiling, and a negative value must not disable
	// the limit.
	f = newFetcher(Options{MaxBytes: hardMaxBytes * 4})
	if f.maxBytes != hardMaxBytes {
		t.Errorf("maxBytes = %d, want the ceiling %d", f.maxBytes, hardMaxBytes)
	}
	f = newFetcher(Options{MaxBytes: -1})
	if f.maxBytes != defaultMaxBytes {
		t.Errorf("maxBytes = %d, want the default %d", f.maxBytes, defaultMaxBytes)
	}
}

// TestInjectedClientIsNotMutated guards the concurrency contract: the MCP
// server may hand the same client to two fetches at once.
func TestInjectedClientIsNotMutated(t *testing.T) {
	injected := &http.Client{Timeout: 3 * time.Second}
	f := newFetcher(Options{Client: injected})
	if injected.Transport != nil {
		t.Error("injected client gained a transport")
	}
	if injected.CheckRedirect != nil {
		t.Error("injected client gained a redirect policy")
	}
	if f.client == injected {
		t.Fatal("fetcher kept the injected client, want a copy")
	}
	if f.client.Timeout != 3*time.Second {
		t.Errorf("timeout = %v, want the injected 3s", f.client.Timeout)
	}
	if f.client.CheckRedirect == nil {
		t.Error("fetcher has no redirect policy")
	}
}

func TestHappyPath(t *testing.T) {
	const page = "<html><body><h1>a page</h1></body></html>"
	var mu sync.Mutex
	var seenUA string
	record := func(r *http.Request) {
		mu.Lock()
		seenUA = r.Header.Get("User-Agent")
		mu.Unlock()
	}

	srv := testServer(t, func(w http.ResponseWriter, r *http.Request) {
		record(r)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, page)
	})

	res, err := Get(testContext(t), srv.URL+"/page?q=safefetch", Options{AllowPrivate: true})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if want := srv.URL + "/page?q=safefetch"; res.URL != want {
		t.Errorf("URL = %q, want %q", res.URL, want)
	}
	if res.Status != http.StatusOK {
		t.Errorf("status = %d, want 200", res.Status)
	}
	if res.ContentType != "text/html; charset=utf-8" {
		t.Errorf("content type = %q, want the header as sent", res.ContentType)
	}
	if string(res.Body) != page {
		t.Errorf("body = %q, want %q", res.Body, page)
	}
	if res.Truncated {
		t.Error("Truncated = true, want false")
	}

	mu.Lock()
	ua := seenUA
	mu.Unlock()
	if ua != defaultUserAgent {
		t.Errorf("User-Agent = %q, want %q", ua, defaultUserAgent)
	}

	// An upper-case scheme is the same scheme.
	if _, err := Get(testContext(t), strings.ToUpper(srv.URL), Options{AllowPrivate: true}); err != nil {
		t.Errorf("Get with an upper-case scheme: %v", err)
	}

	// A caller-supplied User-Agent replaces the default.
	if _, err := Get(testContext(t), srv.URL, Options{AllowPrivate: true, UserAgent: "custom/1.0"}); err != nil {
		t.Fatalf("Get with a custom User-Agent: %v", err)
	}
	mu.Lock()
	ua = seenUA
	mu.Unlock()
	if ua != "custom/1.0" {
		t.Errorf("User-Agent = %q, want custom/1.0", ua)
	}
}

func TestFollowsRedirectAndReportsFinalURL(t *testing.T) {
	srv := testServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/finish", http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "arrived")
	})

	res, err := Get(testContext(t), srv.URL+"/start", Options{AllowPrivate: true})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if want := srv.URL + "/finish"; res.URL != want {
		t.Errorf("URL = %q, want the final %q", res.URL, want)
	}
	if string(res.Body) != "arrived" {
		t.Errorf("body = %q, want arrived", res.Body)
	}
}

func TestRedirectCap(t *testing.T) {
	cases := []struct {
		name    string
		hops    int
		blocked bool
	}{
		{"five redirects", maxRedirects, false},
		{"six redirects", maxRedirects + 1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hops := tc.hops
			srv := testServer(t, func(w http.ResponseWriter, r *http.Request) {
				var n int
				if _, err := fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/hop/"), "%d", &n); err != nil {
					http.Error(w, "bad hop", http.StatusBadRequest)
					return
				}
				if n < hops {
					http.Redirect(w, r, fmt.Sprintf("/hop/%d", n+1), http.StatusFound)
					return
				}
				_, _ = io.WriteString(w, "arrived")
			})

			res, err := Get(testContext(t), srv.URL+"/hop/0", Options{AllowPrivate: true})
			if tc.blocked {
				if !errors.Is(err, ErrBlocked) {
					t.Fatalf("Get error = %v, want ErrBlocked", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if want := fmt.Sprintf("%s/hop/%d", srv.URL, hops); res.URL != want {
				t.Errorf("URL = %q, want %q", res.URL, want)
			}
			if string(res.Body) != "arrived" {
				t.Errorf("body = %q, want arrived", res.Body)
			}
		})
	}
}

// TestRedirectToBlockedRefused proves CheckRedirect is installed and stops the
// chain. AllowPrivate is on, so only the scheme rule can catch these: the
// address rule on a hop is covered by TestRedirectHopRules.
func TestRedirectToBlockedRefused(t *testing.T) {
	cases := []struct{ name, location string }{
		{"file", "file:///etc/passwd"},
		{"gopher", "gopher://93.184.216.34:70/_test"},
		{"ftp", "ftp://93.184.216.34/pub/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			location := tc.location
			srv := testServer(t, func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, location, http.StatusFound)
			})
			_, err := Get(testContext(t), srv.URL, Options{AllowPrivate: true})
			if !errors.Is(err, ErrBlocked) {
				t.Fatalf("Get error = %v, want ErrBlocked", err)
			}
		})
	}
}

// TestRedirectHopRules drives the redirect policy directly, which is the only
// way to test an address rule on a hop without a second listener on a public
// address: the first request of a chain has to reach a loopback test server,
// so AllowPrivate is on for every end-to-end redirect test.
func TestRedirectHopRules(t *testing.T) {
	f := newFetcher(Options{})
	via := []*http.Request{httptest.NewRequest(http.MethodGet, "http://93.184.216.34/", nil)}

	cases := []struct {
		name    string
		rawURL  string
		blocked bool
	}{
		{"public literal", "http://93.184.216.34/next", false},
		{"private", "http://10.0.0.1/next", true},
		{"loopback", "http://127.0.0.1:8080/next", true},
		{"metadata", "http://169.254.169.254/latest/meta-data/", true},
		{"unique-local", "http://[fd00::1]/next", true},
		{"link-local", "http://[fe80::1]/next", true},
		{"localhost name", "http://localhost:8080/next", true},
		{"file", "file:///etc/passwd", true},
		{"https public literal", "https://93.184.216.34/next", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.rawURL, nil)
			err := f.checkRedirect(req, via)
			if blocked := err != nil; blocked != tc.blocked {
				t.Fatalf("checkRedirect(%q) = %v, want blocked = %v", tc.rawURL, err, tc.blocked)
			}
			if tc.blocked && !errors.Is(err, ErrBlocked) {
				t.Errorf("checkRedirect(%q) = %v, want ErrBlocked", tc.rawURL, err)
			}
		})
	}

	// The cap counts the requests already sent, so five hops are allowed and
	// the sixth is refused.
	req := httptest.NewRequest(http.MethodGet, "http://93.184.216.34/next", nil)
	chain := make([]*http.Request, 0, maxRedirects+1)
	for i := 0; i < maxRedirects+1; i++ {
		chain = append(chain, req)
	}
	if err := f.checkRedirect(req, chain[:maxRedirects]); err != nil {
		t.Errorf("checkRedirect with %d hops = %v, want nil", maxRedirects, err)
	}
	if err := f.checkRedirect(req, chain); !errors.Is(err, ErrBlocked) {
		t.Errorf("checkRedirect with %d hops = %v, want ErrBlocked", maxRedirects+1, err)
	}
}

// TestDialerUsesVettedAddress is the rebinding defence: the dialer has to
// connect to the address that was vetted, never to the name it was given for.
// "rebind.test" is reserved by RFC 2606 and resolves nowhere, so a dial that
// went back to the resolver fails instead of reaching the listener below.
func TestDialerUsesVettedAddress(t *testing.T) {
	srv := testServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "pinned")
	})
	_, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatalf("split test server address: %v", err)
	}

	// AllowPrivate stays false: the vetted entry is the only route to the
	// listener, which is what makes a successful dial mean the pinning works.
	f := newFetcher(Options{})
	f.remember("rebind.test", []net.IP{net.ParseIP("127.0.0.1")})

	conn, err := f.dialContext(testContext(t), "tcp", net.JoinHostPort("rebind.test", port))
	if err != nil {
		t.Fatalf("dialContext resolved the name instead of dialling the vetted address: %v", err)
	}
	_ = conn.Close()
}

func TestBodyTruncation(t *testing.T) {
	body := bytes.Repeat([]byte("a"), 100)
	srv := testServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		// A Content-Length above the limit is not a reason to fail: the limit
		// reader handles it.
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		_, _ = w.Write(body)
	})

	cases := []struct {
		name          string
		maxBytes      int64
		wantLen       int
		wantTruncated bool
	}{
		{"under the limit", 200, len(body), false},
		{"exactly the limit", int64(len(body)), len(body), false},
		{"over the limit", 16, 16, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Get(testContext(t), srv.URL, Options{AllowPrivate: true, MaxBytes: tc.maxBytes})
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if len(res.Body) != tc.wantLen {
				t.Errorf("len(body) = %d, want %d", len(res.Body), tc.wantLen)
			}
			if res.Truncated != tc.wantTruncated {
				t.Errorf("Truncated = %v, want %v", res.Truncated, tc.wantTruncated)
			}
			if !bytes.Equal(res.Body, body[:tc.wantLen]) {
				t.Error("body is not the served prefix")
			}
		})
	}
}

// TestNotFoundPassesThrough is the difference between "the page said 404" and
// "the fetch failed", which the caller has to be able to report.
func TestNotFoundPassesThrough(t *testing.T) {
	const page = "<h1>no such page</h1>"
	srv := testServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, page)
	})

	res, err := Get(testContext(t), srv.URL+"/missing", Options{AllowPrivate: true})
	if err != nil {
		t.Fatalf("Get: %v, want no error for a 404", err)
	}
	if res.Status != http.StatusNotFound {
		t.Errorf("status = %d, want 404", res.Status)
	}
	if string(res.Body) != page {
		t.Errorf("body = %q, want the error page", res.Body)
	}
	if res.ContentType != "text/html; charset=utf-8" {
		t.Errorf("content type = %q, want the header as sent", res.ContentType)
	}
}

// TestErrorHidesQueryString is the privacy rule: a read_page URL can carry a
// token, and the caller may well log whatever comes back.
func TestErrorHidesQueryString(t *testing.T) {
	const secret = "s3cr3t-token"
	cases := []struct {
		name string
		url  string
		opts Options
	}{
		{"blocked destination", "http://10.0.0.1/page?token=" + secret, Options{}},
		{"no host", "http:///page?token=" + secret, Options{}},
		// A bad escape in the path, not in the query: url.Parse keeps the
		// query raw, so anything put there would have been dialled for real.
		{"malformed", "http://93.184.216.34/%zz?token=" + secret, Options{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Get(testContext(t), tc.url, tc.opts)
			if err == nil {
				t.Fatal("Get: want an error")
			}
			if msg := err.Error(); strings.Contains(msg, secret) {
				t.Errorf("error = %q, want no query string", msg)
			}
		})
	}

	// A transport error carries a *url.Error with the whole URL in it, so it
	// has to be cleaned up as well. The listener is closed first, so the dial
	// is refused on loopback and no request leaves the machine.
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closed.URL
	closed.Close()

	_, err := Get(testContext(t), closedURL+"/page?token="+secret, Options{AllowPrivate: true})
	if err == nil {
		t.Fatal("Get: want a dial error")
	}
	if msg := err.Error(); strings.Contains(msg, secret) || strings.Contains(msg, "token=") {
		t.Errorf("error = %q, want no query string", msg)
	}
}
