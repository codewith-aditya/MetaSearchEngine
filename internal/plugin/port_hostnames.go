package plugin

import (
	"context"
	"net"
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
)

// This file ports SearXNG's "hostnames" plugin: result links served from one
// host are reported as coming from another, so a visitor reaches the canonical
// (or the privacy-preserving) host of a site instead of whatever mirror an
// engine happened to index.
//
// Unlike the answer plugins in this package it works on RESULTS, not on the
// query: Answer always declines and Rewrite does the work. The owner wires it
// into the result pipeline (internal/plugins.Pipeline.steps, whose Replacer
// signature Rewrite already satisfies).

// HostnamesRule is one hostname substitution: a result whose host matches From
// is rewritten to To.
//
// From is either
//   - an exact hostname: "youtube.com" matches only that host, or
//   - a wildcard: "*.youtube.com" matches any host strictly below the suffix
//     (m.youtube.com, music.youtube.com, a.b.youtube.com) but NOT the bare
//     "youtube.com" itself — write both rules to cover both.
//
// Matching ignores case and a trailing dot. A scheme, port, path or query in
// From is tolerated, so a URL pasted from the address bar still works; To is
// reduced to its hostname and the result keeps the scheme and path of the
// original link.
type HostnamesRule struct {
	From string
	To   string
}

// hostnamesRule is the compiled form of a HostnamesRule.
type hostnamesRule struct {
	// from is the lowercase hostname, without the "*." prefix.
	from string
	// to is the replacement hostname, lowercased.
	to string
	// wildcard is set when the rule was written as "*.from": only subdomains
	// match, never from itself.
	wildcard bool
}

// hostnamesPlugin rewrites result hosts. It is stateless after construction and
// safe for concurrent use.
type hostnamesPlugin struct {
	rules []hostnamesRule
}

// newHostnamesPlugin compiles the rules; malformed ones are dropped rather than
// failing the whole plugin, because a bad settings entry must not cost a search
// its results.
func newHostnamesPlugin(rules []HostnamesRule) *hostnamesPlugin {
	h := &hostnamesPlugin{rules: make([]hostnamesRule, 0, len(rules))}
	for _, rule := range rules {
		compiled, ok := compileHostnamesRule(rule)
		if !ok {
			continue
		}
		h.rules = append(h.rules, compiled)
	}
	return h
}

// compileHostnamesRule normalises one rule and reports whether it is usable.
func compileHostnamesRule(rule HostnamesRule) (hostnamesRule, bool) {
	from := hostnamesHost(rule.From)
	to := hostnamesHost(rule.To)

	wildcard := false
	if strings.HasPrefix(from, "*.") {
		wildcard = true
		from = strings.TrimPrefix(from, "*.")
	}

	// A lone "*" would rewrite every link; a "*" left inside the host is a
	// mistake (RE2-style patterns are not supported here).
	if from == "" || to == "" {
		return hostnamesRule{}, false
	}
	if strings.ContainsAny(from, "*") || strings.ContainsAny(to, "*") {
		return hostnamesRule{}, false
	}
	if !hostnamesValidHost(from) || !hostnamesValidHost(to) {
		return hostnamesRule{}, false
	}
	return hostnamesRule{from: from, to: to, wildcard: wildcard}, true
}

// hostnamesHost reduces a rule side to a lowercase hostname: it drops the
// scheme, the credentials, the port, the path and the query. A leading "*." is
// preserved so the caller can see the wildcard.
func hostnamesHost(raw string) string {
	host := strings.ToLower(strings.TrimSpace(raw))
	if host == "" {
		return ""
	}
	if i := strings.Index(host, "://"); i >= 0 {
		host = host[i+3:]
	}
	if i := strings.IndexAny(host, "/?#"); i >= 0 {
		host = host[:i]
	}
	if i := strings.LastIndex(host, "@"); i >= 0 {
		host = host[i+1:]
	}
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	return strings.TrimSuffix(host, ".")
}

// hostnamesValidHost rejects obvious junk: an empty label, a space, a bad
// character. It accepts a "*." prefix, which the caller strips first.
func hostnamesValidHost(host string) bool {
	if host == "" || len(host) > 253 || strings.ContainsAny(host, " \t\r\n,;'\"<>") {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
	}
	return true
}

// matches reports whether the rewritten host applies to the given hostname.
// host must already be lowercase and port-free.
func (r hostnamesRule) matches(host string) bool {
	if r.wildcard {
		// "."+from keeps the match on a label boundary: notexample.com does
		// not end in ".example.com", and the bare suffix does not either.
		return strings.HasSuffix(host, "."+r.from)
	}
	return host == r.from
}

// Name is the settings key that enables the plugin.
func (h *hostnamesPlugin) Name() string { return "hostnames" }

// Answer always declines: this plugin has nothing to say about a query. It
// exists so the name can sit in the pipeline's available map (and therefore in
// settings) without producing a warning; the effect comes from Rewrite.
func (h *hostnamesPlugin) Answer(ctx context.Context, q Query) (*Answer, error) {
	return nil, nil
}

// Rewrite swaps the host of one result, keeping its scheme, port and path. It
// is a no-op for anything that is not an http(s) URL and for a result whose
// host no rule matches. Rules are tried in order and the first match wins, so
// an exact rule placed before a wildcard one takes precedence.
func (h *hostnamesPlugin) Rewrite(res *models.Result) {
	if h == nil || res == nil || res.URL == "" || len(h.rules) == 0 {
		return
	}

	u, err := url.Parse(res.URL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return
	}

	host := strings.ToLower(u.Hostname())
	for _, rule := range h.rules {
		if !rule.matches(host) {
			continue
		}
		if host == rule.to {
			// Already canonical: leave the URL byte-for-byte alone.
			return
		}
		if port := u.Port(); port != "" {
			u.Host = net.JoinHostPort(rule.to, port)
		} else {
			u.Host = rule.to
		}
		res.URL = u.String()
		// Keep the pretty/parsed fields in step when the plugin is used on its
		// own, outside internal/plugins.Apply.
		res.SetParsedURL()
		return
	}
}

// defaultHostnameRules is what registerPorted installs: SearXNG's own example
// map, narrowed to the one rewrite that cannot break a page — every YouTube
// host becomes the cookie-free player host, which serves the same video ids
// under the same paths (/watch?v=, /embed/, /shorts/).
//
// youtu.be is deliberately absent: its path is a bare video id, and the
// nocookie host does not serve "/<id>", so rewriting it would produce a dead
// link rather than a private one.
//
// Configuration cannot carry rules yet (internal/config has no hostnames
// section), so this slice is the only source; DefaultHostnameRules exposes a
// copy for a caller that wants to add its own.
func defaultHostnameRules() []HostnamesRule {
	return []HostnamesRule{
		// Exact hosts.
		{From: "youtube.com", To: "www.youtube-nocookie.com"},
		{From: "youtube-nocookie.com", To: "www.youtube-nocookie.com"},
		// Subdomains: m.youtube.com, music.youtube.com, www.youtube.com, ...
		{From: "*.youtube.com", To: "www.youtube-nocookie.com"},
		{From: "*.youtube-nocookie.com", To: "www.youtube-nocookie.com"},
	}
}

// NewHostnameRewriter returns the plugin's Rewrite as a plain function, which
// is exactly the shape internal/plugins.Replacer already has, so the result
// pipeline can take it as a step without an adapter:
//
//	steps = append(steps, plugin.NewHostnameRewriter(plugin.DefaultHostnameRules()))
//
// The returned function is nil-safe and safe for concurrent use. Callers that
// live in this package should use newHostnamesPlugin instead; the rewriter
// exists because internal/plugins cannot reach the unexported type.
func NewHostnameRewriter(rules []HostnamesRule) func(*models.Result) {
	return newHostnamesPlugin(rules).Rewrite
}

// DefaultHostnameRules returns a copy of the built-in rewrite table.
func DefaultHostnameRules() []HostnamesRule {
	rules := defaultHostnameRules()
	out := make([]HostnamesRule, len(rules))
	copy(out, rules)
	return out
}

// registerPorted adds the ported SearXNG plugins to the map plugin.New builds.
// The owner calls it with the available map inside plugin.New:
//
//	registerPorted(available, cfg)
//
// It needs cfg only for the time_zone plugin's netx client; a nil cfg falls
// back to the client defaults, so tests can call it with nil.
func registerPorted(m map[string]Plugin, cfg *config.Config) {
	m["hostnames"] = newHostnamesPlugin(defaultHostnameRules())
	m["oa_doi_rewrite"] = newOADoiPlugin()
	m["time_zone"] = newTimeZonePlugin(cfg)
	registerAhmiaPlugin(m, cfg)
}
