// Package plugin implements the query-time plugins: the answers a metasearch
// engine can give without asking another engine (a calculation, a conversion,
// a digest, your own IP) plus the checks that tell a visitor something about
// their own connection.
//
// A plugin is deliberately narrow: it inspects the query text and either
// produces an answer or declines. It never touches the network unless it says
// so in its own file, and the pipeline bounds it with a timeout so a slow
// plugin cannot hold a search hostage.
package plugin

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
)

// DefaultTimeout bounds the whole answer pipeline. The plugins in this package
// are local except for the Tor check, which caches aggressively.
const DefaultTimeout = 1500 * time.Millisecond

// MaxQueryLength is the longest query any plugin will look at. Beyond that the
// text is not an expression, a conversion or a digest command.
const MaxQueryLength = 512

// Query is the request context a plugin may use.
type Query struct {
	// Text is the rewritten query text (bangs already removed).
	Text string
	// Language is the resolved language code.
	Language string
	// ClientIP is the address the instance saw, for self-information plugins.
	ClientIP string
	// UserAgent is the browser identity, for self-information plugins.
	UserAgent string
	// Now is the clock, injected so tests are deterministic.
	Now time.Time
}

// Answer is what a plugin returns. Empty fields are simply not merged.
type Answer struct {
	Answers   []models.Answer
	Results   []models.Result
	Infoboxes []models.Infobox
	// Suggestion is an optional "did you mean" hint.
	Suggestion string
}

// IsEmpty reports whether the plugin produced nothing usable.
func (a *Answer) IsEmpty() bool {
	return a == nil || (len(a.Answers) == 0 && len(a.Results) == 0 && len(a.Infoboxes) == 0 && a.Suggestion == "")
}

// Plugin is one answer source.
type Plugin interface {
	// Name is the settings key that enables the plugin.
	Name() string
	// Answer returns nil when the plugin does not apply to the query.
	Answer(ctx context.Context, q Query) (*Answer, error)
}

// Pipeline runs the enabled plugins in order and merges their answers.
type Pipeline struct {
	plugins []Plugin
	timeout time.Duration
	log     *slog.Logger
}

// New builds the pipeline from the configuration. An unknown plugin name in
// the settings is reported, not silently ignored.
func New(cfg *config.Config, log *slog.Logger) *Pipeline {
	if log == nil {
		log = slog.Default()
	}

	available := map[string]Plugin{
		"calculator": &calculator{},
		"units":      &units{},
		"hash":       &hash{},
		"self_info":  &selfInfo{},
		"tor_check":  newTorCheck(cfg),
	}
	// Plugins ported from SearXNG live in their own files and register here.
	registerPorted(available, cfg)

	timeout := time.Duration(cfg.PluginTimeout * float64(time.Second))
	if timeout <= 0 {
		timeout = DefaultTimeout
	}

	p := &Pipeline{timeout: timeout, log: log}

	// Deterministic order: the settings order is a map, so sort by name to keep
	// output stable, then let priority pull specific plugins earlier.
	enabled := make([]string, 0, len(available))
	for name := range available {
		if cfg.Plugins == nil {
			continue
		}
		if on, ok := cfg.Plugins[name]; ok && on {
			enabled = append(enabled, name)
		}
	}
	for _, unknown := range unknownPlugins(cfg, available) {
		log.Warn("unknown plugin in settings", "plugin", unknown)
	}

	sortByPriority(enabled)
	for _, name := range enabled {
		p.plugins = append(p.plugins, available[name])
	}
	return p
}

// unknownPlugins lists configured names that have no implementation.
func unknownPlugins(cfg *config.Config, available map[string]Plugin) []string {
	var out []string
	for name, on := range cfg.Plugins {
		if !on {
			continue
		}
		if _, ok := available[name]; !ok {
			out = append(out, name)
		}
	}
	return out
}

// priority orders plugins that would otherwise tie.
var priority = map[string]int{
	"self_info":      0,
	"calculator":     1,
	"units":          2,
	"hash":           3,
	"oa_doi_rewrite": 4,
	"time_zone":      5,
	"hostnames":      6,
	"tor_check":      7,
}

func sortByPriority(names []string) {
	for i := 1; i < len(names); i++ {
		for j := i; j > 0; j-- {
			a, b := names[j-1], names[j]
			pa, oka := priority[a]
			pb, okb := priority[b]
			if !oka {
				pa = 99
			}
			if !okb {
				pb = 99
			}
			if pa < pb || (pa == pb && a <= b) {
				break
			}
			names[j-1], names[j] = names[j], names[j-1]
		}
	}
}

// Enabled reports whether any plugin is configured.
func (p *Pipeline) Enabled() bool { return p != nil && len(p.plugins) > 0 }

// Names lists the enabled plugins, for /config and /stats.
func (p *Pipeline) Names() []string {
	if p == nil {
		return nil
	}
	out := make([]string, 0, len(p.plugins))
	for _, pl := range p.plugins {
		out = append(out, pl.Name())
	}
	return out
}

// Run executes the plugins and merges what they return. A plugin error is
// logged and skipped: an answer is a bonus, never a reason to fail a search.
func (p *Pipeline) Run(ctx context.Context, q Query) *Answer {
	if !p.Enabled() {
		return nil
	}
	text := strings.TrimSpace(q.Text)
	if text == "" || len(text) > MaxQueryLength {
		return nil
	}
	q.Text = text
	if q.Now.IsZero() {
		q.Now = time.Now()
	}

	deadline := time.Now().Add(p.timeout)
	merged := &Answer{}

	for i, pl := range p.plugins {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			p.log.Debug("plugin budget exhausted", "skipped", pl.Name())
			break
		}

		// Reserve budget for the plugins that follow, so one hanging plugin
		// cannot starve the cheap ones behind it. The last plugin gets all that
		// is left.
		budget := remaining
		if i < len(p.plugins)-1 {
			budget = remaining / 2
			if budget < 10*time.Millisecond {
				budget = minDuration(remaining, 10*time.Millisecond)
			}
		}

		pluginCtx, cancel := context.WithTimeout(ctx, budget)
		answer, err := runOne(pluginCtx, pl, q)
		cancel()

		if err != nil {
			p.log.Debug("plugin failed", "plugin", pl.Name(), "error", err)
			continue
		}
		if answer.IsEmpty() {
			continue
		}
		merged.Answers = append(merged.Answers, answer.Answers...)
		merged.Results = append(merged.Results, answer.Results...)
		merged.Infoboxes = append(merged.Infoboxes, answer.Infoboxes...)
		if merged.Suggestion == "" {
			merged.Suggestion = answer.Suggestion
		}
	}
	if merged.IsEmpty() {
		return nil
	}
	return merged
}

// runOne isolates a plugin panic: a plugin is the least trusted code in the
// request path because it parses arbitrary user text.
func runOne(ctx context.Context, pl Plugin, q Query) (answer *Answer, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = &PanicError{Plugin: pl.Name(), Value: recovered}
		}
	}()
	return pl.Answer(ctx, q)
}

// minDuration returns the smaller of two durations.
func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

// PanicError reports a plugin that panicked.
type PanicError struct {
	Plugin string
	Value  any
}

func (e *PanicError) Error() string {
	return "plugin " + e.Plugin + " panicked"
}

// Stats reports the pipeline state for /stats.
func (p *Pipeline) Stats() map[string]any {
	if p == nil {
		return nil
	}
	return map[string]any{
		"enabled":    p.Enabled(),
		"plugins":    p.Names(),
		"timeout_ms": p.timeout.Milliseconds(),
	}
}

// Plugin implementations must be safe for concurrent use: one pipeline serves
// every request.
