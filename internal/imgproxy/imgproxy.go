// Package imgproxy fetches remote images for the browser without letting the
// client aim the server at its own network.
//
// The url parameter of /image?url= is hostile input, and everything here is
// written on that assumption. The scheme, the credentials, the port and every
// address the host resolves to are checked before a connection is made; the
// dialer repeats the address check on the socket it is about to open, so a name
// that changes its answer between the two lookups (DNS rebinding) still never
// reaches a private address; and redirects are validated hop by hop, because a
// 302 to 127.0.0.1 is the cheapest way around a check that only looks at the
// URL the user typed.
//
// The package deliberately does not route requests through netx: SSRF
// protection needs to own the transport's DialContext, which netx keeps
// private.
package imgproxy

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"metasucherengine/internal/netx"
)

const (
	// DefaultMaxBytes caps one proxied image at 5 MiB.
	DefaultMaxBytes int64 = 5 << 20
	// DefaultTimeout bounds a whole fetch, redirects included.
	DefaultTimeout = 5 * time.Second
	// DefaultCacheEntries bounds the in-memory LRU.
	DefaultCacheEntries = 64
	// UserAgent identifies this proxy to the image host. It is deliberately
	// not one of netx's browser identities: a proxied image is fetched on
	// behalf of a reader and should be attributable, not disguised.
	UserAgent = "metasucherengine-imageproxy/1.0"
)

// maxRedirects is how many hops one fetch may follow.
const maxRedirects = 5

var (
	// ErrBlockedURL marks a URL the proxy refuses to fetch: a scheme that is
	// not http or https, credentials in the URL, a port that is not 80 or 443,
	// a host that resolves to an address that is not public unicast, or a
	// redirect that lands on one.
	ErrBlockedURL = errors.New("imgproxy: url is not allowed")
	// ErrHostNotAllowed marks a host outside Options.AllowedHosts.
	ErrHostNotAllowed = errors.New("imgproxy: host is not allowed")
	// ErrTooLarge marks a body bigger than Options.MaxBytes.
	ErrTooLarge = errors.New("imgproxy: image is larger than the limit")
	// ErrNotImage marks a response that is not one of the supported image
	// types, whatever the URL suggested it might be.
	ErrNotImage = errors.New("imgproxy: response is not a supported image")
)

// imageTypes are the media types the proxy will hand to a browser. Anything
// else — text/html, application/json, image/bmp — is refused rather than
// relayed: an image proxy that passes other types through is a content
// delivery service for whatever an attacker hosts.
var imageTypes = map[string]bool{
	"image/jpeg":    true,
	"image/jpg":     true, // not standard, but served widely
	"image/png":     true,
	"image/gif":     true,
	"image/webp":    true,
	"image/avif":    true,
	"image/svg+xml": true,
}

// blockedNetworks are the IPv4 ranges net.IP's predicates miss but that no
// image host legitimately lives in.
var blockedNetworks = []*net.IPNet{
	mustCIDR("0.0.0.0/8"),     // "this network", 0.0.0.0/32 included
	mustCIDR("100.64.0.0/10"), // carrier-grade NAT
	mustCIDR("192.0.0.0/24"),  // IETF protocol assignments
	mustCIDR("198.18.0.0/15"), // benchmarking
	mustCIDR("240.0.0.0/4"),   // reserved, 255.255.255.255 included
}

func mustCIDR(s string) *net.IPNet {
	_, network, err := net.ParseCIDR(s)
	if err != nil {
		panic("imgproxy: bad built-in CIDR " + s)
	}
	return network
}

// Options configures a Proxy. The zero value is usable: New fills in the
// defaults.
type Options struct {
	// MaxBytes caps one image body (default DefaultMaxBytes).
	MaxBytes int64
	// Timeout bounds one fetch, redirects included (default DefaultTimeout).
	Timeout time.Duration
	// CacheEntries is how many successful fetches are remembered (default
	// DefaultCacheEntries).
	CacheEntries int
	// AllowPrivate disables the address and port rules. It exists for the
	// tests, which can only listen on loopback; a deployment must never set
	// it.
	AllowPrivate bool
	// AllowedHosts, when non-empty, restricts fetching to these host names.
	// An entry written as "*.example.com" also allows its subdomains. Empty
	// means any host that passes the address rules.
	AllowedHosts []string
}

// Image is one successful fetch.
type Image struct {
	// Body is the image. It is shared with the cache, so treat it as
	// read-only.
	Body []byte
	// ContentType is the media type without parameters, e.g. "image/png".
	ContentType string
	// Status is the upstream status, always http.StatusOK here.
	Status int
}

// Proxy fetches images under the SSRF policy described in the package
// documentation. It is safe for concurrent use.
type Proxy struct {
	// upstream is the shared outgoing client the caller already owns. It is
	// kept so the caller has one place for its HTTP configuration, but it is
	// never used to fetch: netx hides its transport, and this package must
	// control DialContext itself.
	upstream *netx.Client

	client       *http.Client
	dialer       *net.Dialer
	maxBytes     int64
	timeout      time.Duration
	allowPrivate bool
	hosts        []string
	cache        *cache

	// seams replaces name resolution and dialling in tests; nil in production.
	seams *testSeams
}

// testSeams substitutes name resolution and dialling. The tests need a
// listener behind a "public" hostname to exercise the redirect path, and every
// address of the machine running them is loopback or private, which the
// production rules refuse. Nothing in production sets this field: the system
// resolver and the checked dialer run instead.
type testSeams struct {
	lookup func(ctx context.Context, host string) ([]net.IPAddr, error)
	dial   func(ctx context.Context, network, addr string) (net.Conn, error)
}

// New builds a proxy. The client argument may be nil; it is retained for the
// caller's convenience and is not used for fetching (see Proxy.upstream).
func New(client *netx.Client, opts Options) (*Proxy, error) {
	if opts.MaxBytes < 0 {
		return nil, fmt.Errorf("imgproxy: MaxBytes must not be negative")
	}
	if opts.Timeout < 0 {
		return nil, fmt.Errorf("imgproxy: Timeout must not be negative")
	}
	if opts.CacheEntries < 0 {
		return nil, fmt.Errorf("imgproxy: CacheEntries must not be negative")
	}
	if opts.MaxBytes == 0 {
		opts.MaxBytes = DefaultMaxBytes
	}
	if opts.Timeout == 0 {
		opts.Timeout = DefaultTimeout
	}
	if opts.CacheEntries == 0 {
		opts.CacheEntries = DefaultCacheEntries
	}

	p := &Proxy{
		upstream:     client,
		dialer:       &net.Dialer{Timeout: opts.Timeout, KeepAlive: 30 * time.Second},
		maxBytes:     opts.MaxBytes,
		timeout:      opts.Timeout,
		allowPrivate: opts.AllowPrivate,
		hosts:        normalizeHosts(opts.AllowedHosts),
		cache:        newCache(opts.CacheEntries),
	}

	p.client = &http.Client{
		Transport: &http.Transport{
			// No environment proxy: a proxy would open the connection on our
			// behalf and the address checks in DialContext would never run.
			Proxy:                 nil,
			DialContext:           p.dialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          16,
			MaxIdleConnsPerHost:   4,
			IdleConnTimeout:       30 * time.Second,
			TLSHandshakeTimeout:   opts.Timeout,
			ResponseHeaderTimeout: opts.Timeout,
			ExpectContinueTimeout: time.Second,
		},
		// No cookie jar: an image host must not be able to set a cookie that
		// comes back with the next proxied image.
		Jar:           nil,
		CheckRedirect: p.checkRedirect,
	}
	return p, nil
}

// Fetch retrieves rawURL, validates the response and returns the image. Every
// failure is either one of the exported sentinels or an upstream/transport
// error, so callers can map a status without inspecting strings.
func (p *Proxy) Fetch(ctx context.Context, rawURL string) (*Image, error) {
	target, err := p.validateURL(rawURL)
	if err != nil {
		return nil, err
	}

	key := target.String()
	if img, ok := p.cache.get(key); ok {
		return img, nil
	}

	// The deadline covers name resolution, the handshake, the header phase and
	// the body read, so a host that dribbles bytes cannot hold a handler open.
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	if err := p.resolveAndCheck(ctx, target.Hostname()); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, key, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBlockedURL, err)
	}
	// No Referer and no cookies: the image host learns what is in the URL and
	// nothing about the page the reader came from.
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "image/avif,image/webp,image/jpeg,image/png,image/gif,image/svg+xml,*/*;q=0.5")

	resp, err := p.client.Do(req)
	if err != nil {
		// Blocked and disallowed hosts must stay distinguishable from a plain
		// upstream failure: the handler answers 403 for one and 502 for the
		// other.
		if errors.Is(err, ErrBlockedURL) || errors.Is(err, ErrHostNotAllowed) {
			return nil, err
		}
		return nil, fmt.Errorf("fetch image: %w", err)
	}
	defer func() {
		// Drain a little so the connection can be reused, then close.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream answered %d", resp.StatusCode)
	}

	contentType := resp.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return nil, fmt.Errorf("%w: %q", ErrNotImage, contentType)
	}
	mediaType = strings.ToLower(mediaType)
	if !strings.HasPrefix(mediaType, "image/") || !imageTypes[mediaType] {
		return nil, fmt.Errorf("%w: %s", ErrNotImage, mediaType)
	}

	if resp.ContentLength > p.maxBytes {
		return nil, fmt.Errorf("%w: %d bytes announced", ErrTooLarge, resp.ContentLength)
	}
	// One byte past the limit tells us the body is too big without reading the
	// whole of it; a Content-Length can lie, so the read is capped as well.
	body, err := io.ReadAll(io.LimitReader(resp.Body, p.maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read image: %w", err)
	}
	if int64(len(body)) > p.maxBytes {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrTooLarge, p.maxBytes)
	}
	if len(body) == 0 {
		return nil, fmt.Errorf("%w: empty body", ErrNotImage)
	}

	img := &Image{Body: body, ContentType: mediaType, Status: resp.StatusCode}
	p.cache.put(key, img)
	return img, nil
}

// validateURL applies the URL half of the policy and returns the URL used for
// the request and the cache key. It performs no I/O.
func (p *Proxy) validateURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("%w: empty url", ErrBlockedURL)
	}
	target, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBlockedURL, err)
	}
	if err := p.checkURLShape(target); err != nil {
		return nil, err
	}
	if !p.hostAllowed(target.Hostname()) {
		return nil, fmt.Errorf("%w: %s", ErrHostNotAllowed, target.Hostname())
	}
	// Canonicalise what the request line and the cache see: fragments are
	// never sent to a server, and host names are case insensitive.
	target.Scheme = strings.ToLower(target.Scheme)
	target.Host = strings.ToLower(target.Host)
	target.Fragment, target.RawFragment = "", ""
	return target, nil
}

// checkURLShape is the part of the policy that can be decided from the URL
// alone. Redirect targets are put through it as well.
func (p *Proxy) checkURLShape(target *url.URL) error {
	switch strings.ToLower(target.Scheme) {
	case "http", "https":
	default:
		// file://, gopher://, data://, javascript://: none of them belong in
		// an image proxy, and the first two would read the server's disk or
		// talk to arbitrary services.
		return fmt.Errorf("%w: scheme %q", ErrBlockedURL, target.Scheme)
	}
	if target.User != nil {
		// http://trusted@evil/ and http://user:pass@host/ both end up here:
		// userinfo has no business in a proxied image URL, and some HTTP
		// clients resolve it inconsistently.
		return fmt.Errorf("%w: the url carries credentials", ErrBlockedURL)
	}
	if target.Hostname() == "" {
		return fmt.Errorf("%w: the url has no host", ErrBlockedURL)
	}
	if target.Opaque != "" {
		return fmt.Errorf("%w: the url is opaque", ErrBlockedURL)
	}
	return p.checkPort(target.Port())
}

// checkPort keeps the proxy to the ports of the web. "Any port on any public
// host" turns an image proxy into a port scanner for whoever can reach it.
func (p *Proxy) checkPort(port string) error {
	if port == "" || p.allowPrivate {
		return nil
	}
	if port == "80" || port == "443" {
		return nil
	}
	return fmt.Errorf("%w: port %s is not 80 or 443", ErrBlockedURL, port)
}

// hostAllowed reports whether host passes Options.AllowedHosts. An empty list
// allows every host, leaving the decision to the address rules.
func (p *Proxy) hostAllowed(host string) bool {
	if len(p.hosts) == 0 {
		return true
	}
	host = normalizeHost(host)
	for _, pattern := range p.hosts {
		if pattern == host {
			return true
		}
		if strings.HasPrefix(pattern, "*.") && strings.HasSuffix(host, pattern[1:]) {
			return true
		}
	}
	return false
}

// resolveAndCheck resolves host and refuses the whole name when any answer is
// not a public unicast address. Keeping only the "good" answers of a split
// resolution is how an attacker gets a private address past a check like this.
func (p *Proxy) resolveAndCheck(ctx context.Context, host string) error {
	_, err := p.resolve(ctx, host)
	return err
}

// resolve returns the checked addresses of host.
func (p *Proxy) resolve(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		if err := p.checkIP(ip); err != nil {
			return nil, err
		}
		return []net.IP{ip}, nil
	}
	addrs, err := p.lookup(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", host, err)
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("%w: %s does not resolve", ErrBlockedURL, host)
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, addr := range addrs {
		if err := p.checkIP(addr.IP); err != nil {
			return nil, fmt.Errorf("%w: %s resolves to %s", ErrBlockedURL, host, addr.IP)
		}
		ips = append(ips, addr.IP)
	}
	return ips, nil
}

// checkIP is the address rule: loopback, private, link-local, unique-local,
// unspecified, multicast and the reserved IPv4 ranges are all refused.
func (p *Proxy) checkIP(ip net.IP) error {
	if p.allowPrivate {
		// Tests only, see Options.AllowPrivate.
		return nil
	}
	if ip == nil {
		return fmt.Errorf("%w: no address", ErrBlockedURL)
	}
	// Compare the IPv4 form when there is one, so ::ffff:127.0.0.1 is refused
	// like 127.0.0.1.
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	blocked := func(reason string) error {
		return fmt.Errorf("%w: %s %s", ErrBlockedURL, reason, ip)
	}
	switch {
	case ip.IsUnspecified():
		return blocked("unspecified address")
	case ip.IsLoopback():
		return blocked("loopback address")
	case ip.IsPrivate():
		return blocked("private address")
	case ip.IsLinkLocalUnicast():
		return blocked("link-local address")
	case ip.IsLinkLocalMulticast(), ip.IsInterfaceLocalMulticast(), ip.IsMulticast():
		return blocked("multicast address")
	}
	for _, network := range blockedNetworks {
		if network.Contains(ip) {
			return blocked("reserved address")
		}
	}
	return nil
}

// dialContext is the check that defeats DNS rebinding: the name is resolved and
// validated again immediately before the socket is opened, and the socket is
// opened on the checked address literal rather than on the name. TLS still
// verifies the certificate against the host name, because http.Transport
// handshakes with the URL's host, not with the address we dialled.
func (p *Proxy) dialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBlockedURL, err)
	}
	if err := p.checkPort(port); err != nil {
		return nil, err
	}
	ips, err := p.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for _, ip := range ips {
		conn, err := p.dialAddr(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("%w: %s has no usable address", ErrBlockedURL, host)
	}
	return nil, lastErr
}

// checkRedirect re-applies the policy to every hop. It also drops the Referer
// that net/http would otherwise add: the proxy sends none, ever.
func (p *Proxy) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("%w: more than %d redirects", ErrBlockedURL, maxRedirects)
	}
	req.Header.Del("Referer")
	if err := p.checkURLShape(req.URL); err != nil {
		return err
	}
	if !p.hostAllowed(req.URL.Hostname()) {
		return fmt.Errorf("%w: %s", ErrHostNotAllowed, req.URL.Hostname())
	}
	return p.resolveAndCheck(req.Context(), req.URL.Hostname())
}

// lookup resolves a name, through the test seam when one is installed.
func (p *Proxy) lookup(ctx context.Context, host string) ([]net.IPAddr, error) {
	if p.seams != nil && p.seams.lookup != nil {
		return p.seams.lookup(ctx, host)
	}
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

// dialAddr opens the connection, through the test seam when one is installed.
func (p *Proxy) dialAddr(ctx context.Context, network, addr string) (net.Conn, error) {
	if p.seams != nil && p.seams.dial != nil {
		return p.seams.dial(ctx, network, addr)
	}
	return p.dialer.DialContext(ctx, network, addr)
}

// normalizeHosts lower-cases the allow-list and strips the trailing dot that a
// fully qualified name carries.
func normalizeHosts(list []string) []string {
	if len(list) == 0 {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, host := range list {
		if host = normalizeHost(host); host != "" {
			out = append(out, host)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}

// ---------------------------------------------------------------------------
// cache
// ---------------------------------------------------------------------------

// cache is a bounded LRU of successful fetches. The bound is a count, so the
// worst case memory is CacheEntries × MaxBytes; images are an order of
// magnitude smaller in practice, and failures are never stored.
type cache struct {
	mu    sync.Mutex
	limit int
	order *list.List // front is the most recently used entry
	items map[string]*list.Element
}

type cacheItem struct {
	key string
	img *Image
}

func newCache(limit int) *cache {
	if limit < 1 {
		limit = 1
	}
	return &cache{limit: limit, order: list.New(), items: make(map[string]*list.Element, limit)}
}

// get returns a copy of the Image header. The body is shared rather than
// copied: it is immutable once stored, and the handler only streams it.
func (c *cache) get(key string) (*Image, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(el)
	img := el.Value.(*cacheItem).img
	return &Image{Body: img.Body, ContentType: img.ContentType, Status: img.Status}, true
}

// put stores a successful fetch and drops the least recently used entry when
// the cache is full.
func (c *cache) put(key string, img *Image) {
	if img == nil || len(img.Body) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		el.Value.(*cacheItem).img = img
		c.order.MoveToFront(el)
		return
	}
	c.items[key] = c.order.PushFront(&cacheItem{key: key, img: img})
	for c.order.Len() > c.limit {
		oldest := c.order.Back()
		if oldest == nil {
			break
		}
		c.order.Remove(oldest)
		delete(c.items, oldest.Value.(*cacheItem).key)
	}
}

func (c *cache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items)
}
