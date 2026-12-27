// Package config loads a SearXNG-style settings.yml and resolves it into
// typed configuration for the server, the search orchestrator and each engine.
package config

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config is the root of settings.yml.
type Config struct {
	UseDefaultSettings bool           `yaml:"use_default_settings"`
	General            General        `yaml:"general"`
	Brand              Brand          `yaml:"brand"`
	Search             Search         `yaml:"search"`
	Server             Server         `yaml:"server"`
	Outgoing           Outgoing       `yaml:"outgoing"`
	Engines            []EngineConfig `yaml:"engines"`
	CategoriesAsTabs   []string       `yaml:"categories_as_tabs"`
	// Plugins toggles the query-time answer plugins by name.
	Plugins map[string]bool `yaml:"plugins"`
	// PluginTimeout bounds the whole answer pipeline, in seconds.
	PluginTimeout float64 `yaml:"plugin_timeout"`
	// Traits configures the optional runtime refresh of engine language and
	// region tables (SearXNG's scheduler + fetch_traits).
	Traits Traits `yaml:"traits"`
	// MCP configures the Model Context Protocol server: stdio always, plus an
	// HTTP endpoint when asked for.
	MCP                MCP             `yaml:"mcp"`
	Path               string          `yaml:"-"`
	SecretKey          string          `yaml:"-"`
	DisabledEngines    map[string]bool `yaml:"-"`
	EnabledEngineTypes map[string]bool `yaml:"-"`
}

// Traits configures the engine-traits overlay refresh.
type Traits struct {
	Enabled bool   `yaml:"enabled"`
	URL     string `yaml:"url"`
	// Interval is the refresh period in seconds.
	Interval float64 `yaml:"interval"`
}

// MCP configures the Model Context Protocol server.
//
// stdio needs no configuration at all - the client starts the binary and speaks
// JSON-RPC over its pipes. The HTTP transport is opt-in because an endpoint that
// runs a search and fetches arbitrary pages on request is a very different thing
// to expose than a search form.
type MCP struct {
	// HTTP enables POST /mcp (Streamable HTTP transport).
	HTTP bool `yaml:"http"`
	// AuthToken is the bearer token /mcp requires when set. Empty means the
	// endpoint answers loopback clients only.
	AuthToken string `yaml:"auth_token"`
	// AllowedHosts restricts the Host header on /mcp. Empty means "any Host",
	// which is only safe behind a proxy that sets the header itself.
	AllowedHosts []string `yaml:"allowed_hosts"`
	// MaxResults caps the search tool (default 10, hard ceiling 50).
	MaxResults int `yaml:"max_results"`
	// ReadPageMaxChars caps read_page (default 8000, ceiling 40000).
	ReadPageMaxChars int `yaml:"read_page_max_chars"`
}

// defaultTraitsURL is the upstream trait table.
const defaultTraitsURL = "https://raw.githubusercontent.com/searxng/searxng/master/searx/data/engine_traits.json"

// General holds instance-wide settings.
type General struct {
	InstanceName   string `yaml:"instance_name"`
	Debug          bool   `yaml:"debug"`
	EnableMetrics  bool   `yaml:"enable_metrics"`
	PublicInstance bool   `yaml:"public_instance"`
}

// Brand holds UI skinning options.
type Brand struct {
	NewStyle  bool   `yaml:"new_style"`
	CustomCSS string `yaml:"custom_css"`
}

// Search holds search defaults.
type Search struct {
	SafeSearch   int    `yaml:"safe_search"`
	Autocomplete string `yaml:"autocomplete"`
	// AutocompleteMin is the shortest query that triggers suggestions.
	AutocompleteMin int      `yaml:"autocomplete_min"`
	DefaultLang     string   `yaml:"default_lang"`
	Languages       []string `yaml:"languages"`
	Formats         []string `yaml:"formats"`
	MaxPage         int      `yaml:"max_page"`
	// ResultsPerPage caps how many merged results one response carries. The
	// engines still decide what exists; this only bounds the payload.
	ResultsPerPage int `yaml:"results_per_page"`
	// ResultsPerDomain caps how often one host may appear in the first
	// results_per_page positions. 0 disables the cap.
	ResultsPerDomain int     `yaml:"results_per_domain"`
	DefaultEngine    string  `yaml:"default_engine"`
	BanTimeOnError   float64 `yaml:"ban_time_on_fail"`
	MaxBanTime       float64 `yaml:"max_ban_time_on_fail"`
	EnableHTTP       bool    `yaml:"enable_http"`
}

// Server holds HTTP server settings.
type Server struct {
	Port        int    `yaml:"port"`
	BindAddress string `yaml:"bind_address"`
	BaseURL     string `yaml:"base_url"`
	SecretKey   string `yaml:"secret_key"`
	Limiter     bool   `yaml:"limiter"`
	// LimiterBurst is how many requests one client may make back to back.
	LimiterBurst int `yaml:"limiter_burst"`
	// LimiterRate is the sustained refill rate per minute.
	LimiterRate int `yaml:"limiter_rate"`
	// LimiterBotCheck enables the browser-likeness heuristics.
	LimiterBotCheck bool `yaml:"limiter_bot_check"`
	// TrustedProxies lists CIDRs whose X-Forwarded-For is believed.
	TrustedProxies []string `yaml:"trusted_proxies"`
	// APIKey, when set, bypasses the limiter for trusted clients.
	APIKey       string `yaml:"api_key"`
	PublicTLS    bool   `yaml:"public_tls"`
	ImageProxy   bool   `yaml:"image_proxy"`
	Method       string `yaml:"method"`
	HTTPProtocol bool   `yaml:"http_protocol_version"`
	KeepAlive    bool   `yaml:"keep_alive"`
	CORS         bool   `yaml:"cors"`
}

// Outgoing holds the HTTP client settings used towards the engines.
type Outgoing struct {
	RequestTimeout    float64 `yaml:"request_timeout"`
	MaxRequestTimeout float64 `yaml:"max_request_timeout"`
	PoolConnections   int     `yaml:"pool_connections"`
	PoolMaxSize       int     `yaml:"pool_maxsize"`
	UserAgentSuffix   string  `yaml:"useragent_suffix"`
	ExtraProxyForTor  bool    `yaml:"extra_proxy_timeout"`
	Verify            *bool   `yaml:"verify"`
	EnableHTTP2       bool    `yaml:"enable_http2"`
	// Impersonate selects a browser TLS fingerprint: chrome, firefox, safari,
	// edge, random. Empty means a plain Go TLS client.
	Impersonate string `yaml:"impersonate"`

	// Proxies maps "all", "http" or "https" to a proxy URL. A value may be an
	// "env:NAME" reference so credentials stay out of the settings file.
	Proxies map[string]string `yaml:"proxies"`
	// ProxyFile is a newline-separated proxy list ("#" comments allowed),
	// relative to the settings directory.
	ProxyFile string `yaml:"proxy_file"`
	// ProxyStrategy is round_robin (default), random or least_used.
	ProxyStrategy string `yaml:"proxy_strategy"`
	// ProxyCooldown is how long a failing proxy is taken out of rotation.
	ProxyCooldown float64 `yaml:"proxy_cooldown"`
	// ProxyMaxFailures is how many consecutive failures trigger the cooldown.
	ProxyMaxFailures int `yaml:"proxy_max_failures"`
	// ProxyBudgetGB is a traffic cap for the pool; zero means unlimited.
	ProxyBudgetGB float64 `yaml:"proxy_budget_gb"`
	// UsingTorProxy forces every request through the Tor SOCKS port.
	UsingTorProxy bool `yaml:"using_tor_proxy"`
}

// EngineConfig is one entry of the engines: list. Keys that are not part of
// this struct land in Extra so engines can read their own options (base_url,
// api_key, ...) without the config package knowing about them.
type EngineConfig struct {
	Name          string   `yaml:"name"`
	Engine        string   `yaml:"engine"`
	Shortcut      string   `yaml:"shortcut"`
	Categories    []string `yaml:"categories"`
	Disabled      bool     `yaml:"disabled"`
	Enabled       *bool    `yaml:"enabled"`
	Weight        *float64 `yaml:"weight"`
	Timeout       *float64 `yaml:"timeout"`
	Paging        *bool    `yaml:"paging"`
	MaxPage       int      `yaml:"max_page"`
	Language      string   `yaml:"language"`
	SendAcceptHdr *bool    `yaml:"send_accept_language_header"`
	// Proxies overrides the global proxy for this engine ("all"/"https"/"http").
	Proxies map[string]string `yaml:"proxies"`

	Extra map[string]any `yaml:",inline"`
}

// IsEnabled reports whether the engine should take part in searches.
func (e EngineConfig) IsEnabled() bool {
	if e.Disabled {
		return false
	}
	if e.Enabled != nil {
		return *e.Enabled
	}
	return true
}

// ExtraStr reads a string option, returning def when absent.
func (e EngineConfig) ExtraStr(key, def string) string {
	if e.Extra == nil {
		return def
	}
	v, ok := e.Extra[key]
	if !ok {
		return def
	}
	switch t := v.(type) {
	case string:
		return t
	case int, int64, float64, bool:
		return fmt.Sprint(t)
	}
	return def
}

// ExtraInt reads an integer option.
func (e EngineConfig) ExtraInt(key string, def int) int {
	if e.Extra == nil {
		return def
	}
	switch t := e.Extra[key].(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case string:
		if n, err := strconv.Atoi(t); err == nil {
			return n
		}
	}
	return def
}

// ExtraBool reads a boolean option.
func (e EngineConfig) ExtraBool(key string, def bool) bool {
	if e.Extra == nil {
		return def
	}
	switch t := e.Extra[key].(type) {
	case bool:
		return t
	case string:
		if b, err := strconv.ParseBool(t); err == nil {
			return b
		}
	case int:
		return t != 0
	}
	return def
}

// ExtraList reads a list option.
func (e EngineConfig) ExtraList(key string) []string {
	if e.Extra == nil {
		return nil
	}
	switch t := e.Extra[key].(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, v := range t {
			out = append(out, fmt.Sprint(v))
		}
		return out
	}
	return nil
}

// ExtraMap reads a nested map option.
func (e EngineConfig) ExtraMap(key string) map[string]any {
	if e.Extra == nil {
		return nil
	}
	if m, ok := e.Extra[key].(map[string]any); ok {
		return m
	}
	return nil
}

// Default returns the built-in configuration, used when no settings file is
// present and as the base that a settings file overrides.
func Default() *Config {
	return &Config{
		General: General{InstanceName: "metasucherengine", EnableMetrics: true},
		Brand:   Brand{NewStyle: true},
		Search: Search{
			SafeSearch:       0,
			AutocompleteMin:  3,
			DefaultLang:      "auto",
			Formats:          []string{"html", "json", "csv", "rss"},
			MaxPage:          10,
			ResultsPerPage:   100,
			ResultsPerDomain: 2,
		},
		Server: Server{
			Port:            8888,
			BindAddress:     "127.0.0.1",
			Method:          "POST",
			Limiter:         false,
			LimiterBurst:    30,
			LimiterRate:     60,
			LimiterBotCheck: true,
		},
		Outgoing: Outgoing{
			RequestTimeout:    4.0,
			MaxRequestTimeout: 8.0,
			PoolConnections:   100,
			PoolMaxSize:       20,
			EnableHTTP2:       true,
			Impersonate:       "chrome",
		},
		Plugins: map[string]bool{
			"calculator":     true,
			"units":          true,
			"hash":           true,
			"self_info":      true,
			"tor_check":      false,
			"hostnames":      false,
			"oa_doi_rewrite": true,
			"time_zone":      false,
		},
		PluginTimeout: 1.5,
		MCP: MCP{
			MaxResults:       10,
			ReadPageMaxChars: 20000,
		},
		Traits: Traits{
			Enabled:  false,
			URL:      defaultTraitsURL,
			Interval: 86400,
		},
		CategoriesAsTabs: []string{
			"general", "images", "videos", "news", "map", "music",
			"it", "science", "files", "social media",
		},
	}
}

// Load reads settings.yml from path. A missing file is an error so that a
// typo never silently starts an unconfigured instance.
func Load(path string) (*Config, error) {
	cfg := Default()

	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read settings %q: %w", path, err)
	}

	// Decode over the defaults so that any key the file omits keeps its
	// built-in value.
	if err := yaml.Unmarshal(raw, cfg); err != nil {
		return nil, fmt.Errorf("parse settings %q: %w", path, err)
	}
	cfg.Path = path

	cfg.applyEnvironment()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// applyEnvironment lets a few settings be overridden by environment, which is
// what container deployments usually need.
func (c *Config) applyEnvironment() {
	if v := os.Getenv("METASUCHERENGINE_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			c.Server.Port = n
		}
	}
	if v := os.Getenv("METASUCHERENGINE_BIND_ADDRESS"); v != "" {
		c.Server.BindAddress = v
	}
	if v := os.Getenv("METASUCHERENGINE_BASE_URL"); v != "" {
		c.Server.BaseURL = v
	}
	if v := os.Getenv("METASUCHERENGINE_SECRET_KEY"); v != "" {
		c.Server.SecretKey = v
	}
	if v := os.Getenv("METASUCHERENGINE_DEBUG"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			c.General.Debug = b
		}
	}
}

// Validate normalises the configuration and rejects configurations that
// cannot serve a search.
func (c *Config) Validate() error {
	if c.Server.Port <= 0 || c.Server.Port > 65535 {
		return fmt.Errorf("server.port %d is out of range", c.Server.Port)
	}
	if c.Server.BindAddress == "" {
		c.Server.BindAddress = "127.0.0.1"
	}
	if c.Server.LimiterBurst <= 0 {
		c.Server.LimiterBurst = 30
	}
	if c.Server.LimiterRate <= 0 {
		c.Server.LimiterRate = 60
	}
	for _, cidr := range c.Server.TrustedProxies {
		if strings.TrimSpace(cidr) == "" {
			continue
		}
		if _, _, err := net.ParseCIDR(strings.TrimSpace(cidr)); err != nil {
			return fmt.Errorf("server.trusted_proxies: %q is not a CIDR: %w", cidr, err)
		}
	}
	if c.Search.MaxPage <= 0 {
		c.Search.MaxPage = 10
	}
	if c.Search.ResultsPerPage <= 0 {
		c.Search.ResultsPerPage = 100
	}
	if c.Search.ResultsPerDomain < 0 {
		c.Search.ResultsPerDomain = 2
	}
	switch {
	case c.MCP.MaxResults <= 0:
		c.MCP.MaxResults = 10
	case c.MCP.MaxResults > 50:
		c.MCP.MaxResults = 50
	}
	switch {
	case c.MCP.ReadPageMaxChars <= 0:
		c.MCP.ReadPageMaxChars = 20000
	case c.MCP.ReadPageMaxChars > 40000:
		c.MCP.ReadPageMaxChars = 40000
	}
	if c.Search.AutocompleteMin <= 0 {
		c.Search.AutocompleteMin = 3
	}
	c.Search.Autocomplete = strings.TrimSpace(c.Search.Autocomplete)
	if c.Outgoing.ProxyCooldown <= 0 {
		c.Outgoing.ProxyCooldown = 120
	}
	if c.Outgoing.ProxyMaxFailures <= 0 {
		c.Outgoing.ProxyMaxFailures = 3
	}
	if strings.TrimSpace(c.Outgoing.ProxyStrategy) == "" {
		c.Outgoing.ProxyStrategy = "round_robin"
	}
	if c.Traits.Interval <= 0 {
		c.Traits.Interval = 86400
	}
	if strings.TrimSpace(c.Traits.URL) == "" {
		c.Traits.URL = defaultTraitsURL
	}
	if c.PluginTimeout <= 0 {
		c.PluginTimeout = 1.5
	}
	if c.Plugins == nil {
		c.Plugins = map[string]bool{
			"calculator":     true,
			"units":          true,
			"hash":           true,
			"self_info":      true,
			"tor_check":      false,
			"hostnames":      false,
			"oa_doi_rewrite": true,
			"time_zone":      false,
		}
	}
	if c.Outgoing.RequestTimeout <= 0 {
		c.Outgoing.RequestTimeout = 4
	}
	if c.Outgoing.MaxRequestTimeout < c.Outgoing.RequestTimeout {
		c.Outgoing.MaxRequestTimeout = c.Outgoing.RequestTimeout
	}
	if len(c.Search.Formats) == 0 {
		c.Search.Formats = []string{"html", "json"}
	}

	seen := map[string]bool{}
	for i := range c.Engines {
		e := &c.Engines[i]
		e.Name = strings.TrimSpace(e.Name)
		if e.Name == "" {
			return fmt.Errorf("engine #%d has no name", i)
		}
		if seen[strings.ToLower(e.Name)] {
			return fmt.Errorf("duplicate engine name %q", e.Name)
		}
		seen[strings.ToLower(e.Name)] = true
		if e.Engine == "" {
			e.Engine = strings.ToLower(strings.ReplaceAll(e.Name, " ", "_"))
		}
		for j := range e.Categories {
			e.Categories[j] = normCategory(e.Categories[j])
		}
		if len(e.Categories) == 0 {
			e.Categories = []string{"general"}
		}
	}
	return nil
}

func normCategory(c string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(c), "_", " "))
}

// EnabledEngines returns the engine configs that are switched on.
func (c *Config) EnabledEngines() []EngineConfig {
	out := make([]EngineConfig, 0, len(c.Engines))
	for _, e := range c.Engines {
		if e.IsEnabled() {
			out = append(out, e)
		}
	}
	return out
}

// EngineByName finds a configured engine by display name, case insensitively.
func (c *Config) EngineByName(name string) (EngineConfig, bool) {
	for _, e := range c.Engines {
		if strings.EqualFold(e.Name, name) {
			return e, true
		}
	}
	return EngineConfig{}, false
}

// EngineByShortcut finds an enabled engine by shortcut.
func (c *Config) EngineByShortcut(sc string) (EngineConfig, bool) {
	for _, e := range c.Engines {
		if strings.EqualFold(e.Shortcut, sc) && e.IsEnabled() {
			return e, true
		}
	}
	return EngineConfig{}, false
}

// HasCategory reports whether at least one enabled engine serves category.
func (c *Config) HasCategory(cat string) bool {
	cat = normCategory(cat)
	for _, e := range c.Engines {
		if !e.IsEnabled() {
			continue
		}
		for _, ec := range e.Categories {
			if normCategory(ec) == cat {
				return true
			}
		}
	}
	return false
}

// Categories returns the tabs to render, filtered to categories that have at
// least one enabled engine.
func (c *Config) Categories() []string {
	out := make([]string, 0, len(c.CategoriesAsTabs))
	for _, cat := range c.CategoriesAsTabs {
		if c.HasCategory(cat) {
			out = append(out, normCategory(cat))
		}
	}
	return out
}

// BaseURL is the externally visible URL prefix, without a trailing slash.
func (c *Config) BaseURL() string {
	if c.Server.BaseURL == "" || c.Server.BaseURL == "false" {
		return ""
	}
	return strings.TrimSuffix(c.Server.BaseURL, "/")
}

// ProxyURLs collects the configured proxies in priority order, expanding
// "env:NAME" references and reading the optional list file.
func (c *Config) ProxyURLs() []string {
	seen := map[string]bool{}
	out := make([]string, 0, 8)

	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" || seen[raw] {
			return
		}
		seen[raw] = true
		out = append(out, raw)
	}

	if c.Outgoing.UsingTorProxy {
		add("socks5h://127.0.0.1:9050")
	}
	for _, key := range []string{"all", "https", "http"} {
		add(c.Outgoing.Proxies[key])
	}

	if file := strings.TrimSpace(c.Outgoing.ProxyFile); file != "" {
		path := file
		if !filepath.IsAbs(path) {
			path = filepath.Join(filepath.Dir(c.Path), path)
		}
		if data, err := os.ReadFile(path); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				add(line)
			}
		}
	}
	return out
}

// EngineProxyURL returns the proxy configured for one engine, if any.
func (c *Config) EngineProxyURL(name string) string {
	for _, e := range c.Engines {
		if !strings.EqualFold(e.Name, name) {
			continue
		}
		for _, key := range []string{"all", "https", "http"} {
			if raw := strings.TrimSpace(e.Proxies[key]); raw != "" {
				return raw
			}
		}
	}
	return ""
}

// SupportsFormat reports whether the instance may emit format.
func (c *Config) SupportsFormat(format string) bool {
	for _, f := range c.Search.Formats {
		if strings.EqualFold(f, format) {
			return true
		}
	}
	return false
}

// DefaultSecretKey is the shipped placeholder. It is treated as "unset" so a
// deployment cannot accidentally sign cookies with a public value.
const DefaultSecretKey = "change-me-in-production"

// ResolveSecretKey returns the key used to sign the preferences cookie.
//
// A configured secret wins. Otherwise a stable value is derived from the host
// name and the settings path, so a restart does not log every visitor out,
// while a copy of the settings on another host gets a different key.
// Deployments that care should set server.secret_key (or METASUCHERENGINE_SECRET_KEY).
func (c *Config) ResolveSecretKey() string {
	if key := strings.TrimSpace(c.Server.SecretKey); key != "" && key != DefaultSecretKey {
		return key
	}
	if v := strings.TrimSpace(os.Getenv("METASUCHERENGINE_SECRET_KEY")); v != "" {
		return v
	}
	host, _ := os.Hostname()
	sum := sha256.Sum256([]byte("metasucherengine|" + host + "|" + c.Path))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// SecretKeyConfigured reports whether the deployment set its own secret, so
// the start-up log can warn when it did not.
func (c *Config) SecretKeyConfigured() bool {
	key := strings.TrimSpace(c.Server.SecretKey)
	if key != "" && key != DefaultSecretKey {
		return true
	}
	return strings.TrimSpace(os.Getenv("METASUCHERENGINE_SECRET_KEY")) != ""
}
