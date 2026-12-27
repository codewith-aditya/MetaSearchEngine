// SPDX-License-Identifier: AGPL-3.0-or-later

// Package safefetch fetches a URL a user supplied, from a server the user does
// not control, without turning that server into an SSRF proxy.
//
// Everything here is written on that assumption. The scheme and the host are
// checked before a request is made, and every address the host resolves to is
// checked as well; one bad answer refuses the whole name, because keeping the
// addresses that pass is how a split-horizon resolver walks an attacker into
// the private network. The same checks run again on every redirect hop: a 302
// to http://169.254.169.254/ is the cheapest way around a check that only
// looked at the URL the user typed. They run a third time in the dialer, which
// connects to an address that has already been vetted instead of asking the
// resolver again, which is the defence against DNS rebinding, where the second
// answer to the same question is the private one.
//
// The package logs nothing. The URL behind read_page can carry a private token
// in its query string, so errors name the host and the reason and never the
// path or the query.
package safefetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	// defaultTimeout bounds one fetch: resolution, dial, handshake, headers
	// and body included.
	defaultTimeout = 10 * time.Second

	// defaultMaxBytes is how much of a page the caller gets when it does not
	// ask for another limit.
	defaultMaxBytes int64 = 2 << 20 // 2 MiB

	// hardMaxBytes is the ceiling a caller cannot raise. The body is on its
	// way into a model's context, and a caller that asks for a gigabyte is
	// asking for an out-of-memory kill.
	hardMaxBytes int64 = 8 << 20 // 8 MiB

	// defaultUserAgent names this project, so a site owner who finds the
	// traffic in a log has somewhere to complain.
	defaultUserAgent = "metasucherengine/0.1 (+mcp read_page)"

	// maxRedirects is how many hops one fetch may follow.
	maxRedirects = 5

	// acceptHeader is what a reader of a page asks for.
	acceptHeader = "text/html,application/xhtml+xml,application/xml;q=0.9,text/plain;q=0.8,*/*;q=0.5"
)

// ErrBlocked marks a destination this package refuses to fetch: a scheme that
// is not http or https, a host that is loopback by name, an address that is
// not public, or a redirect that lands on one of those. It is a decision about
// the URL, not a transport failure, so callers test it with errors.Is and
// answer 403 rather than 502.
var ErrBlocked = errors.New("destination is not allowed")

// Options is the policy for one fetch. The zero value is usable and is what
// the MCP server passes.
type Options struct {
	// Timeout bounds the whole fetch, redirects and body included. Zero means
	// ten seconds.
	Timeout time.Duration
	// MaxBytes caps the body. Zero means 2 MiB; anything above 8 MiB is
	// lowered to 8 MiB, because a caller cannot raise the ceiling.
	MaxBytes int64
	// UserAgent identifies the fetch. Empty means the project's own name.
	UserAgent string
	// AllowPrivate skips the address rules so the tests can reach a server on
	// loopback. It never skips the scheme rules or the redirect rules. A
	// deployment must leave it false.
	AllowPrivate bool
	// Client, when set, contributes its timeouts, its cookie jar and its TLS
	// configuration. Its transport is cloned where that is possible, but the
	// dialer, the proxy and the redirect policy always come from this package,
	// since those are the three places the checks could be bypassed. The
	// client itself is never modified, so two concurrent fetches may share one.
	Client *http.Client
}

// Result is one completed fetch. It is returned for a 4xx or a 5xx as well: a
// page that answers 404 is an answer the caller reports, not an error.
type Result struct {
	// URL is the URL that was finally fetched, after redirects. It is the
	// only place a URL with its query string is handed back.
	URL string
	// Status is the response status code.
	Status int
	// ContentType is the Content-Type header as the server sent it,
	// parameters included, so the caller can read the charset. Empty when the
	// server sent none.
	ContentType string
	// Body is the response body, at most MaxBytes long.
	Body []byte
	// Truncated reports that the body was longer than MaxBytes and was cut.
	Truncated bool
}

// Get fetches rawURL under the policy in opts. A refused destination returns
// an error that wraps ErrBlocked; a transport failure returns a transport
// error; a response of any status returns a Result and no error.
func Get(ctx context.Context, rawURL string, opts Options) (Result, error) {
	f := newFetcher(opts)
	// Every fetch gets its own connection pool, and the pool dies with the
	// fetch: a tool used once a minute has no use for idle sockets held open
	// in the process.
	defer f.transport.CloseIdleConnections()

	target, err := f.checkURL(rawURL)
	if err != nil {
		return Result{}, err
	}

	// The deadline covers name resolution, the handshake, the headers and the
	// body read, so a host that dribbles bytes cannot hold the caller open.
	ctx, cancel := context.WithTimeout(ctx, f.timeout)
	defer cancel()

	if err := f.vet(ctx, target); err != nil {
		return Result{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		// The URL has already passed the shape checks, so what is left is a
		// request-shape problem. Report the reason without the URL.
		return Result{}, fmt.Errorf("%w: %s", ErrBlocked, stripURLError(err))
	}
	req.Header.Set("User-Agent", f.userAgent)
	req.Header.Set("Accept", acceptHeader)

	resp, err := f.do(req)
	if err != nil {
		return Result{}, err
	}
	defer func() {
		// Drain a little so the connection ends cleanly, then close.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		_ = resp.Body.Close()
	}()

	finalURL := target.String()
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	res := Result{
		URL:         finalURL,
		Status:      resp.StatusCode,
		ContentType: strings.TrimSpace(resp.Header.Get("Content-Type")),
	}

	// One byte past the limit separates "the body was exactly the limit" from
	// "there was more", without reading the rest of it. Content-Length is not
	// consulted on either side: a large one is not a reason to fail, and a
	// small one is not a reason to believe the read is complete.
	body, err := io.ReadAll(io.LimitReader(resp.Body, f.maxBytes+1))
	if err != nil {
		return Result{}, fmt.Errorf("read %s: %w", target.Hostname(), err)
	}
	if int64(len(body)) > f.maxBytes {
		res.Truncated = true
		body = body[:f.maxBytes]
	}
	res.Body = body
	return res, nil
}

// fetcher is the state of a single Get call. It is created per call and never
// shared, which is why the vetted addresses need a mutex only against the
// transport's own goroutines.
type fetcher struct {
	timeout      time.Duration
	maxBytes     int64
	userAgent    string
	allowPrivate bool
	dialer       *net.Dialer
	transport    *http.Transport
	client       *http.Client

	// mu guards vetted, which the dialer reads while the caller may still be
	// following redirects.
	mu sync.Mutex
	// vetted holds host name -> the addresses that passed the rules, so the
	// dialer connects to a check that already happened.
	vetted map[string][]net.IP
}

func newFetcher(opts Options) *fetcher {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxBytes
	}
	if maxBytes > hardMaxBytes {
		maxBytes = hardMaxBytes
	}
	userAgent := strings.TrimSpace(opts.UserAgent)
	if userAgent == "" {
		userAgent = defaultUserAgent
	}

	f := &fetcher{
		timeout:      timeout,
		maxBytes:     maxBytes,
		userAgent:    userAgent,
		allowPrivate: opts.AllowPrivate,
		dialer:       &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second},
		vetted:       make(map[string][]net.IP, 1),
	}
	f.transport = f.newTransport(opts.Client)
	f.client = &http.Client{Transport: f.transport, CheckRedirect: f.checkRedirect}
	if opts.Client != nil {
		// The caller's client is copied field by field, never written to: two
		// fetches running at once may share one injected client, and mutating
		// it would be a data race. Its timeout and jar are honoured; the
		// transport and the redirect policy are not negotiable.
		f.client.Timeout = opts.Client.Timeout
		f.client.Jar = opts.Client.Jar
	}
	return f
}

// newTransport builds the transport the fetch runs on. A caller-supplied
// transport contributes its TLS configuration and its timeouts, but the
// proxy and every dialer are this package's, because an outside dialer would
// open the connection without passing the address rules.
func (f *fetcher) newTransport(base *http.Client) *http.Transport {
	var t *http.Transport
	if base != nil {
		if existing, ok := base.Transport.(*http.Transport); ok && existing != nil {
			t = existing.Clone()
		}
	}
	if t == nil {
		t = &http.Transport{
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          8,
			MaxIdleConnsPerHost:   4,
			IdleConnTimeout:       30 * time.Second,
			ExpectContinueTimeout: time.Second,
		}
	}
	// A proxy opens the connection on our behalf, so the address vetted here
	// would be the proxy's and the target's would never be looked at.
	t.Proxy = nil
	// Any of these would open the socket without DialContext, which is where
	// the rebinding defence lives.
	t.Dial = nil
	t.DialTLS = nil
	t.DialTLSContext = nil
	t.DialContext = f.dialContext
	// A zero value means no limit, which is the wrong default for a fetch
	// that must not outlive its deadline.
	if t.TLSHandshakeTimeout <= 0 {
		t.TLSHandshakeTimeout = f.timeout
	}
	if t.ResponseHeaderTimeout <= 0 {
		t.ResponseHeaderTimeout = f.timeout
	}
	return t
}

// checkURL applies the part of the policy that can be decided from the URL
// alone, and performs no I/O.
func (f *fetcher) checkURL(rawURL string) (*url.URL, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, fmt.Errorf("%w: empty url", ErrBlocked)
	}
	target, err := url.Parse(rawURL)
	if err != nil {
		// url.Parse embeds the whole URL in its error, query string included,
		// so only the inner reason is passed on.
		return nil, fmt.Errorf("%w: malformed url: %s", ErrBlocked, stripURLError(err))
	}
	if err := f.checkShape(target); err != nil {
		return nil, err
	}
	// A fragment is never sent to a server, and a host name is not case
	// sensitive. Canonicalising both keeps the request line and Result.URL
	// honest about what was asked for.
	target.Fragment, target.RawFragment = "", ""
	target.Host = strings.ToLower(target.Host)
	return target, nil
}

// checkShape decides everything a URL carries in itself: the scheme and the
// presence of a host. Redirect hops go through it too, which is the point.
func (f *fetcher) checkShape(target *url.URL) error {
	if target.Opaque != "" {
		// "javascript:alert(1)" and friends parse as an opaque URL with no
		// host; there is nothing here worth asking a server about.
		return fmt.Errorf("%w: opaque url", ErrBlocked)
	}
	switch scheme := strings.ToLower(target.Scheme); scheme {
	case "http", "https":
	default:
		// file:// reads the server's disk, ftp:// and gopher:// speak other
		// protocols from inside the network, data: and javascript: are for
		// browsers. None of them is a page.
		return fmt.Errorf("%w: scheme %q is not http or https", ErrBlocked, target.Scheme)
	}
	if target.Hostname() == "" {
		return fmt.Errorf("%w: url has no host", ErrBlocked)
	}
	return nil
}

// vet applies the rules that need the network: the loopback names, and every
// address the host resolves to. The addresses that pass are remembered for the
// dialer.
func (f *fetcher) vet(ctx context.Context, target *url.URL) error {
	host := target.Hostname()
	if err := f.checkHostName(host); err != nil {
		return err
	}
	ips, err := f.resolve(ctx, host)
	if err != nil {
		return err
	}
	f.remember(host, ips)
	return nil
}

// checkHostName refuses localhost before anyone resolves it. It is the loopback
// rule spelled as a name, so it is skipped with the address rules by
// AllowPrivate; production never sets that flag.
func (f *fetcher) checkHostName(host string) error {
	if f.allowPrivate {
		return nil
	}
	name := strings.TrimSuffix(strings.ToLower(host), ".")
	if name == "localhost" || strings.HasSuffix(name, ".localhost") {
		return fmt.Errorf("%w: host %q is loopback", ErrBlocked, name)
	}
	return nil
}

// resolve runs the address rule over every answer for host. An address literal
// is checked directly and costs no lookup.
func (f *fetcher) resolve(ctx context.Context, host string) ([]net.IP, error) {
	if f.allowPrivate {
		// Tests only: every address a test server listens on is loopback, and
		// the dialer goes straight to the name for those.
		return nil, nil
	}
	if ip := net.ParseIP(strings.TrimSuffix(host, ".")); ip != nil {
		if reason := blockedReason(ip); reason != "" {
			return nil, fmt.Errorf("%w: %s is %s", ErrBlocked, host, reason)
		}
		return []net.IP{ip}, nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		// A name that does not resolve is a broken URL, not a refused one, so
		// the caller can tell "this page is gone" from "this page is
		// forbidden".
		return nil, fmt.Errorf("resolve %s: %w", host, err)
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("%w: %s does not resolve", ErrBlocked, host)
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, addr := range addrs {
		if reason := blockedReason(addr.IP); reason != "" {
			return nil, fmt.Errorf("%w: %s resolves to %s, %s", ErrBlocked, host, addr.IP, reason)
		}
		ips = append(ips, addr.IP)
	}
	return ips, nil
}

// remember records the addresses that passed for host. An empty list is not
// recorded: it would read as "already vetted" to the dialer.
func (f *fetcher) remember(host string, ips []net.IP) {
	if len(ips) == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vetted[strings.ToLower(host)] = ips
}

// addresses returns the vetted addresses of host, resolving on demand for a
// host the URL checks have not seen yet. It never returns an address the rules
// have not passed.
func (f *fetcher) addresses(ctx context.Context, host string) ([]net.IP, error) {
	key := strings.ToLower(host)
	f.mu.Lock()
	ips, ok := f.vetted[key]
	f.mu.Unlock()
	if ok {
		return ips, nil
	}
	ips, err := f.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("%w: %s has no usable address", ErrBlocked, host)
	}
	f.remember(key, ips)
	return ips, nil
}

// blockedReason names why ip is not somewhere a public page can live, or
// returns "" when it is acceptable.
//
// The rules are the ones an SSRF guard is expected to apply: loopback (the
// server itself and everything next to it), private ranges including IPv6
// unique-local (the operator's network), link-local (the cloud metadata
// endpoint at 169.254.169.254 and its IPv6 siblings), unspecified, and
// multicast (one request, many hosts). IPv4-mapped IPv6 addresses are compared
// in their IPv4 form, so ::ffff:127.0.0.1 is refused like 127.0.0.1.
func blockedReason(ip net.IP) string {
	if ip == nil {
		return "not an address"
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	switch {
	case ip.IsUnspecified():
		return "the unspecified address"
	case ip.IsLoopback():
		return "a loopback address"
	case ip.IsPrivate():
		// RFC 1918 for IPv4, fc00::/7 for IPv6.
		return "a private address"
	case ip.IsLinkLocalUnicast():
		// 169.254.0.0/16 and fe80::/10. The first of those is where cloud
		// providers keep their credentials.
		return "a link-local address"
	case ip.IsMulticast():
		return "a multicast address"
	}
	return ""
}

// checkRedirect re-applies the whole policy to every hop.
func (f *fetcher) checkRedirect(req *http.Request, via []*http.Request) error {
	// via holds the requests already sent, so it has one element per followed
	// redirect: the sixth hop is where a chain stops being a redirect and
	// starts being a loop.
	if len(via) > maxRedirects {
		return fmt.Errorf("%w: more than %d redirects", ErrBlocked, maxRedirects)
	}
	if err := f.checkShape(req.URL); err != nil {
		return err
	}
	return f.vet(req.Context(), req.URL)
}

// dialContext is the check that defeats DNS rebinding: the socket is opened on
// an address that was vetted, never on the name, so a resolver that answers
// differently the second time changes nothing. TLS still verifies the
// certificate against the URL's host name, because http.Transport handshakes
// with the name it was asked for, not with the address that was dialled.
func (f *fetcher) dialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if f.allowPrivate {
		// Tests only. Nothing is vetted here, and the dialer may use the name,
		// because the whole purpose of the flag is to reach a test server on
		// loopback.
		return f.dialer.DialContext(ctx, network, addr)
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not host:port", ErrBlocked, addr)
	}
	ips, err := f.addresses(ctx, host)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for _, ip := range ips {
		conn, dialErr := f.dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, fmt.Errorf("dial %s: %w", host, lastErr)
}

// do sends the request and translates the client's error into one that names
// the host instead of repeating the URL: net/http wraps every failure in a
// *url.Error that prints the whole URL, query string and all.
func (f *fetcher) do(req *http.Request) (*http.Response, error) {
	resp, err := f.client.Do(req)
	if err == nil {
		return resp, nil
	}
	if errors.Is(err, ErrBlocked) {
		// Our own refusal, coming back through CheckRedirect or the dialer.
		return nil, stripURLError(err)
	}
	return nil, fmt.Errorf("fetch %s: %w", req.URL.Hostname(), stripURLError(err))
}

// stripURLError drops the *url.Error wrapper, and with it the URL net/http
// embedded. The wrapped error is preserved, so errors.Is still finds
// ErrBlocked and context.DeadlineExceeded.
func stripURLError(err error) error {
	var uerr *url.Error
	if errors.As(err, &uerr) {
		return uerr.Err
	}
	return err
}
