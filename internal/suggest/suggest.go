// Package suggest turns the engines' suggestion endpoints into one cached,
// de-duplicated list of query completions.
//
// It exists so the HTTP layer never talks to an engine directly: the service
// owns the timeout, the cache, the collapse of identical in-flight requests and
// the fallback behaviour when a backend misbehaves.
package suggest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// Defaults used when the configuration leaves a value at zero.
const (
	DefaultMinLength = 3
	DefaultMaxLength = 128
	DefaultLimit     = 10
	DefaultTimeout   = 2500 * time.Millisecond
	DefaultCacheTTL  = 30 * time.Second
	maxCacheEntries  = 2048
)

// ErrTooShort means the query has fewer characters than the configured
// minimum; it is not an error condition for the caller.
var ErrTooShort = errors.New("suggest: query is too short")

// ErrDisabled means no suggestion backend is configured.
var ErrDisabled = errors.New("suggest: no backend configured")

// Options tunes a Service.
type Options struct {
	MinLength int
	MaxLength int
	Limit     int
	Timeout   time.Duration
	CacheTTL  time.Duration
	// MaxCacheEntries caps memory; zero uses the built-in default.
	MaxCacheEntries int
}

// Service answers suggestion requests.
type Service struct {
	sources []engine.SuggestionSource
	opts    Options
	client  *netx.Client
	log     *slog.Logger

	mu       sync.Mutex
	cache    map[string]cacheEntry
	inflight map[string]*call
}

type cacheEntry struct {
	suggestions []string
	expires     time.Time
}

// call collapses identical concurrent requests into one upstream round trip.
type call struct {
	done        chan struct{}
	suggestions []string
	err         error
}

// New builds the service from the configuration and the live engine list.
// Engines that do not implement engine.Autocomplete are ignored.
func New(cfg *config.Config, engines []engine.Engine, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}

	opts := Options{
		MinLength:       cfg.Search.AutocompleteMin,
		MaxLength:       DefaultMaxLength,
		Limit:           DefaultLimit,
		Timeout:         time.Duration(cfg.Outgoing.RequestTimeout * float64(time.Second)),
		CacheTTL:        DefaultCacheTTL,
		MaxCacheEntries: maxCacheEntries,
	}
	if opts.MinLength <= 0 {
		opts.MinLength = DefaultMinLength
	}
	if opts.Timeout <= 0 || opts.Timeout > 5*time.Second {
		opts.Timeout = DefaultTimeout
	}

	wanted := strings.Fields(strings.ToLower(strings.ReplaceAll(cfg.Search.Autocomplete, ",", " ")))
	selected := make(map[string]bool, len(wanted))
	for _, name := range wanted {
		if name != "" && name != "false" && name != "none" {
			selected[models.NormalizeCategory(name)] = true
		}
	}

	var sources []engine.SuggestionSource
	for _, eng := range engines {
		suggester, ok := eng.(engine.Autocomplete)
		if !ok {
			continue
		}
		name := models.NormalizeCategory(eng.Info().Name)
		if len(selected) > 0 && !selected[name] && !selected[models.NormalizeCategory(eng.Info().Key)] {
			continue
		}
		sources = append(sources, engine.SuggestionSource{
			Name:   eng.Info().Name,
			Engine: suggester,
			Weight: eng.Info().Weight,
		})
	}
	sort.SliceStable(sources, func(i, j int) bool {
		if sources[i].Weight == sources[j].Weight {
			return sources[i].Name < sources[j].Name
		}
		return sources[i].Weight > sources[j].Weight
	})

	profile, profileErr := netx.ParseProfile(cfg.Outgoing.Impersonate)
	if profileErr != nil {
		log.Warn("ignoring invalid outgoing.impersonate for suggestions", "value", cfg.Outgoing.Impersonate)
		profile = netx.ProfileNone
	}

	return &Service{
		sources:  sources,
		opts:     opts,
		client:   netx.NewImpersonatingClient(cfg.Outgoing, profile),
		log:      log,
		cache:    map[string]cacheEntry{},
		inflight: map[string]*call{},
	}
}

// Enabled reports whether at least one backend is configured.
func (s *Service) Enabled() bool { return s != nil && len(s.sources) > 0 }

// Disable stops the service from answering: used when every configured engine
// turned out to have no suggestion endpoint after all.
func (s *Service) Disable() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.sources = nil
	s.cache = map[string]cacheEntry{}
	s.mu.Unlock()
}

// Backends lists the engines that will be asked, in merge order.
func (s *Service) Backends() []string {
	if s == nil {
		return nil
	}
	out := make([]string, 0, len(s.sources))
	for _, src := range s.sources {
		out = append(out, src.Name)
	}
	return out
}

// MinLength is the shortest query that triggers suggestions.
func (s *Service) MinLength() int {
	if s == nil {
		return DefaultMinLength
	}
	return s.opts.MinLength
}

// Suggest returns completions for query. A query that is too short yields
// ErrTooShort; no configured backend yields ErrDisabled. Upstream failures
// degrade to an empty list rather than an error, because suggestions are a
// convenience and a broken backend must not break the search box.
func (s *Service) Suggest(ctx context.Context, query, language string) ([]string, error) {
	if !s.Enabled() {
		return nil, ErrDisabled
	}

	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) < s.opts.MinLength {
		return nil, ErrTooShort
	}
	if utf8.RuneCountInString(query) > s.opts.MaxLength {
		query = string([]rune(query)[:s.opts.MaxLength])
	}

	key := strings.ToLower(query) + "|" + strings.ToLower(language)
	if cached, ok := s.fromCache(key); ok {
		return cached, nil
	}

	// Collapse identical concurrent requests: the second caller waits for the
	// first instead of asking upstream again.
	s.mu.Lock()
	if existing, ok := s.inflight[key]; ok {
		s.mu.Unlock()
		select {
		case <-existing.done:
			return append([]string(nil), existing.suggestions...), existing.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	current := &call{done: make(chan struct{})}
	s.inflight[key] = current
	s.mu.Unlock()

	suggestions, err := s.fetch(ctx, query, language)

	s.mu.Lock()
	current.suggestions, current.err = suggestions, err
	delete(s.inflight, key)
	close(current.done)
	if err == nil && len(suggestions) > 0 {
		s.store(key, suggestions)
	}
	s.mu.Unlock()

	return suggestions, err
}

// fetch asks every backend and merges the answers.
func (s *Service) fetch(ctx context.Context, query, language string) ([]string, error) {
	type result struct {
		index       int
		name        string
		suggestions []string
		err         error
	}

	results := make(chan result, len(s.sources))
	var wg sync.WaitGroup

	for i, src := range s.sources {
		wg.Add(1)
		go func(index int, src engine.SuggestionSource) {
			defer wg.Done()
			list, err := s.askOne(ctx, src, query, language)
			results <- result{index: index, name: src.Name, suggestions: list, err: err}
		}(i, src)
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	// Collect by source index, then merge in configuration order. Merging in
	// arrival order made the suggestion list depend on which backend happened
	// to answer first, which is both wrong (a higher-weight backend must lead)
	// and untestable.
	collected := make([]result, len(s.sources))
	for res := range results {
		collected[res.index] = res
	}

	seen := map[string]struct{}{}
	merged := make([]string, 0, s.opts.Limit)
	failures := 0
	unsupported := 0

	for _, res := range collected {
		if res.err != nil {
			failures++
			if errors.Is(res.err, engine.ErrNoAutocomplete) {
				unsupported++
			}
			s.log.Debug("suggestion backend failed", "backend", res.name, "error", res.err)
			continue
		}
		for _, suggestion := range res.suggestions {
			key := strings.ToLower(suggestion)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			merged = append(merged, suggestion)
			if len(merged) >= s.opts.Limit {
				break
			}
		}
	}

	if len(merged) == 0 && failures > 0 && failures == len(s.sources) {
		if unsupported == failures {
			// Every configured engine simply has no suggestion endpoint.
			return nil, ErrDisabled
		}
		return nil, fmt.Errorf("suggest: every backend failed")
	}
	return merged, nil
}

// askOne runs a single backend under its own timeout.
func (s *Service) askOne(ctx context.Context, src engine.SuggestionSource, query, language string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, s.opts.Timeout)
	defer cancel()

	q := &models.SearchQuery{Query: query, Language: language, PageNo: 1}
	req, err := src.Engine.AutocompleteRequest(ctx, q)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, engine.ErrNoAutocomplete
	}

	resp, err := s.client.Do(ctx, req)
	if err != nil {
		return nil, err
	}
	return src.Engine.AutocompleteResponse(ctx, resp, q)
}

// fromCache returns a fresh cached answer.
func (s *Service) fromCache(key string) ([]string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.cache[key]
	if !ok {
		return nil, false
	}
	if time.Now().After(entry.expires) {
		delete(s.cache, key)
		return nil, false
	}
	return append([]string(nil), entry.suggestions...), true
}

// store caches an answer, pruning expired entries first.
func (s *Service) store(key string, suggestions []string) {
	if s.opts.CacheTTL <= 0 {
		return
	}
	now := time.Now()
	if len(s.cache) >= s.opts.MaxCacheEntries {
		for k, v := range s.cache {
			if now.After(v.expires) {
				delete(s.cache, k)
			}
		}
		// Still full: drop everything rather than grow without bound.
		if len(s.cache) >= s.opts.MaxCacheEntries {
			s.cache = map[string]cacheEntry{}
		}
	}
	s.cache[key] = cacheEntry{
		suggestions: append([]string(nil), suggestions...),
		expires:     now.Add(s.opts.CacheTTL),
	}
}

// Stats reports cache and backend numbers, for /stats.
func (s *Service) Stats() map[string]any {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	size := len(s.cache)
	pending := len(s.inflight)
	s.mu.Unlock()
	return map[string]any{
		"enabled":      s.Enabled(),
		"backends":     s.Backends(),
		"cache_size":   size,
		"in_flight":    pending,
		"min_length":   s.opts.MinLength,
		"limit":        s.opts.Limit,
		"cache_ttl_ms": s.opts.CacheTTL.Milliseconds(),
	}
}
