// Package netx is the HTTP layer used to talk to the search engines. It owns
// the connection pool, the browser-like default headers, cookie handling and
// the error classification the orchestrator reports as "unresponsive".
package netx

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"metasucherengine/internal/config"
)

// maxBodySize caps how much of an engine response is read into memory.
const maxBodySize = 8 << 20 // 8 MiB

// userAgents is a small pool of current desktop browser identities. Engines
// that need a specific identity set their own User-Agent.
var userAgents = []string{
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
	"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36",
	"Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:132.0) Gecko/20100101 Firefox/132.0",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0",
}

var uaCounter atomic.Uint64

// PickUserAgent returns one of the browser identities, rotating on each call.
func PickUserAgent() string {
	n := uaCounter.Add(1)
	return userAgents[int(n)%len(userAgents)]
}

// Request describes one outgoing HTTP call.
type Request struct {
	Method  string
	URL     string
	Header  http.Header
	Cookies map[string]string
	Form    url.Values
	Body    []byte
	// MaxBody overrides the default body cap, zero keeps the default.
	MaxBody int64
	// Proxy overrides the proxy for this request only (per-engine routing).
	Proxy *url.URL
	// ProxyReport, when set, receives the bytes read and the request error so
	// the pool can track health and budget.
	ProxyReport func(bytes int64, err error)
}

// NewRequest builds a GET request.
func NewRequest(method, rawURL string) *Request {
	return &Request{Method: method, URL: rawURL, Header: http.Header{}}
}

// SetHeader sets a request header.
func (r *Request) SetHeader(key, value string) *Request {
	if r.Header == nil {
		r.Header = http.Header{}
	}
	r.Header.Set(key, value)
	return r
}

// AddCookie records a cookie to send with the request.
func (r *Request) AddCookie(name, value string) *Request {
	if r.Cookies == nil {
		r.Cookies = map[string]string{}
	}
	r.Cookies[name] = value
	return r
}

// Response is a fully read engine response.
type Response struct {
	StatusCode int
	URL        string
	Header     http.Header
	Body       []byte
	// Elapsed is the time the round trip took.
	Elapsed time.Duration
	// Load is Elapsed in float seconds, as reported in the JSON API.
	Load float64
}

// Text returns the body as a string.
func (r *Response) Text() string { return string(r.Body) }

// HTTPError is returned for non-2xx responses.
type HTTPError struct {
	StatusCode int
	URL        string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("unexpected status %d from %s", e.StatusCode, e.URL)
}

// ErrBlocked marks responses that look like bot walls (403, 429, captcha
// pages). The orchestrator reports them as "access denied" / "CAPTCHA".
var ErrBlocked = errors.New("blocked by engine")

// Client is a pooled HTTP client shared by every engine.
type Client struct {
	hc   *http.Client
	opts config.Outgoing
	// ua, when set, is the fixed User-Agent this client presents. An
	// impersonating client pairs it with a matching TLS fingerprint; a plain
	// client leaves it empty and rotates the browser pool.
	ua string
}

// NewClient builds a client from the outgoing section of the settings.
func NewClient(opts config.Outgoing) *Client {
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

	transport := &http.Transport{
		Proxy:                 proxyFunc(),
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     opts.EnableHTTP2,
		MaxIdleConns:          pool,
		MaxIdleConnsPerHost:   perHost,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   6 * time.Second,
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: time.Duration(opts.MaxRequestTimeout * float64(time.Second)),
		TLSClientConfig:       &tls.Config{InsecureSkipVerify: !verify}, //nolint:gosec // opt-in
	}

	return &Client{
		hc: &http.Client{
			Transport: transport,
			Jar:       jar,
			// Engines handle redirects themselves in a few cases, but the
			// default behaviour must match a browser.
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return errors.New("stopped after 10 redirects")
				}
				return nil
			},
		},
		opts: opts,
	}
}

// Do executes the request and reads the body, bounded by the context.
func (c *Client) Do(ctx context.Context, in *Request) (*Response, error) {
	if in == nil {
		return nil, errors.New("nil request")
	}
	method := in.Method
	if method == "" {
		method = http.MethodGet
	}

	var bodyReader io.Reader
	if in.Form != nil {
		bodyReader = strings.NewReader(in.Form.Encode())
	} else if len(in.Body) > 0 {
		bodyReader = strings.NewReader(string(in.Body))
	}

	req, err := http.NewRequestWithContext(ctx, method, in.URL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	applyDefaults(req, c.ua, c.opts.UserAgentSuffix)
	for k, vals := range in.Header {
		for _, v := range vals {
			req.Header.Set(k, v)
		}
	}
	if in.Form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for name, value := range in.Cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}

	// Per-request proxy: the transport reads it from the context, which keeps
	// one connection pool and one TLS dialer for every engine.
	req = req.WithContext(WithProxy(req.Context(), in.Proxy))

	start := time.Now()
	resp, err := c.hc.Do(req)
	if err != nil {
		classified := classifyTransportError(err)
		if in.ProxyReport != nil {
			in.ProxyReport(0, classified)
		}
		return nil, classified
	}
	defer resp.Body.Close()

	limit := int64(maxBodySize)
	if in.MaxBody > 0 {
		limit = in.MaxBody
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}

	elapsed := time.Since(start)
	out := &Response{
		StatusCode: resp.StatusCode,
		URL:        resp.Request.URL.String(),
		Header:     resp.Header,
		Body:       body,
		Elapsed:    elapsed,
		Load:       elapsed.Seconds(),
	}

	if in.ProxyReport != nil {
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
			in.ProxyReport(int64(len(body)), fmt.Errorf("%w: %d", ErrBlocked, resp.StatusCode))
		} else {
			in.ProxyReport(int64(len(body)), nil)
		}
	}

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return out, fmt.Errorf("%w: %d", ErrBlocked, resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return out, &HTTPError{StatusCode: resp.StatusCode, URL: in.URL}
	}
	return out, nil
}

// applyDefaults makes the request look like it came from a browser, which is
// what most engines expect before they answer with HTML instead of a wall.
func applyDefaults(req *http.Request, fixedUA, suffix string) {
	if req.Header.Get("User-Agent") == "" {
		if fixedUA != "" {
			req.Header.Set("User-Agent", fixedUA+suffix)
		} else {
			req.Header.Set("User-Agent", PickUserAgent()+suffix)
		}
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8")
	}
	if req.Header.Get("Accept-Language") == "" {
		req.Header.Set("Accept-Language", "en-US,en;q=0.8")
	}
	// Accept-Encoding is deliberately left alone: net/http adds gzip itself
	// and transparently decompresses the body. Setting the header by hand
	// would hand the engines' compressed bytes to the parsers.
	req.Header.Set("Sec-Fetch-Dest", "document")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.Header.Set("Sec-Fetch-Site", "none")
	req.Header.Set("Upgrade-Insecure-Requests", "1")
}

// classifyTransportError turns low level failures into stable messages the
// orchestrator can report.
func classifyTransportError(err error) error {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Errorf("timeout: %w", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("timeout: %w", err)
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("canceled: %w", err)
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		return urlErr.Err
	}
	return err
}

// Jitter returns a small random duration, used to spread concurrent requests
// so that engines do not see a synchronised burst.
func Jitter(max time.Duration) time.Duration {
	if max <= 0 {
		return 0
	}
	return time.Duration(rand.Int63n(int64(max)))
}
