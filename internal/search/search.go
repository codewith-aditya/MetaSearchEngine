// Package search is the orchestrator. It selects engines, fans the query out
// concurrently, collects their results and merges them into one ranked list.
package search

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/engine/traits"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
	"metasucherengine/internal/plugin"
	"metasucherengine/internal/plugins"
	"metasucherengine/internal/scheduler"
	"metasucherengine/internal/suspension"
)

// maxConcurrent bounds how many engines are queried at the same time. It is
// deliberately above the size of the biggest category (41 engines) so that one
// query needs a single wave: with 16, a general search ran three sequential
// waves and the slowest engine in each wave dominated the latency.
const maxConcurrent = 64

// Searcher owns the engine set and executes queries against it.
type Searcher struct {
	cfg       *config.Config
	client    *netx.Client
	engines   []engine.Engine
	byName    map[string]engine.Engine
	byCat     map[string][]engine.Engine
	plugins   *plugins.Pipeline
	answers   *plugin.Pipeline
	suspended *suspension.Tracker
	stats     *Stats
	proxies   *netx.ProxyPool
	traits    *scheduler.Scheduler
	log       *slog.Logger
}

// New builds a searcher from the configuration. Engines whose type has no Go
// implementation are skipped with a warning instead of failing the start-up,
// so a settings file can carry the full SearXNG engine list.
func New(cfg *config.Config, log *slog.Logger) (*Searcher, error) {
	if log == nil {
		log = slog.Default()
	}
	profile, err := netx.ParseProfile(cfg.Outgoing.Impersonate)
	if err != nil {
		return nil, fmt.Errorf("outgoing.impersonate: %w", err)
	}

	strategy, err := netx.ParseProxyStrategy(cfg.Outgoing.ProxyStrategy)
	if err != nil {
		return nil, fmt.Errorf("outgoing.proxy_strategy: %w", err)
	}
	pool := netx.NewProxyPool(cfg.ProxyURLs(), netx.ProxyOptions{
		Strategy:    strategy,
		Cooldown:    time.Duration(cfg.Outgoing.ProxyCooldown * float64(time.Second)),
		MaxFailures: cfg.Outgoing.ProxyMaxFailures,
		BudgetBytes: int64(cfg.Outgoing.ProxyBudgetGB * 1024 * 1024 * 1024),
	})

	s := &Searcher{
		cfg:     cfg,
		client:  netx.NewImpersonatingClient(cfg.Outgoing, profile),
		byName:  map[string]engine.Engine{},
		byCat:   map[string][]engine.Engine{},
		plugins: plugins.New(cfg),
		answers: plugin.New(cfg, log),
		suspended: suspension.New(suspension.Config{
			BanTime: time.Duration(cfg.Search.BanTimeOnError * float64(time.Second)),
			MaxTime: time.Duration(cfg.Search.MaxBanTime * float64(time.Second)),
		}),
		stats:   NewStats(),
		log:     log,
		proxies: pool,
	}

	for _, ec := range cfg.EnabledEngines() {
		eng, err := engine.New(ec)
		if err != nil {
			log.Warn("skipping engine", "engine", ec.Name, "reason", err)
			continue
		}
		info := eng.Info()
		if _, dup := s.byName[info.Name]; dup {
			log.Warn("duplicate engine name, skipped", "engine", info.Name)
			continue
		}
		s.engines = append(s.engines, eng)
		s.byName[info.Name] = eng
		for _, cat := range info.Categories {
			cat = models.NormalizeCategory(cat)
			s.byCat[cat] = append(s.byCat[cat], eng)
		}
	}

	if len(s.engines) == 0 {
		return nil, errors.New("no usable engine: every entry in engines: is disabled or unknown")
	}

	// Optional: refresh the engine language/region tables from upstream at
	// runtime. Uses the searcher's own client, so it inherits impersonation and
	// the proxy pool.
	if cfg.Traits.Enabled {
		refresher := scheduler.HTTPRefresher(s.client, cfg.Traits.URL)
		s.traits = scheduler.New(time.Duration(cfg.Traits.Interval*float64(time.Second)), refresher, log)
		s.traits.Start(context.Background())
		log.Info("engine traits refresh enabled", "url", cfg.Traits.URL, "interval_s", cfg.Traits.Interval)
	}
	return s, nil
}

// TraitsStats reports the optional traits refresh, for /stats.
func (s *Searcher) TraitsStats() map[string]any {
	if s.traits == nil {
		return map[string]any{"enabled": false}
	}
	return map[string]any{
		"enabled":    true,
		"engines":    len(traits.Overlay()),
		"last_run":   s.traits.LastRun(),
		"last_error": s.traits.LastError(),
	}
}

// Close stops the background workers owned by the searcher.
func (s *Searcher) Close() {
	if s != nil && s.traits != nil {
		s.traits.Stop()
	}
}

// ProxyPool exposes the proxy pool, for /stats and /metrics.
func (s *Searcher) ProxyPool() *netx.ProxyPool { return s.proxies }

// chooseProxy resolves the proxy for one engine: an engine-specific entry wins
// over the shared pool, and an empty pool means "go direct".
func (s *Searcher) chooseProxy(engineName string) (*netx.ProxyEntry, *url.URL) {
	if raw := s.cfg.EngineProxyURL(engineName); raw != "" {
		proxyURL, err := netx.SingleProxy(raw)
		if err != nil {
			s.log.Warn("ignoring invalid engine proxy", "engine", engineName, "error", err)
		} else if proxyURL != nil {
			return nil, proxyURL
		}
	}
	return s.proxies.Pick()
}

// Suspended exposes the circuit breaker, for /stats and /metrics.
func (s *Searcher) Suspended() *suspension.Tracker { return s.suspended }

// Plugins exposes the answer pipeline, for /stats and /config.
func (s *Searcher) Plugins() *plugin.Pipeline { return s.answers }

// Stats exposes the per-engine counters.
func (s *Searcher) Stats() *Stats { return s.stats }

// Engines returns the live engine list.
func (s *Searcher) Engines() []engine.Engine { return s.engines }

// Engine returns one engine by display name.
func (s *Searcher) Engine(name string) (engine.Engine, bool) {
	e, ok := s.byName[name]
	return e, ok
}

// EnginesByCategory lists the engine names serving a category.
func (s *Searcher) EnginesByCategory(category string) []string {
	out := []string{}
	for _, e := range s.byCat[models.NormalizeCategory(category)] {
		out = append(out, e.Info().Name)
	}
	return out
}

// HasCategory implements query.Resolver.
func (s *Searcher) HasCategory(category string) bool {
	_, ok := s.byCat[models.NormalizeCategory(category)]
	return ok
}

// EngineByShortcut implements query.Resolver.
func (s *Searcher) EngineByShortcut(shortcut string) (string, bool) {
	for _, e := range s.engines {
		if strings.EqualFold(e.Info().Shortcut, shortcut) {
			return e.Info().Name, true
		}
	}
	return "", false
}

// EngineByName implements query.Resolver.
func (s *Searcher) EngineByName(name string) (string, bool) {
	for _, e := range s.engines {
		if strings.EqualFold(e.Info().Name, models.NormalizeCategory(name)) {
			return e.Info().Name, true
		}
	}
	return "", false
}

// Categories implements query.Resolver.
func (s *Searcher) Categories() []string {
	out := make([]string, 0, len(s.byCat))
	for cat := range s.byCat {
		out = append(out, cat)
	}
	sort.Strings(out)
	return out
}

// outcome is what one engine reports back to the orchestrator.
type outcome struct {
	name       string
	results    *engine.Results
	err        error
	skipped    bool
	suspended  bool
	retryAfter time.Duration
	load       float64
	total      float64
	resultCats []string
}

// Search executes q and returns the merged response.
func (s *Searcher) Search(ctx context.Context, q *models.SearchQuery) *models.Response {
	if q == nil {
		return &models.Response{Results: []models.Result{}}
	}
	if q.PageNo < 1 {
		q.PageNo = 1
	}

	selected := s.selectEngines(q)
	var pluginResults []models.Result
	response := &models.Response{
		Query:               q.Query,
		Results:             []models.Result{},
		Answers:             []models.Answer{},
		Corrections:         []string{},
		Infoboxes:           []models.Infobox{},
		Suggestions:         []string{},
		Timings:             []models.Timing{},
		UnresponsiveEngines: [][2]string{},
		PageNo:              q.PageNo,
	}
	if len(selected) == 0 {
		response.Results = mergeFront(pluginResults, response.Results)
		response.NumberOfResults = len(response.Results)
		return response
	}

	// Answer plugins run first: a calculation or a conversion is known before
	// any engine answers, and stays available if every engine fails.
	if answer := s.answers.Run(ctx, plugin.Query{
		Text:      q.Query,
		Language:  q.Language,
		ClientIP:  q.ClientIP,
		UserAgent: q.UserAgent,
		Now:       time.Now(),
	}); answer != nil {
		response.Answers = append(response.Answers, answer.Answers...)
		response.Infoboxes = append(response.Infoboxes, answer.Infoboxes...)
		if answer.Suggestion != "" {
			response.Suggestions = appendUnique(response.Suggestions, answer.Suggestion)
		}
		pluginResults = answer.Results
	}

	start := time.Now()
	s.stats.IncQueries()

	sem := make(chan struct{}, maxConcurrent)
	outcomes := make(chan outcome, len(selected))
	var wg sync.WaitGroup

	for _, eng := range selected {
		wg.Add(1)
		go func(eng engine.Engine) {
			defer wg.Done()

			// Circuit breaker: an engine that keeps failing is skipped until its
			// backoff expires, and reported as suspended rather than failed.
			if ok, retryAfter := s.suspended.Allowed(eng.Info().Name); !ok {
				outcomes <- outcome{name: eng.Info().Name, suspended: true, retryAfter: retryAfter}
				return
			}

			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				outcomes <- outcome{name: eng.Info().Name, err: ctx.Err()}
				return
			}

			outcomes <- s.runEngine(ctx, eng, q)
		}(eng)
	}

	go func() {
		wg.Wait()
		close(outcomes)
	}()

	container := newContainer()
	for out := range outcomes {
		info := engineInfo(selected, out.name)
		s.stats.Observe(out.name, len(out.resultsOrEmpty()), out.err, out.load, classify(out.err))

		response.Timings = append(response.Timings, models.Timing{
			Engine: out.name,
			Total:  round(out.total),
			Load:   round(out.load),
		})

		switch {
		case out.suspended:
			response.UnresponsiveEngines = append(response.UnresponsiveEngines,
				[2]string{out.name, "suspended"})
			s.log.Debug("engine suspended", "engine", out.name, "retry_after", out.retryAfter)
		case out.skipped:
			// Engine declined this query (e.g. paging unsupported).
		case out.err != nil:
			response.UnresponsiveEngines = append(response.UnresponsiveEngines,
				[2]string{out.name, classify(out.err)})
			// A client that walked away is not the engine's fault: only record
			// a failure the engine actually caused.
			if !errors.Is(out.err, context.Canceled) {
				s.suspended.Failure(out.name, classify(out.err))
			}
			s.log.Debug("engine failed", "engine", out.name, "error", out.err)
		case out.results != nil:
			s.suspended.Success(out.name)
			container.addAll(out.results.Results, out.name, info.Weight, firstCategory(info))
			response.Suggestions = appendUnique(response.Suggestions, out.results.Suggestions...)
			response.Corrections = appendUnique(response.Corrections, out.results.Corrections...)
			response.Answers = append(response.Answers, out.results.Answers...)
			response.Infoboxes = append(response.Infoboxes, out.results.Infoboxes...)
		}
	}

	results := container.close(s.cfg, q)
	// Domain filters are a hard restriction the client asked for, so they run
	// before ordering and before the cap: a filtered-out result must not consume
	// one of the result slots, and NumberOfResults must describe what survived.
	results = filterDomains(results, q.IncludeDomains, q.ExcludeDomains)
	s.plugins.Apply(results)
	// Optional abuse filter (onion blocklist); only meaningful over Tor.
	if s.cfg.Plugins["ahmia_filter"] {
		results = plugin.FilterAhmiaResults(results)
	}

	// Infoboxes arrive in completion order; merge duplicates and order them so
	// the page is stable between two identical queries.
	mergedInfoboxes, infoboxEngines := mergeInfoboxes(response.Infoboxes)
	for i := range mergedInfoboxes {
		if names := infoboxEngines[InfoboxKey(mergedInfoboxes[i])]; len(names) > 0 {
			mergedInfoboxes[i].Engines = names
		}
	}
	response.Infoboxes = orderInfoboxes(mergedInfoboxes)

	ordered := mergeFront(pluginResults, s.orderResults(results, q))
	ordered = filterDomains(ordered, q.IncludeDomains, q.ExcludeDomains)
	// Keep the top of the page from being one domain; capResults then bounds the
	// payload without reordering what is left.
	ordered = diversify(ordered, s.cfg.Search.ResultsPerPage, s.cfg.Search.ResultsPerDomain)
	response.NumberOfResults = len(ordered)
	response.Results = capResults(ordered, s.cfg.Search.ResultsPerPage)
	response.ResultsReturned = len(response.Results)
	if q.Explain {
		response.QueryUnderstanding = understandQuery(q)
	} else {
		// The breakdown is ranking debug output: keep the payload clean unless the
		// client asked for it.
		for i := range response.Results {
			response.Results[i].Breakdown = nil
		}
	}
	response.Suggestions = appendUnique(response.Suggestions, s.suggestions(ctx, q)...)

	sort.Slice(response.Timings, func(i, j int) bool {
		return response.Timings[i].Engine < response.Timings[j].Engine
	})
	s.log.Debug("search done",
		"query", q.Query, "engines", len(selected), "results", len(response.Results),
		"elapsed", time.Since(start))

	return response
}

// runEngine performs the request/response cycle for a single engine.
func (s *Searcher) runEngine(ctx context.Context, eng engine.Engine, q *models.SearchQuery) outcome {
	info := eng.Info()
	name := info.Name

	timeout := q.Timeout
	if timeout <= 0 {
		timeout = info.Timeout
	}
	if timeout <= 0 {
		timeout = time.Duration(s.cfg.Outgoing.RequestTimeout * float64(time.Second))
	}
	engCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	begin := time.Now()

	req, err := eng.Request(engCtx, q)
	if err != nil {
		return outcome{name: name, err: err}
	}
	if req == nil {
		return outcome{name: name, skipped: true, total: time.Since(begin).Seconds()}
	}

	// The search language reaches every engine, not only the ones with a
	// language query parameter: an Accept-Language header is what makes an
	// engine serve German pages even when its API has no language field. An
	// engine that set its own header (or opted out in settings.yml) keeps it.
	applyLanguage(req, q.Language, engineSettings(eng))

	// Proxy selection happens after the engine built its request, so engines
	// stay unaware of proxies entirely.
	if entry, proxyURL := s.chooseProxy(name); proxyURL != nil {
		req.Proxy = proxyURL
		if entry != nil {
			req.ProxyReport = func(bytes int64, err error) {
				// A 403/429 is the engine's policy towards this IP, not proof
				// that the proxy is broken. Counting it would cool the whole
				// pool down after two blocked engines and silently send later
				// searches direct.
				if errors.Is(err, netx.ErrBlocked) {
					err = nil
				}
				s.proxies.Report(entry, bytes, err)
			}
		}
	}

	resp, err := s.client.Do(engCtx, req)
	if err != nil {
		total := time.Since(begin).Seconds()
		if resp != nil {
			return outcome{name: name, err: err, load: resp.Load, total: total}
		}
		return outcome{name: name, err: err, total: total}
	}
	load := resp.Load

	parsed, err := eng.Response(engCtx, resp, q)
	total := time.Since(begin).Seconds()
	if err != nil {
		return outcome{name: name, err: err, load: load, total: total}
	}
	if parsed == nil {
		return outcome{name: name, results: &engine.Results{}, load: load, total: total}
	}
	return outcome{name: name, results: parsed, load: load, total: total}
}

// selectEngines resolves the query's engines, falling back to the categories.
func (s *Searcher) selectEngines(q *models.SearchQuery) []engine.Engine {
	if len(q.Engines) > 0 {
		out := make([]engine.Engine, 0, len(q.Engines))
		for _, name := range q.Engines {
			if e, ok := s.byName[name]; ok {
				out = append(out, e)
			}
		}
		return out
	}

	cats := q.Categories
	if len(cats) == 0 {
		cats = []string{models.CategoryGeneral}
	}
	seen := map[string]bool{}
	var out []engine.Engine
	for _, cat := range cats {
		for _, e := range s.byCat[models.NormalizeCategory(cat)] {
			if seen[e.Info().Name] {
				continue
			}
			seen[e.Info().Name] = true
			out = append(out, e)
		}
	}
	return out
}

// orderResults sorts by score and, when several categories were requested,
// interleaves them so every tab gets a fair share of the first page.
func (s *Searcher) orderResults(results []models.Result, q *models.SearchQuery) []models.Result {
	if len(results) == 0 {
		return results
	}
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Score == results[j].Score {
			return results[i].URL < results[j].URL
		}
		return results[i].Score > results[j].Score
	})

	if len(q.Categories) <= 1 {
		return results
	}

	// Round-robin over categories, keeping the score order inside each.
	queues := map[string][]models.Result{}
	var order []string
	for _, r := range results {
		cat := r.Category
		if cat == "" {
			cat = models.CategoryGeneral
		}
		if _, ok := queues[cat]; !ok {
			order = append(order, cat)
		}
		queues[cat] = append(queues[cat], r)
	}
	out := make([]models.Result, 0, len(results))
	for len(out) < len(results) {
		progressed := false
		for _, cat := range order {
			q := queues[cat]
			if len(q) == 0 {
				continue
			}
			out = append(out, q[0])
			queues[cat] = q[1:]
			progressed = true
		}
		if !progressed {
			break
		}
	}
	return out
}

// applyLanguage puts the search language on the request as an Accept-Language
// header, unless the engine already decided its own value.
//
// Every engine gets this, because most of them have no language parameter at
// all: their site localises from the header, so "de" is the difference between
// German and English results for an engine like Mojeek, Marginalia or any of the
// wikis. The per-engine "send_accept_language_header: false" in settings.yml
// turns it off, and an engine that set the header itself (360 search, Baidu)
// wins.
func applyLanguage(req *netx.Request, language string, ec config.EngineConfig) {
	if req == nil {
		return
	}
	if ec.SendAcceptHdr != nil && !*ec.SendAcceptHdr {
		return
	}
	if req.Header.Get("Accept-Language") != "" {
		return
	}
	value := acceptLanguage(language)
	if value == "" {
		return
	}
	req.Header.Set("Accept-Language", value)
}

// engineSettings returns the settings entry behind an engine, or the zero entry
// for an engine that does not embed *engine.Base (a test double, say).
func engineSettings(eng engine.Engine) config.EngineConfig {
	type configurable interface {
		Config() config.EngineConfig
	}
	if c, ok := eng.(configurable); ok {
		return c.Config()
	}
	return config.EngineConfig{}
}

// acceptLanguage renders a search language as an Accept-Language value.
//
// "auto" and an empty code mean "let the engine decide", so the caller's header
// is left alone. A regional code keeps its region and is backed by the bare
// language ("de-AT,de;q=0.9"), and everything is backed by English at a lower
// quality so an engine that has no content in the requested language still
// answers instead of returning nothing.
func acceptLanguage(language string) string {
	code := strings.ToLower(strings.TrimSpace(language))
	code = strings.ReplaceAll(code, "_", "-")
	if code == "" || code == "auto" || code == "all" {
		return ""
	}
	primary, rest, hasRest := strings.Cut(code, "-")
	region := strings.ToUpper(rest)
	if primary == "en" && !hasRest {
		return "en-US,en;q=0.9"
	}
	if hasRest && region != "" {
		return code + "," + primary + ";q=0.9,en;q=0.6"
	}
	return primary + ",en;q=0.6"
}

// understandQuery reports what the searcher did with the request: the terms the
// ranking used, the filters it applied and the tokens the query parser stripped.
// It is built from the same helpers the ranking uses, so an explain response
// cannot describe a ranking that did not happen.
func understandQuery(q *models.SearchQuery) *models.QueryUnderstanding {
	if q == nil {
		return nil
	}
	understanding := &models.QueryUnderstanding{
		Query:          q.Query,
		Language:       q.Language,
		Categories:     append([]string(nil), q.Categories...),
		Engines:        append([]string(nil), q.Engines...),
		TimeRange:      q.TimeRange,
		Years:          queryYears(q.Query),
		IncludeDomains: append([]string(nil), q.IncludeDomains...),
		ExcludeDomains: append([]string(nil), q.ExcludeDomains...),
		PageNo:         q.PageNo,
		SafeSearch:     q.SafeSearch,
	}
	understanding.Terms = relevanceTerms(q)
	return understanding
}

// suggestions returns the query completions for the UI. Only engines that do
// not need an extra round trip are used, so this stays cheap.
func (s *Searcher) suggestions(ctx context.Context, q *models.SearchQuery) []string {
	return nil
}

func engineInfo(list []engine.Engine, name string) engine.Info {
	for _, e := range list {
		if e.Info().Name == name {
			return e.Info()
		}
	}
	return engine.Info{Weight: 1}
}

func firstCategory(info engine.Info) string {
	if len(info.Categories) > 0 {
		return models.NormalizeCategory(info.Categories[0])
	}
	return models.CategoryGeneral
}

func (o outcome) resultsOrEmpty() []models.Result {
	if o.results == nil {
		return nil
	}
	return o.results.Results
}

func appendUnique(dst []string, values ...string) []string {
	seen := map[string]bool{}
	for _, v := range dst {
		seen[v] = true
	}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		dst = append(dst, v)
	}
	return dst
}

func round(v float64) float64 {
	return float64(int64(v*10000+0.5)) / 10000
}

// classify maps an engine failure to the label SearXNG reports.
func classify(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "timeout"
	case strings.Contains(strings.ToLower(err.Error()), "timeout"):
		return "timeout"
	case errors.Is(err, netx.ErrBlocked):
		if strings.Contains(err.Error(), "429") {
			return "too many requests"
		}
		return "access denied"
	case strings.Contains(strings.ToLower(err.Error()), "captcha"):
		return "CAPTCHA"
	case isAPIError(err):
		// The engine answered, the API said no ("too busy", "error_code"...).
		return "engine error"
	case strings.Contains(strings.ToLower(err.Error()), "token"):
		// An engine that needs a per-query token (vqd, csrf, ...) cannot get
		// one in a single request; say so instead of calling it a crash.
		return "token required"
	case strings.Contains(strings.ToLower(err.Error()), "parse"):
		return "unexpected crash"
	default:
		return "unexpected crash"
	}
}

// capResults bounds the payload. The engine-side totals stay in
// NumberOfResults, so a client can report "showing N of M" instead of pretending
// the rest does not exist.
func capResults(results []models.Result, limit int) []models.Result {
	if limit <= 0 || len(results) <= limit {
		return results
	}
	return results[:limit]
}

// mergeFront puts plugin results in front of engine results without turning an
// empty list into nil, so JSON clients always see [] and never null.
func mergeFront(front, back []models.Result) []models.Result {
	if len(front) == 0 {
		if back == nil {
			return []models.Result{}
		}
		return back
	}
	return append(front, back...)
}

// isAPIError recognises the JSON-API refusals engines surface verbatim
// (MediaWiki "cirrussearch-too-busy-error", Stack Exchange error_id, Deezer
// quota objects). They are the upstream's fault, not a parser crash.
func isAPIError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	for _, marker := range []string{"too busy", "error code", "error_code", "api error", "quota", "rate limit"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

// DedupKey normalises a URL so that the same page from two engines collapses
// into one result.
func DedupKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return strings.ToLower(raw)
	}
	u.Fragment = ""
	u.Scheme = "https"
	q := u.Query()
	for key := range q {
		if plugins.IsTrackingParam(key) {
			q.Del(key)
		}
	}
	u.RawQuery = q.Encode()
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	path := strings.TrimSuffix(u.Path, "/")
	return fmt.Sprintf("%s%s?%s", host, path, u.RawQuery)
}
