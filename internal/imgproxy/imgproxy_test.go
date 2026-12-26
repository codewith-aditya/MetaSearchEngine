package imgproxy

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/netx"
)

// pngBytes is a stand-in for an image: the proxy never decodes the body, it
// only checks the declared type and the size.
var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("pixel"), 8)...)

// newTestProxy builds a proxy that is allowed to reach the loopback test
// servers. AllowPrivate is the test seam the assignment prescribes: without it
// every httptest URL would be refused before the request is made.
func newTestProxy(t *testing.T, opts Options) *Proxy {
	t.Helper()
	opts.AllowPrivate = true
	p, err := New(nil, opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return p
}

// imageServer serves pngBytes with the given content type.
func imageServer(t *testing.T, contentType string, body []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchHappyPath(t *testing.T) {
	var mu sync.Mutex
	var seen http.Header
	var hits atomic.Int64

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		mu.Lock()
		seen = r.Header.Clone()
		mu.Unlock()
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Set-Cookie", "tracker=1")
		_, _ = w.Write(pngBytes)
	}))
	t.Cleanup(srv.Close)

	p := newTestProxy(t, Options{})
	img, err := p.Fetch(context.Background(), srv.URL+"/gopher.png")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if img.Status != http.StatusOK {
		t.Errorf("status = %d, want 200", img.Status)
	}
	if img.ContentType != "image/png" {
		t.Errorf("content type = %q, want image/png", img.ContentType)
	}
	if !bytes.Equal(img.Body, pngBytes) {
		t.Errorf("body = %q, want the served bytes", img.Body)
	}

	mu.Lock()
	headers := seen
	mu.Unlock()
	if got := headers.Get("User-Agent"); got != UserAgent {
		t.Errorf("User-Agent = %q, want %q", got, UserAgent)
	}
	if got := headers.Get("Referer"); got != "" {
		t.Errorf("Referer = %q, want none", got)
	}
	if got := headers.Get("Cookie"); got != "" {
		t.Errorf("Cookie = %q, want none", got)
	}
	if got := headers.Get("Authorization"); got != "" {
		t.Errorf("Authorization = %q, want none", got)
	}

	// The second fetch is served from the cache: the upstream sees one request.
	again, err := p.Fetch(context.Background(), srv.URL+"/gopher.png")
	if err != nil {
		t.Fatalf("second Fetch: %v", err)
	}
	if !bytes.Equal(again.Body, img.Body) {
		t.Errorf("cached body differs from the first response")
	}
	if got := hits.Load(); got != 1 {
		t.Errorf("upstream hits = %d, want 1 (cache)", got)
	}
}

func TestFetchAcceptsSupportedTypes(t *testing.T) {
	served := map[string]string{
		"/jpg.png":   "image/jpeg",
		"/gif.png":   "image/gif",
		"/webp.png":  "image/webp",
		"/jpeg.png":  "image/jpeg",
		"/svg.png":   "image/svg+xml; charset=utf-8",
		"/avif.png":  "IMAGE/AVIF",
		"/weird.png": "image/png; boundary=something",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contentType, ok := served[r.URL.Path]
		if !ok {
			contentType = "image/png"
		}
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(pngBytes)
	}))
	t.Cleanup(srv.Close)

	p := newTestProxy(t, Options{})
	cases := []struct {
		path     string
		wantType string
	}{
		{path: "/jpg.png", wantType: "image/jpeg"},
		{path: "/gif.png", wantType: "image/gif"},
		{path: "/webp.png", wantType: "image/webp"},
		{path: "/jpeg.png", wantType: "image/jpeg"},
		{path: "/svg.png", wantType: "image/svg+xml"},
		{path: "/avif.png", wantType: "image/avif"},
		{path: "/weird.png", wantType: "image/png"},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			img, err := p.Fetch(context.Background(), srv.URL+tc.path)
			if err != nil {
				t.Fatalf("Fetch(%s): %v", tc.path, err)
			}
			if img.ContentType != tc.wantType {
				t.Errorf("content type = %q, want %q", img.ContentType, tc.wantType)
			}
		})
	}
}

func TestFetchRejectsNonImage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html><body>not an image</body></html>"))
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"error":"nope"}`))
		case "/bmp":
			w.Header().Set("Content-Type", "image/bmp")
			_, _ = w.Write(pngBytes)
		case "/missing":
			w.Header()["Content-Type"] = nil
			_, _ = w.Write(pngBytes)
		case "/garbage":
			w.Header().Set("Content-Type", "not a media type")
			_, _ = w.Write(pngBytes)
		default:
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(pngBytes)
		}
	}))
	t.Cleanup(srv.Close)

	p := newTestProxy(t, Options{})
	for _, path := range []string{"/html", "/json", "/bmp", "/missing", "/garbage", "/octet"} {
		t.Run(path, func(t *testing.T) {
			img, err := p.Fetch(context.Background(), srv.URL+path)
			if err == nil {
				t.Fatalf("Fetch(%s) = %+v, want an error", path, img)
			}
			if !errors.Is(err, ErrNotImage) {
				t.Fatalf("Fetch(%s) error = %v, want ErrNotImage", path, err)
			}
		})
	}
}

func TestFetchTooLarge(t *testing.T) {
	big := bytes.Repeat([]byte("x"), 8<<10)

	t.Run("announced", func(t *testing.T) {
		srv := imageServer(t, "image/png", big)
		p := newTestProxy(t, Options{MaxBytes: 256})
		_, err := p.Fetch(context.Background(), srv.URL+"/big.png")
		if !errors.Is(err, ErrTooLarge) {
			t.Fatalf("error = %v, want ErrTooLarge", err)
		}
	})

	t.Run("streamed", func(t *testing.T) {
		// Flushing first means no Content-Length, so the cap has to come from
		// the read and not from the announced size.
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			flusher, ok := w.(http.Flusher)
			if !ok {
				t.Fatalf("test server cannot flush")
			}
			w.WriteHeader(http.StatusOK)
			flusher.Flush()
			for i := 0; i < len(big); i += 512 {
				if _, err := w.Write(big[i : i+512]); err != nil {
					return
				}
			}
		}))
		t.Cleanup(srv.Close)

		p := newTestProxy(t, Options{MaxBytes: 256})
		_, err := p.Fetch(context.Background(), srv.URL+"/big.png")
		if !errors.Is(err, ErrTooLarge) {
			t.Fatalf("error = %v, want ErrTooLarge", err)
		}
	})

	t.Run("exactly at the limit", func(t *testing.T) {
		body := bytes.Repeat([]byte("y"), 256)
		srv := imageServer(t, "image/png", body)
		p := newTestProxy(t, Options{MaxBytes: 256})
		img, err := p.Fetch(context.Background(), srv.URL+"/edge.png")
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		if len(img.Body) != 256 {
			t.Errorf("body length = %d, want 256", len(img.Body))
		}
	})
}

func TestFetchBlocksLoopbackByDefault(t *testing.T) {
	srv := imageServer(t, "image/png", pngBytes)

	// AllowPrivate stays false: this is the deployed configuration.
	p, err := New(nil, Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	t.Run("ip literal on port 80", func(t *testing.T) {
		// Port 80 keeps the port rule out of the way, so the refusal has to
		// come from the address rule.
		_, err := p.Fetch(context.Background(), "http://127.0.0.1/thumb.png")
		if !errors.Is(err, ErrBlockedURL) {
			t.Fatalf("error = %v, want ErrBlockedURL", err)
		}
		if !strings.Contains(err.Error(), "loopback") {
			t.Errorf("error = %v, want it to name the loopback rule", err)
		}
	})

	t.Run("ipv6 loopback", func(t *testing.T) {
		_, err := p.Fetch(context.Background(), "http://[::1]/thumb.png")
		if !errors.Is(err, ErrBlockedURL) {
			t.Fatalf("error = %v, want ErrBlockedURL", err)
		}
	})

	t.Run("localhost name", func(t *testing.T) {
		_, err := p.Fetch(context.Background(), "http://localhost/thumb.png")
		if !errors.Is(err, ErrBlockedURL) {
			t.Fatalf("error = %v, want ErrBlockedURL", err)
		}
	})

	t.Run("test server port", func(t *testing.T) {
		_, err := p.Fetch(context.Background(), srv.URL+"/thumb.png")
		if !errors.Is(err, ErrBlockedURL) {
			t.Fatalf("error = %v, want ErrBlockedURL", err)
		}
	})

	t.Run("private network", func(t *testing.T) {
		for _, target := range []string{
			"http://10.1.2.3/x.png",
			"http://172.16.0.9/x.png",
			"http://192.168.1.1/x.png",
			"http://169.254.169.254/latest/meta-data/",
			"http://[fc00::1]/x.png",
			"http://[fe80::1]/x.png",
			"http://0.0.0.0/x.png",
		} {
			if _, err := p.Fetch(context.Background(), target); !errors.Is(err, ErrBlockedURL) {
				t.Errorf("Fetch(%s) error = %v, want ErrBlockedURL", target, err)
			}
		}
	})
}

// TestFetchRedirectTargetRechecked is the reason the seams exist: on this
// machine every listener is on loopback, so the first hop has to be presented
// as a public name for a redirect to be reachable at all. Every redirect
// target is then refused by the ordinary rules, before a connection is made to
// it.
func TestFetchRedirectTargetRechecked(t *testing.T) {
	cases := []struct {
		name     string
		location string
		want     string
	}{
		{name: "loopback", location: "http://127.0.0.1/steal.png", want: "loopback"},
		{name: "private network", location: "http://10.1.2.3/steal.png", want: "private"},
		{name: "non-standard port", location: "https://example.com:2083/steal.png", want: "2083"},
		{name: "file scheme", location: "file:///etc/passwd", want: "scheme"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var dials atomic.Int64
			var started atomic.Bool

			redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				started.Store(true)
				http.Redirect(w, r, tc.location, http.StatusFound)
			}))
			t.Cleanup(redirector.Close)

			// The deployed configuration: private addresses are refused.
			p, err := New(nil, Options{})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			local := redirector.Listener.Addr().String()
			p.seams = &testSeams{
				lookup: func(ctx context.Context, host string) ([]net.IPAddr, error) {
					if host != "img.test" {
						return nil, errors.New("unexpected lookup for " + host)
					}
					// TEST-NET-3: public, unroutable, and not on the block list.
					return []net.IPAddr{{IP: net.ParseIP("203.0.113.10")}}, nil
				},
				dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
					dials.Add(1)
					var d net.Dialer
					return d.DialContext(ctx, network, local)
				},
			}

			img, err := p.Fetch(context.Background(), "http://img.test/thumb.png")
			if err == nil {
				t.Fatalf("Fetch followed the redirect to %s: %+v", tc.location, img)
			}
			if !errors.Is(err, ErrBlockedURL) {
				t.Fatalf("error = %v, want ErrBlockedURL", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want it to mention %q", err, tc.want)
			}
			if !started.Load() {
				t.Error("the first hop never ran, so the redirect was not exercised")
			}
			if got := dials.Load(); got != 1 {
				t.Errorf("dials = %d, want 1 (the redirect target must not be dialled)", got)
			}
		})
	}
}

// TestFetchFollowsAllowedRedirect proves the refusal above comes from the
// policy and not from redirects being broken in general, and that the proxy
// keeps its hands off the Referer on the second hop.
func TestFetchFollowsAllowedRedirect(t *testing.T) {
	var mu sync.Mutex
	var second http.Header

	final := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		second = r.Header.Clone()
		mu.Unlock()
		w.Header().Set("Content-Type", "image/gif")
		_, _ = w.Write(pngBytes)
	}))
	t.Cleanup(final.Close)

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, final.URL+"/final.gif", http.StatusFound)
	}))
	t.Cleanup(redirector.Close)

	p := newTestProxy(t, Options{})
	img, err := p.Fetch(context.Background(), redirector.URL+"/start.png")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if img.ContentType != "image/gif" {
		t.Errorf("content type = %q, want image/gif", img.ContentType)
	}
	mu.Lock()
	headers := second
	mu.Unlock()
	if got := headers.Get("Referer"); got != "" {
		t.Errorf("Referer on the redirect = %q, want none", got)
	}
}

func TestFetchRedirectLoopStopped(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+"/loop.png", http.StatusFound)
	}))
	t.Cleanup(srv.Close)

	p := newTestProxy(t, Options{})
	_, err := p.Fetch(context.Background(), srv.URL+"/loop.png")
	if !errors.Is(err, ErrBlockedURL) {
		t.Fatalf("error = %v, want ErrBlockedURL", err)
	}
	if !strings.Contains(err.Error(), "redirect") {
		t.Errorf("error = %v, want it to name the redirect limit", err)
	}
}

func TestFetchRejectsCredentialsInURL(t *testing.T) {
	srv := imageServer(t, "image/png", pngBytes)
	p := newTestProxy(t, Options{})

	for _, raw := range []string{
		srv.URL + "/a.png", // control: the same URL without credentials works
	} {
		if _, err := p.Fetch(context.Background(), raw); err != nil {
			t.Fatalf("control Fetch(%s): %v", raw, err)
		}
	}
	for _, target := range []string{
		"http://user:pass@127.0.0.1/a.png",
		"http://user@127.0.0.1/a.png",
		"http://user:pass@" + strings.TrimPrefix(srv.URL, "http://") + "/a.png",
	} {
		_, err := p.Fetch(context.Background(), target)
		if !errors.Is(err, ErrBlockedURL) {
			t.Errorf("Fetch(%s) error = %v, want ErrBlockedURL", target, err)
		}
	}
}

func TestFetchRejectsBadSchemes(t *testing.T) {
	p := newTestProxy(t, Options{})
	for _, target := range []string{
		"file:///etc/passwd",
		"file:///C:/Windows/win.ini",
		"gopher://127.0.0.1:70/_",
		"data:image/png;base64,iVBORw0KGgo=",
		"javascript:alert(1)",
		"ftp://example.com/x.png",
		"//127.0.0.1/x.png",
		"   ",
		"",
	} {
		img, err := p.Fetch(context.Background(), target)
		if err == nil {
			t.Errorf("Fetch(%q) = %+v, want an error", target, img)
			continue
		}
		if !errors.Is(err, ErrBlockedURL) {
			t.Errorf("Fetch(%q) error = %v, want ErrBlockedURL", target, err)
		}
	}
}

func TestFetchHostNotAllowed(t *testing.T) {
	srv := imageServer(t, "image/png", pngBytes)

	p := newTestProxy(t, Options{AllowedHosts: []string{"Images.Example.COM."}})
	if _, err := p.Fetch(context.Background(), srv.URL+"/a.png"); !errors.Is(err, ErrHostNotAllowed) {
		t.Fatalf("error = %v, want ErrHostNotAllowed", err)
	}

	// The allow-list is normalised, so the lower-case name matches and the
	// address rules then decide.
	if !p.hostAllowed("images.example.com") {
		t.Error("images.example.com should match Images.Example.COM.")
	}
	if p.hostAllowed("evil.test") {
		t.Error("evil.test should not match the allow-list")
	}

	wildcard := newTestProxy(t, Options{AllowedHosts: []string{"*.example.com"}})
	if !wildcard.hostAllowed("cdn.example.com") {
		t.Error("cdn.example.com should match *.example.com")
	}
	if wildcard.hostAllowed("example.com") {
		t.Error("example.com should not match *.example.com")
	}
	if wildcard.hostAllowed("evilexample.com") {
		t.Error("evilexample.com should not match *.example.com")
	}
}

func TestFetchUpstreamStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "gone", http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)

	p := newTestProxy(t, Options{})
	_, err := p.Fetch(context.Background(), srv.URL+"/missing.png")
	if err == nil {
		t.Fatal("Fetch of a 404 succeeded")
	}
	for _, sentinel := range []error{ErrBlockedURL, ErrHostNotAllowed, ErrTooLarge, ErrNotImage} {
		if errors.Is(err, sentinel) {
			t.Errorf("error = %v, want a plain upstream error, not %v", err, sentinel)
		}
	}
}

func TestFetchTimeout(t *testing.T) {
	// The deadline is ours, so this does not depend on the test server's
	// scheduling: the context expires while the handler is still thinking.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	t.Cleanup(srv.Close)

	p := newTestProxy(t, Options{Timeout: 100 * time.Millisecond})
	start := time.Now()
	if _, err := p.Fetch(context.Background(), srv.URL+"/slow.png"); err == nil {
		t.Fatal("Fetch of a stalled server succeeded")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Fetch took %s, want it bounded by the 100ms timeout", elapsed)
	}
}

func TestValidateURL(t *testing.T) {
	strict, err := New(nil, Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	private := newTestProxy(t, Options{})

	cases := []struct {
		name    string
		raw     string
		proxy   *Proxy
		wantErr error
		wantURL string
	}{
		{name: "plain http", raw: "http://example.com/x.png", proxy: strict, wantURL: "http://example.com/x.png"},
		{name: "plain https", raw: "https://example.com/x.png", proxy: strict, wantURL: "https://example.com/x.png"},
		{name: "port 80", raw: "http://example.com:80/x.png", proxy: strict, wantURL: "http://example.com:80/x.png"},
		{name: "port 443 on http", raw: "http://example.com:443/x.png", proxy: strict, wantURL: "http://example.com:443/x.png"},
		{name: "canonicalised", raw: "HTTP://Example.COM/x.png#frag", proxy: strict, wantURL: "http://example.com/x.png"},
		{name: "non-standard port", raw: "http://example.com:8080/x.png", proxy: strict, wantErr: ErrBlockedURL},
		{name: "ssh port", raw: "https://example.com:22/x.png", proxy: strict, wantErr: ErrBlockedURL},
		{name: "port 0", raw: "http://example.com:0/x.png", proxy: strict, wantErr: ErrBlockedURL},
		{name: "non-standard port allowed for tests", raw: "http://127.0.0.1:8080/x.png", proxy: private, wantURL: "http://127.0.0.1:8080/x.png"},
		{name: "empty host", raw: "http:///x.png", proxy: strict, wantErr: ErrBlockedURL},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.proxy.validateURL(tc.raw)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("validateURL(%q) error = %v, want %v", tc.raw, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("validateURL(%q): %v", tc.raw, err)
			}
			if got.String() != tc.wantURL {
				t.Errorf("validateURL(%q) = %q, want %q", tc.raw, got.String(), tc.wantURL)
			}
		})
	}
}

func TestCheckIP(t *testing.T) {
	p, err := New(nil, Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	blocked := []string{
		"127.0.0.1",
		"127.255.255.254",
		"0.0.0.0",
		"0.1.2.3",
		"10.0.0.1",
		"172.16.0.1",
		"172.31.255.255",
		"192.168.0.1",
		"169.254.169.254",
		"100.64.0.1",
		"192.0.0.5",
		"198.18.0.1",
		"240.0.0.1",
		"255.255.255.255",
		"224.0.0.1",
		"::1",
		"::",
		"fe80::1",
		"fc00::1",
		"fd12:3456:789a::1",
		"ff02::1",
		"::ffff:127.0.0.1",
		"::ffff:10.0.0.1",
	}
	allowed := []string{
		"8.8.8.8",
		"93.184.216.34",
		"203.0.113.10", // TEST-NET-3 stays fetchable: it is not local
		"172.32.0.1",   // just outside 172.16/12
		"2a00:1450:4001:82f::200e",
	}
	for _, raw := range blocked {
		if err := p.checkIP(net.ParseIP(raw)); !errors.Is(err, ErrBlockedURL) {
			t.Errorf("checkIP(%s) = %v, want ErrBlockedURL", raw, err)
		}
	}
	for _, raw := range allowed {
		if err := p.checkIP(net.ParseIP(raw)); err != nil {
			t.Errorf("checkIP(%s) = %v, want nil", raw, err)
		}
	}

	// The seam is for tests and must not leak into the rules.
	loose := newTestProxy(t, Options{})
	if err := loose.checkIP(net.ParseIP("127.0.0.1")); err != nil {
		t.Errorf("checkIP(127.0.0.1) with AllowPrivate = %v, want nil", err)
	}
}

// TestDialRefusesPrivateAddress exercises the check that defeats DNS rebinding:
// even if a name passed the earlier check, the dialler re-validates the address
// it is about to connect to.
func TestDialRefusesPrivateAddress(t *testing.T) {
	p, err := New(nil, Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, addr := range []string{"127.0.0.1:80", "10.0.0.1:443", "[::1]:80", "169.254.169.254:80"} {
		conn, err := p.dialContext(context.Background(), "tcp", addr)
		if conn != nil {
			_ = conn.Close()
		}
		if !errors.Is(err, ErrBlockedURL) {
			t.Errorf("dialContext(%s) = %v, want ErrBlockedURL", addr, err)
		}
	}
	// A non-standard port is refused before any connection is attempted.
	if _, err := p.dialContext(context.Background(), "tcp", "example.com:8080"); !errors.Is(err, ErrBlockedURL) {
		t.Errorf("dialContext(example.com:8080) = %v, want ErrBlockedURL", err)
	}
}

func TestNewDefaultsAndValidation(t *testing.T) {
	p, err := New(nil, Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if p.maxBytes != DefaultMaxBytes {
		t.Errorf("maxBytes = %d, want %d", p.maxBytes, int64(DefaultMaxBytes))
	}
	if p.timeout != DefaultTimeout {
		t.Errorf("timeout = %s, want %s", p.timeout, DefaultTimeout)
	}
	if p.cache.limit != DefaultCacheEntries {
		t.Errorf("cache limit = %d, want %d", p.cache.limit, DefaultCacheEntries)
	}
	if p.allowPrivate {
		t.Error("AllowPrivate defaults to true")
	}
	if len(p.hosts) != 0 {
		t.Errorf("hosts = %v, want none", p.hosts)
	}
	if p.client.Jar != nil {
		t.Error("the proxy kept a cookie jar")
	}
	if p.client.Transport.(*http.Transport).Proxy != nil {
		t.Error("the proxy honours HTTP_PROXY, which would bypass the address checks")
	}

	if _, err := New(nil, Options{MaxBytes: -1}); err == nil {
		t.Error("negative MaxBytes was accepted")
	}
	if _, err := New(nil, Options{Timeout: -time.Second}); err == nil {
		t.Error("negative Timeout was accepted")
	}
	if _, err := New(nil, Options{CacheEntries: -1}); err == nil {
		t.Error("negative CacheEntries was accepted")
	}

	// The handler wires the shared outgoing client; the proxy must accept it.
	shared, err := New(netx.NewClient(config.Outgoing{}), Options{MaxBytes: 1024})
	if err != nil {
		t.Fatalf("New with a netx client: %v", err)
	}
	if shared.upstream == nil {
		t.Error("the netx client was dropped")
	}
	if shared.maxBytes != 1024 {
		t.Errorf("maxBytes = %d, want 1024", shared.maxBytes)
	}
}

func TestCacheIsBounded(t *testing.T) {
	c := newCache(2)
	c.put("a", &Image{Body: []byte("a"), ContentType: "image/png", Status: http.StatusOK})
	c.put("b", &Image{Body: []byte("b"), ContentType: "image/png", Status: http.StatusOK})
	if _, ok := c.get("a"); !ok {
		t.Fatal("a was not cached")
	}
	// b is now the oldest; storing c must evict it.
	c.put("c", &Image{Body: []byte("c"), ContentType: "image/png", Status: http.StatusOK})
	if got := c.len(); got != 2 {
		t.Errorf("cache length = %d, want 2", got)
	}
	if _, ok := c.get("b"); ok {
		t.Error("b was not evicted")
	}
	if _, ok := c.get("a"); !ok {
		t.Error("a should have survived: it was read after b")
	}

	// The same through Fetch: three distinct URLs, two kept.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte(r.URL.Path))
	}))
	t.Cleanup(srv.Close)

	p := newTestProxy(t, Options{CacheEntries: 2})
	for _, path := range []string{"/one.png", "/two.png", "/three.png"} {
		if _, err := p.Fetch(context.Background(), srv.URL+path); err != nil {
			t.Fatalf("Fetch(%s): %v", path, err)
		}
	}
	if got := p.cache.len(); got != 2 {
		t.Errorf("cache length after three fetches = %d, want 2", got)
	}
	if _, ok := p.cache.get(srv.URL + "/one.png"); ok {
		t.Error("the oldest fetch was not evicted")
	}
}

func TestFetchCancelledContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	t.Cleanup(srv.Close)

	p := newTestProxy(t, Options{Timeout: time.Minute})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Fetch(ctx, srv.URL+"/slow.png"); err == nil {
		t.Fatal("Fetch with a cancelled context succeeded")
	}
}
