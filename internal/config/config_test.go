package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeSettings writes a settings.yml in a temporary directory and returns its
// path. Tests never touch the repository's own settings file.
func writeSettings(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.yml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write settings: %v", err)
	}
	return path
}

// clearEnv removes every METASUCHERENGINE_* override so that the expectations below do
// not depend on the environment the tests run in.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"METASUCHERENGINE_PORT", "METASUCHERENGINE_BIND_ADDRESS", "METASUCHERENGINE_BASE_URL",
		"METASUCHERENGINE_SECRET_KEY", "METASUCHERENGINE_DEBUG",
	} {
		t.Setenv(key, "")
	}
}

func TestLoadAppliesDefaultsForMissingKeys(t *testing.T) {
	clearEnv(t)
	path := writeSettings(t, `
general:
  instance_name: "test instance"
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Path != path {
		t.Errorf("Path = %q, want %q", cfg.Path, path)
	}
	if cfg.General.InstanceName != "test instance" {
		t.Errorf("InstanceName = %q, want the configured value", cfg.General.InstanceName)
	}
	if cfg.Server.Port != 8888 {
		t.Errorf("Server.Port = %d, want the default 8888", cfg.Server.Port)
	}
	if cfg.Server.BindAddress != "127.0.0.1" {
		t.Errorf("BindAddress = %q, want 127.0.0.1", cfg.Server.BindAddress)
	}
	if cfg.Server.Method != "POST" {
		t.Errorf("Method = %q, want POST", cfg.Server.Method)
	}
	if cfg.Search.MaxPage != 10 {
		t.Errorf("Search.MaxPage = %d, want 10", cfg.Search.MaxPage)
	}
	if cfg.Search.ResultsPerPage != 100 {
		t.Errorf("Search.ResultsPerPage = %d, want the default 100", cfg.Search.ResultsPerPage)
	}
	if cfg.Search.ResultsPerDomain != 2 {
		t.Errorf("Search.ResultsPerDomain = %d, want the default 2", cfg.Search.ResultsPerDomain)
	}
	if cfg.Search.DefaultLang != "auto" {
		t.Errorf("DefaultLang = %q, want auto", cfg.Search.DefaultLang)
	}
	if cfg.Outgoing.RequestTimeout != 4 {
		t.Errorf("RequestTimeout = %v, want 4", cfg.Outgoing.RequestTimeout)
	}
	if cfg.Outgoing.MaxRequestTimeout != 8 {
		t.Errorf("MaxRequestTimeout = %v, want 8", cfg.Outgoing.MaxRequestTimeout)
	}
	if got := strings.Join(cfg.Search.Formats, ","); got != "html,json,csv,rss" {
		t.Errorf("Formats = %q, want the default html,json,csv,rss", got)
	}
}

func TestLoadMergesFileOverDefaults(t *testing.T) {
	clearEnv(t)
	path := writeSettings(t, `
search:
  max_page: 3
  safe_search: 2
server:
  port: 8081
outgoing:
  request_timeout: 2.5
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Search.MaxPage != 3 {
		t.Errorf("MaxPage = %d, want 3", cfg.Search.MaxPage)
	}
	if cfg.Search.SafeSearch != 2 {
		t.Errorf("SafeSearch = %d, want 2", cfg.Search.SafeSearch)
	}
	if cfg.Server.Port != 8081 {
		t.Errorf("Port = %d, want 8081", cfg.Server.Port)
	}
	if cfg.Outgoing.RequestTimeout != 2.5 {
		t.Errorf("RequestTimeout = %v, want 2.5", cfg.Outgoing.RequestTimeout)
	}
	// Keys the file omits keep their defaults.
	if cfg.Search.DefaultLang != "auto" {
		t.Errorf("DefaultLang = %q, want the default auto", cfg.Search.DefaultLang)
	}
	if cfg.Server.BindAddress != "127.0.0.1" {
		t.Errorf("BindAddress = %q, want the default", cfg.Server.BindAddress)
	}
}

func TestLoadRejectsDuplicateEngineNames(t *testing.T) {
	clearEnv(t)
	path := writeSettings(t, `
engines:
  - name: "Google"
    engine: google
  - name: "google"
    engine: google
`)

	_, err := Load(path)
	if err == nil {
		t.Fatal("Load accepted two engines with the same name")
	}
	if !strings.Contains(err.Error(), "duplicate engine name") {
		t.Fatalf("error = %v, want it to mention the duplicate engine name", err)
	}
}

func TestLoadRejectsInvalidPort(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "zero", body: "server:\n  port: 0\n"},
		{name: "negative", body: "server:\n  port: -1\n"},
		{name: "too large", body: "server:\n  port: 70000\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)
			path := writeSettings(t, tt.body)
			_, err := Load(path)
			if err == nil {
				t.Fatal("Load accepted an out-of-range port")
			}
			if !strings.Contains(err.Error(), "out of range") {
				t.Fatalf("error = %v, want it to mention the port range", err)
			}
		})
	}
}

func TestLoadUnknownEngineTypeIsNotAnError(t *testing.T) {
	// A settings file may list engines this binary does not implement; it is
	// skipped with a warning when the searcher is built (see the search
	// package tests), never a load error.
	clearEnv(t)
	path := writeSettings(t, `
engines:
  - name: "Mystery"
    engine: no_such_engine_type
    categories: [general]
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load rejected an unknown engine type: %v", err)
	}
	enabled := cfg.EnabledEngines()
	if len(enabled) != 1 {
		t.Fatalf("EnabledEngines() = %d entries, want 1", len(enabled))
	}
	if enabled[0].Engine != "no_such_engine_type" {
		t.Errorf("Engine = %q, want no_such_engine_type", enabled[0].Engine)
	}
}

func TestLoadMissingFile(t *testing.T) {
	clearEnv(t)
	_, err := Load(filepath.Join(t.TempDir(), "absent.yml"))
	if err == nil {
		t.Fatal("Load accepted a missing settings file")
	}
	if !strings.Contains(err.Error(), "read settings") {
		t.Fatalf("error = %v, want it to mention the read failure", err)
	}
}

func TestLoadInvalidYAML(t *testing.T) {
	clearEnv(t)
	path := writeSettings(t, "engines: [\n")
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load accepted malformed YAML")
	}
	if !strings.Contains(err.Error(), "parse settings") {
		t.Fatalf("error = %v, want it to mention the parse failure", err)
	}
}

func TestEnvironmentOverrides(t *testing.T) {
	clearEnv(t)
	path := writeSettings(t, `
general:
  debug: false
server:
  port: 8081
  bind_address: "127.0.0.1"
`)

	t.Setenv("METASUCHERENGINE_PORT", "9090")
	t.Setenv("METASUCHERENGINE_BIND_ADDRESS", "0.0.0.0")
	t.Setenv("METASUCHERENGINE_BASE_URL", "https://search.example.com/")
	t.Setenv("METASUCHERENGINE_SECRET_KEY", "from-environment")
	t.Setenv("METASUCHERENGINE_DEBUG", "true")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Server.Port != 9090 {
		t.Errorf("Port = %d, want the METASUCHERENGINE_PORT override 9090", cfg.Server.Port)
	}
	if cfg.Server.BindAddress != "0.0.0.0" {
		t.Errorf("BindAddress = %q, want 0.0.0.0", cfg.Server.BindAddress)
	}
	if cfg.Server.BaseURL != "https://search.example.com/" {
		t.Errorf("BaseURL = %q, want the environment value", cfg.Server.BaseURL)
	}
	if cfg.Server.SecretKey != "from-environment" {
		t.Errorf("SecretKey = %q, want the environment value", cfg.Server.SecretKey)
	}
	if !cfg.General.Debug {
		t.Error("Debug = false, want the METASUCHERENGINE_DEBUG override")
	}
	// BaseURL() trims the trailing slash.
	if got := cfg.BaseURL(); got != "https://search.example.com" {
		t.Errorf("BaseURL() = %q, want the trailing slash trimmed", got)
	}

	// An unparsable METASUCHERENGINE_PORT is ignored instead of aborting the start-up.
	t.Setenv("METASUCHERENGINE_PORT", "not-a-number")
	cfg, err = Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Server.Port != 8081 {
		t.Errorf("Port = %d, want the file value 8081 when METASUCHERENGINE_PORT is invalid", cfg.Server.Port)
	}
}

func TestCategoriesOnlyListsCategoriesWithAnEnabledEngine(t *testing.T) {
	clearEnv(t)
	path := writeSettings(t, `
categories_as_tabs: [general, images, news, music]
search:
  formats: [html, json]
engines:
  - name: "web"
    engine: web
    categories: [general]
  - name: "pictures"
    engine: pictures
    categories: [images]
    disabled: true
  - name: "photos"
    engine: photos
    categories: [images]
    enabled: false
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := strings.Join(cfg.Categories(), ","); got != "general" {
		t.Fatalf("Categories() = %q, want only general (images is disabled, news and music are empty)", got)
	}
	if !cfg.HasCategory("general") {
		t.Error("HasCategory(general) = false")
	}
	if cfg.HasCategory("images") {
		t.Error("HasCategory(images) = true although every images engine is disabled")
	}
	if cfg.HasCategory("news") {
		t.Error("HasCategory(news) = true although no engine serves it")
	}
	if got := len(cfg.EnabledEngines()); got != 1 {
		t.Errorf("EnabledEngines() = %d, want 1", got)
	}
}

func TestEngineExtraAccessors(t *testing.T) {
	clearEnv(t)
	path := writeSettings(t, `
engines:
  - name: "extra"
    engine: extra
    categories: [general]
    base_url: "https://api.example.com/v1"
    limit: 20
    verify: false
    retries: "3"
    flag: "true"
    switch: 1
    name_like: "yes"
    tags: [alpha, beta]
    nested:
      key: value
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	ec, ok := cfg.EngineByName("extra")
	if !ok {
		t.Fatal("EngineByName(extra) did not find the engine")
	}

	if got := ec.ExtraStr("base_url", "default"); got != "https://api.example.com/v1" {
		t.Errorf("ExtraStr(base_url) = %q", got)
	}
	if got := ec.ExtraStr("missing", "default"); got != "default" {
		t.Errorf("ExtraStr(missing) = %q, want the default", got)
	}
	if got := ec.ExtraStr("limit", ""); got != "20" {
		t.Errorf("ExtraStr(limit) = %q, want \"20\" (numbers stringify)", got)
	}

	if got := ec.ExtraInt("limit", 0); got != 20 {
		t.Errorf("ExtraInt(limit) = %d, want 20", got)
	}
	if got := ec.ExtraInt("retries", 0); got != 3 {
		t.Errorf("ExtraInt(retries) = %d, want 3 (from the string \"3\")", got)
	}
	if got := ec.ExtraInt("missing", 7); got != 7 {
		t.Errorf("ExtraInt(missing) = %d, want the default 7", got)
	}

	if ec.ExtraBool("verify", true) {
		t.Error("ExtraBool(verify) = true, want false")
	}
	if !ec.ExtraBool("flag", false) {
		t.Error("ExtraBool(flag) = false, want true (from the string \"true\")")
	}
	if !ec.ExtraBool("switch", false) {
		t.Error("ExtraBool(switch) = false, want true (non-zero int)")
	}
	if !ec.ExtraBool("name_like", true) {
		t.Error("ExtraBool(name_like) = false, want the default true (\"yes\" is not a bool)")
	}
	if !ec.ExtraBool("missing", true) {
		t.Error("ExtraBool(missing) = false, want the default true")
	}

	if got := strings.Join(ec.ExtraList("tags"), ","); got != "alpha,beta" {
		t.Errorf("ExtraList(tags) = %q, want alpha,beta", got)
	}
	if got := ec.ExtraList("missing"); got != nil {
		t.Errorf("ExtraList(missing) = %v, want nil", got)
	}
	nested := ec.ExtraMap("nested")
	if nested == nil || nested["key"] != "value" {
		t.Errorf("ExtraMap(nested) = %v, want key=value", nested)
	}
	if ec.ExtraMap("missing") != nil {
		t.Error("ExtraMap(missing) != nil")
	}

	// A zero EngineConfig never panics on the accessors.
	var empty EngineConfig
	if got := empty.ExtraStr("x", "d"); got != "d" {
		t.Errorf("empty ExtraStr = %q", got)
	}
	if got := empty.ExtraInt("x", 5); got != 5 {
		t.Errorf("empty ExtraInt = %d", got)
	}
	if got := empty.ExtraBool("x", true); !got {
		t.Error("empty ExtraBool = false")
	}
	if got := empty.ExtraList("x"); got != nil {
		t.Errorf("empty ExtraList = %v", got)
	}
	if got := empty.ExtraMap("x"); got != nil {
		t.Errorf("empty ExtraMap = %v", got)
	}
}

func TestValidateNormalises(t *testing.T) {
	cfg := Default()
	cfg.Search.MaxPage = 0
	cfg.Search.ResultsPerPage = 0
	cfg.Search.Formats = nil
	cfg.Outgoing.RequestTimeout = 3
	cfg.Outgoing.MaxRequestTimeout = 1 // lower than the request timeout
	cfg.Server.BindAddress = ""
	cfg.Engines = []EngineConfig{
		{Name: "  My Engine  "},
		{Name: "social", Engine: "social_thing", Categories: []string{"social_media"}},
	}

	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if cfg.Search.MaxPage != 10 {
		t.Errorf("MaxPage = %d, want the default 10", cfg.Search.MaxPage)
	}
	if cfg.Search.ResultsPerPage != 100 {
		t.Errorf("ResultsPerPage = %d, want the default 100", cfg.Search.ResultsPerPage)
	}
	if cfg.Search.ResultsPerDomain != 2 {
		t.Errorf("ResultsPerDomain = %d, want the default 2", cfg.Search.ResultsPerDomain)
	}
	if got := strings.Join(cfg.Search.Formats, ","); got != "html,json" {
		t.Errorf("Formats = %q, want the fallback html,json", got)
	}
	if cfg.Outgoing.MaxRequestTimeout != 3 {
		t.Errorf("MaxRequestTimeout = %v, want it raised to the request timeout 3", cfg.Outgoing.MaxRequestTimeout)
	}
	if cfg.Server.BindAddress != "127.0.0.1" {
		t.Errorf("BindAddress = %q, want the default", cfg.Server.BindAddress)
	}

	first := cfg.Engines[0]
	if first.Name != "My Engine" {
		t.Errorf("engine name = %q, want it trimmed", first.Name)
	}
	if first.Engine != "my_engine" {
		t.Errorf("engine type = %q, want my_engine derived from the name", first.Engine)
	}
	if got := strings.Join(first.Categories, ","); got != "general" {
		t.Errorf("categories = %q, want the general default", got)
	}
	if got := strings.Join(cfg.Engines[1].Categories, ","); got != "social media" {
		t.Errorf("categories = %q, want social media normalised", got)
	}
}

func TestValidateRejectsNamelessEngine(t *testing.T) {
	cfg := Default()
	cfg.Engines = []EngineConfig{{Engine: "google"}}
	err := cfg.Validate()
	if err == nil {
		t.Fatal("Validate accepted an engine without a name")
	}
	if !strings.Contains(err.Error(), "has no name") {
		t.Fatalf("error = %v, want it to mention the missing name", err)
	}
}

func TestEngineEnablementAndLookups(t *testing.T) {
	enabled := true
	disabled := false
	cfg := Default()
	cfg.Engines = []EngineConfig{
		{Name: "Alpha", Engine: "alpha", Shortcut: "al", Categories: []string{"general"}},
		{Name: "Beta", Engine: "beta", Shortcut: "be", Categories: []string{"general"}, Disabled: true},
		{Name: "Gamma", Engine: "gamma", Shortcut: "ga", Categories: []string{"general"}, Enabled: &disabled},
		{Name: "Delta", Engine: "delta", Shortcut: "de", Categories: []string{"general"}, Disabled: true, Enabled: &enabled},
	}

	if !cfg.Engines[0].IsEnabled() {
		t.Error("an entry with no disabled/enabled key must be enabled")
	}
	if cfg.Engines[1].IsEnabled() {
		t.Error("disabled: true must disable the engine")
	}
	if cfg.Engines[2].IsEnabled() {
		t.Error("enabled: false must disable the engine")
	}
	if cfg.Engines[3].IsEnabled() {
		t.Error("disabled: true must win over enabled: true")
	}
	if got := len(cfg.EnabledEngines()); got != 1 {
		t.Errorf("EnabledEngines() = %d, want 1", got)
	}

	if ec, ok := cfg.EngineByName("ALPHA"); !ok || ec.Engine != "alpha" {
		t.Errorf("EngineByName(ALPHA) = (%v, %v), want the alpha entry", ec, ok)
	}
	if _, ok := cfg.EngineByName("nope"); ok {
		t.Error("EngineByName(nope) resolved")
	}
	if ec, ok := cfg.EngineByShortcut("AL"); !ok || ec.Name != "Alpha" {
		t.Errorf("EngineByShortcut(AL) = (%v, %v), want Alpha", ec, ok)
	}
	if _, ok := cfg.EngineByShortcut("be"); ok {
		t.Error("EngineByShortcut(be) resolved a disabled engine")
	}
}

func TestSupportsFormat(t *testing.T) {
	cfg := Default()
	for _, format := range []string{"html", "JSON", "csv", "rss"} {
		if !cfg.SupportsFormat(format) {
			t.Errorf("SupportsFormat(%q) = false", format)
		}
	}
	if cfg.SupportsFormat("xml") {
		t.Error("SupportsFormat(xml) = true, want false")
	}

	cfg.Search.Formats = []string{"json"}
	if cfg.SupportsFormat("html") {
		t.Error("SupportsFormat(html) = true after restricting formats to json")
	}
}

func TestBaseURL(t *testing.T) {
	cfg := Default()
	if got := cfg.BaseURL(); got != "" {
		t.Errorf("BaseURL() = %q, want empty", got)
	}
	cfg.Server.BaseURL = "false"
	if got := cfg.BaseURL(); got != "" {
		t.Errorf("BaseURL() = %q, want empty for the \"false\" sentinel", got)
	}
	cfg.Server.BaseURL = "https://search.example.com/"
	if got := cfg.BaseURL(); got != "https://search.example.com" {
		t.Errorf("BaseURL() = %q, want the trailing slash trimmed", got)
	}
}

func TestResolveSecretKey(t *testing.T) {
	clearEnv(t)
	cfg := Default()
	cfg.Server.SecretKey = "explicit"
	if got := cfg.ResolveSecretKey(); got != "explicit" {
		t.Errorf("ResolveSecretKey() = %q, want the configured key", got)
	}

	cfg.Server.SecretKey = ""
	t.Setenv("METASUCHERENGINE_SECRET_KEY", "from-env")
	if got := cfg.ResolveSecretKey(); got != "from-env" {
		t.Errorf("ResolveSecretKey() = %q, want the environment key", got)
	}

	t.Setenv("METASUCHERENGINE_SECRET_KEY", "")

	// The shipped placeholder must never be used as a signing key.
	cfg.Server.SecretKey = DefaultSecretKey
	if got := cfg.ResolveSecretKey(); got == DefaultSecretKey {
		t.Error("the placeholder secret must not sign cookies")
	}

	// Derived keys are stable across calls and across restarts, so a signed
	// preferences cookie survives a restart.
	first := cfg.ResolveSecretKey()
	if second := cfg.ResolveSecretKey(); first != second {
		t.Errorf("derived secret is not stable: %q != %q", first, second)
	}
	if len(first) < 32 {
		t.Errorf("derived secret is too short: %q", first)
	}

	// A different settings path is a different instance and gets another key.
	other := Default()
	other.Path = "/etc/metasucherengine/other.yml"
	if other.ResolveSecretKey() == first {
		t.Error("different settings paths must derive different secrets")
	}
}

func TestSecretKeyConfigured(t *testing.T) {
	clearEnv(t)

	cfg := Default()
	cfg.Server.SecretKey = ""
	if cfg.SecretKeyConfigured() {
		t.Error("an empty secret must report unconfigured")
	}

	cfg.Server.SecretKey = DefaultSecretKey
	if cfg.SecretKeyConfigured() {
		t.Error("the placeholder must report unconfigured")
	}

	cfg.Server.SecretKey = "a-real-secret"
	if !cfg.SecretKeyConfigured() {
		t.Error("a real secret must report configured")
	}

	cfg.Server.SecretKey = ""
	t.Setenv("METASUCHERENGINE_SECRET_KEY", "env-secret")
	if !cfg.SecretKeyConfigured() {
		t.Error("an environment secret must report configured")
	}
}
