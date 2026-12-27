// Package web is the HTTP surface: the search UI, the JSON/CSV/RSS API and the
// small operational endpoints.
package web

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"metasucherengine/internal/bangs"
	"metasucherengine/internal/config"
	"metasucherengine/internal/limiter"
	"metasucherengine/internal/mcp"
	"metasucherengine/internal/models"
	"metasucherengine/internal/query"
	"metasucherengine/internal/search"
	"metasucherengine/internal/suggest"
	"metasucherengine/internal/version"
)

// Server wires the configuration, the searcher and the templates together.
type Server struct {
	cfg      *config.Config
	searcher *search.Searcher
	tmpl     *template.Template
	static   fs.FS
	log      *slog.Logger
	started  time.Time
	// secret signs the preferences cookie; it comes from server.secret_key.
	secret string
	// suggest serves query completions; nil when the engine list has no
	// backend that supports them.
	suggest *suggest.Service
	// limiter enforces the per-client gate; always non-nil, but disabled
	// unless server.limiter is set.
	limiter *limiter.Limiter
	// bangsTable holds the external bang definitions (!!wikipedia q).
	bangsTable *bangs.Table
	// tokens mints address-bound link tokens for clients that the bucket
	// would otherwise throttle.
	tokens *limiter.TokenIssuer
	// mcp answers POST /mcp. Built once so the session URL set survives between
	// calls; nil when the HTTP transport is disabled.
	mcp *mcp.Server
}

// New builds the HTTP layer. Templates and static assets are embedded in the
// binary, so deployment is a single file plus settings.yml.
func New(cfg *config.Config, searcher *search.Searcher, log *slog.Logger) (*Server, error) {
	if log == nil {
		log = slog.Default()
	}
	tmpl, err := template.New("").Funcs(templateFuncs).ParseFS(templatesFS, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}
	staticRoot, err := fs.Sub(staticFS, "static")
	if err != nil {
		return nil, fmt.Errorf("static assets: %w", err)
	}
	guard, err := limiter.New(limiter.Config{
		Enabled:        cfg.Server.Limiter,
		Burst:          cfg.Server.LimiterBurst,
		RatePerMinute:  cfg.Server.LimiterRate,
		TrustedProxies: cfg.Server.TrustedProxies,
		APIKey:         cfg.Server.APIKey,
		BotDetection:   cfg.Server.LimiterBotCheck,
	})
	if err != nil {
		return nil, fmt.Errorf("limiter: %w", err)
	}

	srv := &Server{
		cfg:        cfg,
		searcher:   searcher,
		tmpl:       tmpl,
		static:     staticRoot,
		log:        log,
		started:    time.Now(),
		secret:     cfg.ResolveSecretKey(),
		suggest:    suggest.New(cfg, searcher.Engines(), log),
		limiter:    guard,
		bangsTable: bangs.Default(),
		tokens:     limiter.NewTokenIssuer(cfg.ResolveSecretKey(), 24*time.Hour, time.Now),
	}
	if cfg.MCP.HTTP {
		srv.mcp = mcp.New(searcher, mcp.Options{
			Name:             "metasucherengine",
			Version:          version.Version,
			Instructions:     mcpHTTPInstructions,
			MaxResults:       cfg.MCP.MaxResults,
			ReadPageMaxChars: cfg.MCP.ReadPageMaxChars,
			Fetch:            mcp.NewPageFetcher(0),
		})
	}
	return srv, nil
}

// Close releases the background workers started by the server.
func (srv *Server) Close() {
	if srv != nil && srv.limiter != nil {
		srv.limiter.Close()
	}
}

// Handler returns the router with middleware applied.
func (srv *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", srv.handleHome)
	mux.HandleFunc("GET /search", srv.handleSearch)
	mux.HandleFunc("POST /search", srv.handleSearch)
	mux.HandleFunc("GET /config", srv.handleConfig)
	// The MCP endpoint is registered even when it is disabled: a client that
	// configured the wrong URL should read "disabled" instead of 404.
	mux.HandleFunc("/mcp", srv.handleMCP)
	mux.HandleFunc("GET /stats", srv.handleStats)
	mux.HandleFunc("GET /stats/errors", srv.handleStatsErrors)
	mux.HandleFunc("GET /engine_descriptions.json", srv.handleEngineDescriptions)
	mux.HandleFunc("GET /healthz", srv.handleHealth)
	mux.HandleFunc("GET /opensearch.xml", srv.handleOpenSearch)
	mux.HandleFunc("GET /robots.txt", srv.handleRobots)
	mux.HandleFunc("GET /preferences", srv.handlePreferences)
	mux.HandleFunc("POST /preferences", srv.handlePreferences)
	mux.HandleFunc("GET /clear_cookies", srv.handleClearCookies)
	mux.HandleFunc("GET /about", srv.handleAbout)
	mux.HandleFunc("GET /autocompleter", srv.handleAutocomplete)
	mux.HandleFunc("GET /bangs", srv.handleBangs)
	mux.HandleFunc("GET /image", srv.handleImage)
	mux.HandleFunc("GET /limiter_token", srv.handleLimiterToken)
	mux.HandleFunc("GET /metrics", srv.handleMetrics)
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(srv.static))))
	mux.HandleFunc("GET /favicon.ico", srv.handleFavicon)
	mux.HandleFunc("GET /manifest.json", srv.handleManifest)
	mux.HandleFunc("GET /logo/{size}", srv.handleLogo)
	mux.HandleFunc("GET /rss.xsl", srv.handleRSSXSL)
	mux.HandleFunc("GET /client.css", srv.handleClientCSS)
	mux.HandleFunc("GET /info/{page}", srv.handleInfo)
	mux.HandleFunc("/", srv.handleNotFound)

	// Order matters: recover outermost so a panic anywhere is a 500, security
	// headers and the limiter before logging so a throttled request is logged
	// with its final status.
	return srv.recover(srv.securityHeaders(srv.limit(srv.logRequests(srv.compress(srv.cacheHeaders(mux))))))
}

// ---------------------------------------------------------------------------
// handlers
// ---------------------------------------------------------------------------

func (srv *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	// A bare hit with ?q= is redirected so that reloading keeps working.
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		http.Redirect(w, r, "/search?"+r.URL.RawQuery, http.StatusFound)
		return
	}
	srv.renderPage(w, r, srv.buildData(r, nil, ""), http.StatusOK)
}

func (srv *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		srv.renderError(w, r, "Malformed request", http.StatusBadRequest)
		return
	}

	raw := strings.TrimSpace(r.FormValue("q"))
	if raw == "" {
		srv.renderPage(w, r, srv.buildData(r, nil, ""), http.StatusOK)
		return
	}

	// External bangs hand the query to another site instead of searching here.
	// This happens before query parsing, so "!!x" never reaches the parser and
	// keeps its "unsupported" behaviour for plain "!x".
	if name, rest, ok := bangs.Split(raw); ok {
		if target, found := srv.bangsTable.Resolve(name, rest); found {
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
	}

	req, err := srv.buildSearchQuery(r, raw)
	if err != nil {
		srv.renderError(w, r, err.Error(), http.StatusBadRequest)
		return
	}

	format := strings.ToLower(req.RequestFormat)
	if !srv.cfg.SupportsFormat(format) {
		srv.renderError(w, r, fmt.Sprintf("Format %q is not enabled on this instance", format), http.StatusForbidden)
		return
	}

	budget := time.Duration(srv.cfg.Outgoing.MaxRequestTimeout*float64(time.Second)) + 2*time.Second
	ctx, cancel := context.WithTimeout(r.Context(), budget)
	defer cancel()

	start := time.Now()
	resp := srv.searcher.Search(ctx, req)
	elapsed := time.Since(start)

	switch format {
	case "json":
		srv.writeJSON(w, resp)
	case "csv":
		srv.writeCSV(w, resp)
	case "rss":
		srv.writeRSS(w, r, resp)
	default:
		srv.writeHTML(w, r, req, resp, elapsed)
	}
}

func (srv *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	type engineInfo struct {
		Name       string   `json:"name"`
		Shortcut   string   `json:"shortcut"`
		Categories []string `json:"categories"`
		Paging     bool     `json:"paging"`
		TimeRange  bool     `json:"time_range_support"`
		Weight     float64  `json:"weight"`
	}
	engines := make([]engineInfo, 0, len(srv.searcher.Engines()))
	for _, e := range srv.searcher.Engines() {
		info := e.Info()
		engines = append(engines, engineInfo{
			Name:       info.Name,
			Shortcut:   info.Shortcut,
			Categories: info.Categories,
			Paging:     info.Paging,
			TimeRange:  info.TimeRange,
			Weight:     info.Weight,
		})
	}

	srv.writeJSON(w, map[string]any{
		"limiter":            srv.limiter.Enabled(),
		"plugins":            srv.searcher.Plugins().Names(),
		"autocomplete":       srv.suggest.Backends(),
		"autocomplete_min":   srv.suggest.MinLength(),
		"version":            version.Version,
		"instance_name":      srv.cfg.General.InstanceName,
		"categories":         srv.cfg.Categories(),
		"formats":            srv.cfg.Search.Formats,
		"safe_search":        srv.cfg.Search.SafeSearch,
		"default_lang":       srv.cfg.Search.DefaultLang,
		"max_page":           srv.cfg.Search.MaxPage,
		"results_per_page":   srv.cfg.Search.ResultsPerPage,
		"results_per_domain": srv.cfg.Search.ResultsPerDomain,
		"engines":            engines,
	})
}

func (srv *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	snap := srv.searcher.Stats().Snapshot()
	srv.writeJSON(w, map[string]any{
		"version":        version.Version,
		"uptime_seconds": int64(time.Since(srv.started).Seconds()),
		"queries":        snap.Queries,
		"engines":        snap.Engines,
		"suggest":        srv.suggest.Stats(),
		"limiter":        srv.limiter.Snapshot(),
		"proxies":        srv.searcher.ProxyPool().Snapshot(),
		"traits":         srv.searcher.TraitsStats(),
		"proxy_bytes":    srv.searcher.ProxyPool().BytesUsed(),
		"plugins":        srv.searcher.Plugins().Stats(),
	})
}

func (srv *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (srv *Server) handleOpenSearch(w http.ResponseWriter, r *http.Request) {
	base := srv.baseURL(r)
	w.Header().Set("Content-Type", "application/opensearchdescription+xml; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<OpenSearchDescription xmlns="http://a9.com/-/spec/opensearch/1.1/">
  <ShortName>%s</ShortName>
  <Description>%s metasearch</Description>
  <InputEncoding>UTF-8</InputEncoding>
  <Url type="text/html" method="GET" template="%s/search?q={searchTerms}"/>
  <Url type="application/json" method="GET" template="%s/search?q={searchTerms}&amp;format=json"/>
</OpenSearchDescription>
`, template.HTMLEscapeString(srv.cfg.General.InstanceName),
		template.HTMLEscapeString(srv.cfg.General.InstanceName),
		base, base)
}

func (srv *Server) handleRobots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = fmt.Fprintf(w, "User-agent: *\nDisallow: /search\nAllow: /$\nAllow: /about\nAllow: /static/\n")
}

func (srv *Server) handleFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><defs><linearGradient id="g" x1="4" y1="4" x2="60" y2="60" gradientUnits="userSpaceOnUse"><stop offset="0" stop-color="#3b82f6"/><stop offset=".55" stop-color="#4f46e5"/><stop offset="1" stop-color="#7c3aed"/></linearGradient></defs><rect x="2" y="2" width="60" height="60" rx="15" fill="url(#g)"/><g transform="translate(16 16) scale(1.3333)" fill="none" stroke="#fff" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"><path d="M19.07 4.93A10 10 0 0 0 6.99 3.34"/><path d="M4 6h.01"/><path d="M2.29 9.62a10 10 0 1 0 19.02-1.27"/><path d="M16.24 7.76a6 6 0 1 0-8.01 8.91"/><path d="M12 18h.01"/><path d="M17.99 11.66a6 6 0 0 1-2.22 5.01"/><path d="m13.41 10.59 5.66-5.66"/></g></svg>`))
}

func (srv *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	srv.renderError(w, r, "Page not found", http.StatusNotFound)
}

// ---------------------------------------------------------------------------
// query building
// ---------------------------------------------------------------------------

// buildSearchQuery turns the HTTP request into a resolved models.SearchQuery.
func (srv *Server) buildSearchQuery(r *http.Request, raw string) (*models.SearchQuery, error) {
	parsed := query.Parse(raw, srv.searcher)

	categories := parsed.Categories
	rawCategories := strings.TrimSpace(r.FormValue("categories"))
	if rawCategories == "" {
		rawCategories = strings.TrimSpace(r.FormValue("category"))
	}
	if rawCategories != "" {
		categories = nil
		for _, part := range strings.Split(rawCategories, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			cat := models.NormalizeCategory(part)
			if !srv.searcher.HasCategory(cat) {
				return nil, fmt.Errorf("unknown category %q", part)
			}
			categories = append(categories, cat)
		}
	}
	stored := srv.preferences(r)
	if len(categories) == 0 {
		switch {
		case stored.DefaultCategory != "" && srv.searcher.HasCategory(stored.DefaultCategory):
			categories = []string{stored.DefaultCategory}
		default:
			categories = []string{models.CategoryGeneral}
		}
	}

	// strict_engines is on by default: a client that names an engine which is not
	// enabled on this instance almost certainly wants to know, because the
	// alternative is a silent answer from a different set of engines. Setting it
	// to 0 gives SearXNG's lenient behaviour, where an unknown name is ignored.
	strictEngines := true
	if v := strings.TrimSpace(r.FormValue("strict_engines")); v != "" {
		strictEngines = !isFalsy(v)
	}

	engines := parsed.Engines
	if v := strings.TrimSpace(r.FormValue("engines")); v != "" {
		engines = nil
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if _, ok := srv.searcher.Engine(part); !ok {
				if strictEngines {
					return nil, fmt.Errorf("unknown engine %q", part)
				}
				continue
			}
			engines = append(engines, part)
		}
	}

	// Precedence: explicit parameter, then a bang in the query, then the
	// stored preference, then the instance default.
	language := strings.TrimSpace(r.FormValue("language"))
	if language == "" {
		language = parsed.Language
	}
	if (language == "" || language == "auto") && stored.Language != "" {
		language = stored.Language
	}
	if language == "" || language == "auto" {
		language = srv.cfg.Search.DefaultLang
		if language == "" {
			language = "auto"
		}
	}

	locale := language
	if language == "auto" {
		locale = bestLocale(r)
	}

	safeSearch := srv.cfg.Search.SafeSearch
	if stored.SafeSearch >= 0 {
		safeSearch = stored.SafeSearch
	}
	if v := r.FormValue("safesearch"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 2 {
			safeSearch = n
		}
	}

	timeRange := strings.TrimSpace(r.FormValue("time_range"))
	if timeRange == "" {
		timeRange = parsed.TimeRange
	}
	if timeRange != "" && !models.ValidTimeRange(timeRange) {
		return nil, fmt.Errorf("invalid time range %q", timeRange)
	}

	pageNo := 1
	if v := r.FormValue("pageno"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return nil, errors.New("pageno must be a positive integer")
		}
		pageNo = n
	}
	maxPage := srv.cfg.Search.MaxPage
	if pageNo > maxPage {
		return nil, fmt.Errorf("pageno is limited to %d on this instance", maxPage)
	}

	format := strings.ToLower(strings.TrimSpace(r.FormValue("format")))
	if format == "" {
		format = negotiateFormat(r)
	}

	explain := isTruthy(r.FormValue("explain"))
	includeDomains := splitList(r.FormValue("include_domains"))
	excludeDomains := splitList(r.FormValue("exclude_domains"))

	req := &models.SearchQuery{
		Raw:            raw,
		Query:          parsed.Query,
		Engines:        engines,
		Categories:     categories,
		Language:       language,
		Locale:         locale,
		SafeSearch:     safeSearch,
		TimeRange:      timeRange,
		PageNo:         pageNo,
		Explain:        explain,
		IncludeDomains: includeDomains,
		ExcludeDomains: excludeDomains,
		RequestFormat:  format,
		Timeout:        time.Duration(srv.cfg.Outgoing.RequestTimeout * float64(time.Second)),
	}
	if strings.TrimSpace(req.Query) == "" {
		return nil, errors.New("the query has no search terms")
	}
	// Answer plugins may need to say something about this connection.
	req.ClientIP = srv.limiter.ClientIP(r)
	req.UserAgent = r.UserAgent()
	return req, nil
}

// isTruthy reads the boolean query parameters the way a shell and the SearXNG
// API do: only an explicit false is false, so ?explain (no value) means yes.
func isTruthy(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "", "0", "false", "no", "off":
		return false
	}
	return true
}

// isFalsy is isTruthy inverted, for parameters whose default is on.
func isFalsy(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "0", "false", "no", "off":
		return true
	}
	return false
}

// splitList accepts the two spellings clients actually send for a list:
// "a,b,c" and "a b c", with blank entries dropped.
func splitList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		if field = strings.TrimSpace(field); field != "" {
			out = append(out, field)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// negotiateFormat honours the Accept header for API clients.
func negotiateFormat(r *http.Request) string {
	accept := r.Header.Get("Accept")
	switch {
	case strings.Contains(accept, "application/json"):
		return "json"
	case strings.Contains(accept, "text/csv"):
		return "csv"
	case strings.Contains(accept, "application/rss+xml"), strings.Contains(accept, "application/atom+xml"):
		return "rss"
	}
	return "html"
}

// bestLocale derives a locale from the browser preferences.
func bestLocale(r *http.Request) string {
	header := r.Header.Get("Accept-Language")
	if header == "" {
		return "en"
	}
	first := strings.Split(header, ",")[0]
	first = strings.Split(first, ";")[0]
	first = strings.TrimSpace(first)
	if first == "" {
		return "en"
	}
	return first
}

// ---------------------------------------------------------------------------
// output
// ---------------------------------------------------------------------------

func (srv *Server) writeJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(payload); err != nil {
		srv.log.Error("encode json", "error", err)
	}
}

func (srv *Server) writeCSV(w http.ResponseWriter, resp *models.Response) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="results.csv"`)
	cw := csv.NewWriter(w)
	defer cw.Flush()
	_ = cw.Write([]string{"title", "url", "content", "engines"})
	for _, res := range resp.Results {
		_ = cw.Write([]string{res.Title, res.URL, res.Content, strings.Join(res.Engines, ",")})
	}
}

// rssFeed is the RSS 2.0 document served for format=rss.
type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Items       []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	GUID        string `xml:"guid"`
}

func (srv *Server) writeRSS(w http.ResponseWriter, r *http.Request, resp *models.Response) {
	feed := rssFeed{Version: "2.0", Channel: rssChannel{
		Title:       srv.cfg.General.InstanceName + " — " + resp.Query,
		Link:        srv.baseURL(r) + "/search?q=" + url.QueryEscape(resp.Query),
		Description: "Metasearch results for " + resp.Query,
	}}
	for _, res := range resp.Results {
		feed.Channel.Items = append(feed.Channel.Items, rssItem{
			Title:       res.Title,
			Link:        res.URL,
			Description: res.Content,
			GUID:        res.URL,
		})
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	if _, err := w.Write([]byte(xml.Header)); err != nil {
		return
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	_ = enc.Encode(feed)
}

func (srv *Server) writeHTML(w http.ResponseWriter, r *http.Request, req *models.SearchQuery, resp *models.Response, elapsed time.Duration) {
	data := srv.buildData(r, resp, "")
	data.Query = req.Raw
	data.SearchText = req.Query
	data.Category = strings.Join(req.Categories, ",")
	data.Pageno = req.PageNo
	data.TimeRange = req.TimeRange
	data.SafeSearch = req.SafeSearch
	data.Language = req.Language
	data.SelectedEngines = req.Engines
	data.ElapsedMs = float64(elapsed.Microseconds()) / 1000
	srv.finalizeData(r, data, req)
	srv.renderPage(w, r, data, http.StatusOK)
}

func (srv *Server) renderPage(w http.ResponseWriter, r *http.Request, data *pageData, status int) {
	srv.renderNamed(w, r, "index.html", data, status)
}

// renderNamed executes one of the embedded templates.
func (srv *Server) renderNamed(w http.ResponseWriter, r *http.Request, name string, data any, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// The same page in two languages is two representations: say so, or a
	// shared cache can hand a German body to an English reader.
	if page, ok := data.(*pageData); ok && page.Locale != "" {
		w.Header().Set("Content-Language", page.Locale)
		appendVaryToken(w.Header(), "Accept-Language")
	}
	w.WriteHeader(status)
	if err := srv.tmpl.ExecuteTemplate(w, name, data); err != nil {
		// The header is already written; log loudly so a template regression
		// does not fail silently.
		srv.log.Error("render template", "template", name, "error", err)
	}
}

func (srv *Server) renderError(w http.ResponseWriter, r *http.Request, message string, status int) {
	data := srv.buildData(r, nil, message)
	srv.renderPage(w, r, data, status)
}

// ---------------------------------------------------------------------------
// middleware
// ---------------------------------------------------------------------------

func (srv *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' data: https:; style-src 'self'; form-action 'self'; frame-ancestors 'self'")
		if srv.cfg.Server.CORS {
			h.Set("Access-Control-Allow-Origin", "*")
		}
		next.ServeHTTP(w, r)
	})
}

func (srv *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if srv.cfg.General.Debug || rec.status >= 400 {
			srv.log.Info("request",
				"method", r.Method, "path", r.URL.Path, "status", rec.status,
				"duration_ms", float64(time.Since(start).Microseconds())/1000,
				"remote", clientIP(r))
		}
	})
}

func (srv *Server) recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				srv.log.Error("panic serving request", "path", r.URL.Path, "panic", v)
				http.Error(w, "internal server error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the connection through the logger,
// so a streaming handler's Flush is not swallowed.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// clientIP returns the address to log, honouring a reverse proxy header.
func clientIP(r *http.Request) string {
	if v := r.Header.Get("X-Forwarded-For"); v != "" {
		return strings.TrimSpace(strings.Split(v, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// baseURL is the absolute prefix used in links and feeds.
func (srv *Server) baseURL(r *http.Request) string {
	if base := srv.cfg.BaseURL(); base != "" {
		return base
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
		scheme = proto
	}
	return scheme + "://" + r.Host
}
