// SPDX-License-Identifier: AGPL-3.0-or-later

// Package preflight probes every enabled engine once, so an operator can see
// which engines an instance can actually reach before a user finds out. It is
// the Go answer to RustXNG's --check-engines.
//
// A probe is deliberately the same request/response cycle the searcher runs for
// a real query: same engine adapter, same netx client, same per-engine timeout.
// Anything the check reports is therefore a real answer from the engine, not a
// simulation of one.
package preflight

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"sync"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// Status labels. An engine that returns results, an engine that answers with
// nothing and an engine that fails need three different fixes, so the three
// outcomes are never collapsed into a boolean.
const (
	StatusOK    = "ok"
	StatusEmpty = "empty"
	StatusError = "error"
)

// DefaultQuery and DefaultTimeout are the probe defaults; the CLI flags take
// their built-in values from here so the two cannot drift apart.
const (
	DefaultQuery   = "test"
	DefaultTimeout = 5 * time.Second
)

// maxConcurrent bounds how many probes are in flight at once. A full settings
// file holds tens of engines, and at five seconds each a sequential pass would
// take minutes; eight at a time keeps the check interactive without bursting
// every upstream from one IP.
const maxConcurrent = 8

// Result is the outcome of one engine probe.
type Result struct {
	Name      string `json:"name"`
	Status    string `json:"status"`
	Results   int    `json:"results"`
	ElapsedMS int64  `json:"elapsed_ms"`
	Error     string `json:"error,omitempty"`
}

// Options configures one preflight pass.
type Options struct {
	// Query is sent to every engine. Empty means DefaultQuery.
	Query string
	// Timeout bounds one probe end to end, parser included; zero means
	// DefaultTimeout. A response that parses forever is as broken as one that
	// never arrives.
	Timeout time.Duration
	// JSON makes Write emit one JSON array instead of text.
	JSON bool
	// Client is the HTTP client the probes travel through. The CLI passes a
	// client built with Client, so impersonation and the outgoing settings
	// apply; nil falls back to a plain client.
	Client *netx.Client
	// Proxy resolves the proxy of one engine. The CLI passes the searcher's own
	// routing so a probe uses the same proxy a real search would; nil means
	// direct.
	Proxy func(engineName string) *url.URL
}

// normalised applies the defaults of a zero Options.
func (o Options) normalised() (query string, timeout time.Duration) {
	query = strings.TrimSpace(o.Query)
	if query == "" {
		query = DefaultQuery
	}
	timeout = o.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return query, timeout
}

// Run probes every engine once and returns one result per engine, in the order
// given. It never returns nil and never panics: a broken adapter becomes an
// "error" result, which is exactly what the caller wants to read.
func Run(ctx context.Context, engines []engine.Engine, opts Options) []Result {
	if ctx == nil {
		ctx = context.Background()
	}
	query, timeout := opts.normalised()
	p := prober{
		client:  opts.Client,
		query:   query,
		timeout: timeout,
		proxy:   opts.Proxy,
	}
	if p.client == nil {
		p.client = netx.NewClient(config.Outgoing{})
	}

	results := make([]Result, len(engines))
	sem := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup
	for i, eng := range engines {
		name := engineName(eng, i)
		if eng == nil {
			results[i] = Result{Name: name, Status: StatusError, Error: "engine is nil"}
			continue
		}
		wg.Add(1)
		go func(i int, name string, eng engine.Engine) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[i] = Result{Name: name, Status: StatusError, Error: ctx.Err().Error()}
				return
			}
			results[i] = p.run(ctx, eng, name)
		}(i, name, eng)
	}
	wg.Wait()
	return results
}

// prober runs one request/response cycle per engine.
type prober struct {
	client  *netx.Client
	query   string
	timeout time.Duration
	proxy   func(engineName string) *url.URL
}

// run performs the cycle for one engine. A panic from an adapter is caught and
// reported: finding that engine is the whole point of the check, so it must
// survive one instead of taking the report down.
func (p prober) run(ctx context.Context, eng engine.Engine, name string) (res Result) {
	defer func() {
		if r := recover(); r != nil {
			res = Result{Name: name, Status: StatusError, Error: fmt.Sprintf("panic: %v", r)}
		}
	}()

	engCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	// The same query shape the searcher hands to an engine, so an adapter that
	// reads PageNo or the raw text behaves as it would in a real search.
	q := &models.SearchQuery{Query: p.query, Raw: p.query, PageNo: 1, Timeout: p.timeout}
	begin := time.Now()

	req, err := eng.Request(engCtx, q)
	if err != nil {
		return failed(name, begin, err)
	}
	if req == nil {
		// The engine declined the query (paging it cannot serve, a token it
		// cannot get from a bare probe). That is an answer, not a failure.
		return Result{Name: name, Status: StatusEmpty, ElapsedMS: elapsedMS(begin)}
	}
	if p.proxy != nil {
		if proxyURL := p.proxy(name); proxyURL != nil {
			req.Proxy = proxyURL
		}
	}

	resp, err := p.client.Do(engCtx, req)
	if err != nil {
		return failed(name, begin, err)
	}
	parsed, err := eng.Response(engCtx, resp, q)
	if err != nil {
		return failed(name, begin, err)
	}
	count := 0
	if parsed != nil {
		count = len(parsed.Results)
	}
	return Result{
		Name:      name,
		Status:    statusOf(nil, count),
		Results:   count,
		ElapsedMS: elapsedMS(begin),
	}
}

// failed builds the result of a probe that returned an error.
func failed(name string, begin time.Time, err error) Result {
	return Result{
		Name:      name,
		Status:    statusOf(err, 0),
		ElapsedMS: elapsedMS(begin),
		Error:     err.Error(),
	}
}

func elapsedMS(begin time.Time) int64 {
	return time.Since(begin).Milliseconds()
}

// statusOf labels one engine from its outcome. An error always wins over a
// result count, because a probe that reported both is not trustworthy.
func statusOf(err error, results int) string {
	switch {
	case err != nil:
		return StatusError
	case results > 0:
		return StatusOK
	default:
		return StatusEmpty
	}
}

// Summary describes a finished pass in one line, e.g.
// "41 engines, 31 ok, 8 empty, 2 error".
func Summary(results []Result) string {
	ok, empty, bad := tally(results)
	return fmt.Sprintf("%d %s, %d ok, %d empty, %d error",
		len(results), plural(len(results), "engine", "engines"), ok, empty, bad)
}

// ExitCode is the status the CLI exits with: 0 when every engine answered, 1
// when at least one failed.
func ExitCode(results []Result) int {
	if _, _, bad := tally(results); bad > 0 {
		return 1
	}
	return 0
}

// tally counts the report by status.
func tally(results []Result) (ok, empty, bad int) {
	for _, res := range results {
		switch res.Status {
		case StatusOK:
			ok++
		case StatusEmpty:
			empty++
		default:
			// Any other label counts as a failure: the report must never claim
			// an engine is fine when the code that filled it did not say so.
			bad++
		}
	}
	return ok, empty, bad
}

// Write prints the report: the summary first, so the verdict is readable
// without scrolling, then one line per engine. With opts.JSON the same data
// leaves as one array, prefixed by nothing a parser would have to skip.
func Write(w io.Writer, results []Result, opts Options) error {
	if opts.JSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if err := enc.Encode(results); err != nil {
			return fmt.Errorf("encode report: %w", err)
		}
		return nil
	}
	if _, err := fmt.Fprintln(w, Summary(results)); err != nil {
		return err
	}
	for _, res := range results {
		if _, err := fmt.Fprintln(w, textLine(res)); err != nil {
			return err
		}
	}
	return nil
}

// textLine renders one engine as fixed-width columns (name, status, results,
// elapsed, error) so a long report stays scannable.
func textLine(res Result) string {
	out := fmt.Sprintf("%-28s %-6s %5d %7d ms", res.Name, res.Status, res.Results, res.ElapsedMS)
	if msg := oneLine(res.Error); msg != "" {
		out += "  " + msg
	}
	return out
}

// oneLine collapses an error message onto a single line: a wrapped transport
// error or a multi-line panic value would otherwise break the one-line-per
// engine layout.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// engineName reports the display name without trusting the adapter: Info is
// engine code, and a nil or half-built engine still has to appear in the
// report with something the operator can act on.
func engineName(eng engine.Engine, index int) (name string) {
	fallback := fmt.Sprintf("engine #%d", index+1)
	defer func() {
		if r := recover(); r != nil || name == "" {
			name = fallback
		}
	}()
	if eng == nil {
		return fallback
	}
	info := eng.Info()
	if info.Name != "" {
		return info.Name
	}
	if info.Key != "" {
		return info.Key
	}
	return fallback
}

// plural picks the singular or plural form of a counted noun.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// Client builds the HTTP client a probe travels through, mirroring the client
// the searcher builds in search.New: same impersonation profile, same TLS and
// connection-pool settings from outgoing:. internal/search keeps its live
// client private, so the flag builds an identical one instead of reaching into
// the package or, worse, using a different configuration.
func Client(cfg *config.Config) (*netx.Client, error) {
	if cfg == nil {
		return netx.NewClient(config.Outgoing{}), nil
	}
	profile, err := netx.ParseProfile(cfg.Outgoing.Impersonate)
	if err != nil {
		return nil, fmt.Errorf("outgoing.impersonate: %w", err)
	}
	return netx.NewImpersonatingClient(cfg.Outgoing, profile), nil
}

// ProxyResolver mirrors the searcher's per-engine proxy choice: a proxy set on
// the engine in settings.yml wins over the shared pool, and no pool means
// direct. The caller passes the searcher's own pool, which keeps the rotation
// and the health accounting identical to a real search.
func ProxyResolver(cfg *config.Config, pool *netx.ProxyPool) func(engineName string) *url.URL {
	return func(engineName string) *url.URL {
		if cfg != nil {
			if raw := cfg.EngineProxyURL(engineName); raw != "" {
				// settings.yml does not validate engine proxies, so a typo is
				// only visible here; it falls back to the pool rather than
				// aborting a report that exists to show other engines failing.
				if u, err := netx.SingleProxy(raw); err == nil && u != nil {
					return u
				}
			}
		}
		if pool != nil {
			if _, u := pool.Pick(); u != nil {
				return u
			}
		}
		return nil
	}
}
