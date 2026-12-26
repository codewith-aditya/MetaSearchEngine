// Package engine defines the contract every search engine implements and the
// registry that turns a settings entry into a live engine.
//
// An engine is two pure-ish steps, exactly like SearXNG's request()/response()
// split:
//
//  1. Request  builds the outgoing HTTP call from the query.
//  2. Response parses the body into normalised results.
//
// Everything else (concurrency, timeouts, dedup, scoring, output) lives in the
// search package, so a new engine only ever needs one file.
package engine

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// Info is the static description of an engine, used by the UI, by query
// selection and by the result scorer.
type Info struct {
	// Name is the display name ("Google").
	Name string
	// Key is the engine type ("google") that maps to the Go implementation.
	Key string
	// Shortcut is the bang token ("go").
	Shortcut string
	// Categories lists the categories the engine serves.
	Categories []string
	// Paging reports whether page 2..N is supported.
	Paging bool
	// MaxPage caps the page number.
	MaxPage int
	// TimeRange reports whether day/week/month/year filters work.
	TimeRange bool
	// Language reports whether the engine accepts a language parameter.
	Language bool
	// SafeSearch reports whether the engine accepts a safesearch level.
	SafeSearch bool
	// Weight multiplies the score of every result (SearXNG's engine weight).
	Weight float64
	// Timeout is the per-engine budget.
	Timeout time.Duration
}

// Results is what a parser produces.
type Results struct {
	Results     []models.Result
	Suggestions []string
	Answers     []models.Answer
	Infoboxes   []models.Infobox
	Corrections []string
}

// Add appends results, filling in the engine name when the engine forgot.
func (r *Results) Add(engineName string, list ...models.Result) {
	for i := range list {
		res := list[i]
		if res.Engine == "" {
			res.Engine = engineName
		}
		if len(res.Engines) == 0 {
			res.Engines = []string{res.Engine}
		}
		if res.URL == "" {
			continue
		}
		r.Results = append(r.Results, res)
	}
}

// Engine is the interface every search engine implements.
type Engine interface {
	Info() Info
	// Request builds the outgoing call. It may return (nil, nil) to skip the
	// engine for this query (e.g. paging not supported).
	Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error)
	// Response parses the answer into normalised results.
	Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*Results, error)
}

// Factory builds an engine from its settings entry.
type Factory func(cfg config.EngineConfig) (Engine, error)

var (
	mu       sync.RWMutex
	registry = map[string]Factory{}
)

// Register makes an engine implementation available under key.
func Register(key string, f Factory) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := registry[key]; dup {
		panic("engine: duplicate registration for " + key)
	}
	registry[key] = f
}

// Keys returns the registered engine keys, sorted.
func Keys() []string {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]string, 0, len(registry))
	for k := range registry {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// New instantiates the engine described by cfg.
func New(cfg config.EngineConfig) (Engine, error) {
	mu.RLock()
	f, ok := registry[strings.ToLower(cfg.Engine)]
	mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("engine %q: unknown engine type %q", cfg.Name, cfg.Engine)
	}
	eng, err := f(cfg)
	if err != nil {
		return nil, fmt.Errorf("engine %q: %w", cfg.Name, err)
	}
	return eng, nil
}

// Base carries the settings-derived metadata shared by all engines. Engines
// embed *Base and override Request and/or Response.
type Base struct {
	info Info
	cfg  config.EngineConfig
}

// NewBase derives the engine metadata from the settings entry. defaults
// supplies the values the implementation wants when the user did not override
// them.
func NewBase(cfg config.EngineConfig, defaults Info) *Base {
	info := defaults
	info.Key = strings.ToLower(cfg.Engine)
	info.Name = cfg.Name
	if cfg.Shortcut != "" {
		info.Shortcut = cfg.Shortcut
	}
	if len(cfg.Categories) > 0 {
		info.Categories = cfg.Categories
	}
	if info.Weight == 0 {
		info.Weight = 1.0
	}
	if cfg.Weight != nil {
		info.Weight = *cfg.Weight
	}
	if info.MaxPage <= 0 {
		info.MaxPage = 1
	}
	if cfg.MaxPage > 0 {
		info.MaxPage = cfg.MaxPage
	}
	if cfg.Paging != nil {
		info.Paging = *cfg.Paging
	}
	if cfg.Timeout != nil {
		info.Timeout = time.Duration(*cfg.Timeout * float64(time.Second))
	}
	if info.Timeout <= 0 {
		info.Timeout = 4 * time.Second
	}
	return &Base{info: info, cfg: cfg}
}

// Info returns the engine metadata.
func (b *Base) Info() Info { return b.info }

// Config exposes the raw settings entry, for engine specific options.
func (b *Base) Config() config.EngineConfig { return b.cfg }

// Request is the default implementation: an engine that does not override it
// is unsupported.
func (b *Base) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	return nil, fmt.Errorf("engine %q does not implement Request", b.info.Name)
}

// Response is the default implementation: an engine that does not override it
// is unsupported.
func (b *Base) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*Results, error) {
	return nil, fmt.Errorf("engine %q does not implement Response", b.info.Name)
}

// JoinCategories normalises a category list.
func JoinCategories(cats ...string) []string {
	out := make([]string, 0, len(cats))
	for _, c := range cats {
		out = append(out, models.NormalizeCategory(c))
	}
	return out
}
