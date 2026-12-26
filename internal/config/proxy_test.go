package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProxyURLsPriorityAndDedup(t *testing.T) {
	clearEnv(t)

	cfg := Default()
	cfg.Outgoing.UsingTorProxy = true
	cfg.Outgoing.Proxies = map[string]string{
		"all":   "http://all.test:3128",
		"https": "http://all.test:3128", // duplicate of "all"
		"http":  "http://plain.test:3128",
	}

	got := cfg.ProxyURLs()
	want := []string{"socks5h://127.0.0.1:9050", "http://all.test:3128", "http://plain.test:3128"}
	if len(got) != len(want) {
		t.Fatalf("ProxyURLs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ProxyURLs[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestProxyURLsExpandsEnvironment(t *testing.T) {
	clearEnv(t)
	t.Setenv("METASUCHERENGINE_PROXY", "http://env-only.test:1080")

	cfg := Default()
	cfg.Outgoing.Proxies = map[string]string{"all": "env:METASUCHERENGINE_PROXY"}

	got := cfg.ProxyURLs()
	if len(got) != 1 || got[0] != "env:METASUCHERENGINE_PROXY" {
		// The literal "env:NAME" is returned; the netx pool expands it. This
		// keeps the settings layer free of credential handling.
		t.Fatalf("ProxyURLs = %v", got)
	}
}

func TestProxyURLsReadsListFile(t *testing.T) {
	clearEnv(t)

	dir := t.TempDir()
	path := filepath.Join(dir, "proxies.txt")
	body := "# pool\nhttp://u:p@a.test:3128\n\nsocks5h://u:p@b.test:1080\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write list: %v", err)
	}

	cfg := Default()
	cfg.Path = filepath.Join(dir, "settings.yml")
	cfg.Outgoing.ProxyFile = "proxies.txt"

	got := cfg.ProxyURLs()
	if len(got) != 2 {
		t.Fatalf("ProxyURLs = %v, want the two list entries", got)
	}
	if got[0] != "http://u:p@a.test:3128" || got[1] != "socks5h://u:p@b.test:1080" {
		t.Fatalf("ProxyURLs = %v", got)
	}
}

func TestProxyURLsMissingFileIsIgnored(t *testing.T) {
	clearEnv(t)
	cfg := Default()
	cfg.Outgoing.ProxyFile = "does-not-exist.txt"
	if got := cfg.ProxyURLs(); len(got) != 0 {
		t.Fatalf("ProxyURLs = %v, want empty", got)
	}
}

func TestEngineProxyURL(t *testing.T) {
	cfg := Default()
	cfg.Engines = []EngineConfig{
		{Name: "google", Engine: "google", Proxies: map[string]string{"https": "socks5h://u:p@tor:9050"}},
		{Name: "bing", Engine: "bing"},
	}

	if got := cfg.EngineProxyURL("google"); got != "socks5h://u:p@tor:9050" {
		t.Fatalf("google proxy = %q", got)
	}
	if got := cfg.EngineProxyURL("GOOGLE"); got == "" {
		t.Fatal("engine lookup must be case insensitive")
	}
	if got := cfg.EngineProxyURL("bing"); got != "" {
		t.Fatalf("bing proxy = %q, want none", got)
	}
	if got := cfg.EngineProxyURL("nope"); got != "" {
		t.Fatalf("unknown engine proxy = %q", got)
	}
}

func TestProxyDefaults(t *testing.T) {
	clearEnv(t)
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if cfg.Outgoing.ProxyStrategy != "round_robin" {
		t.Fatalf("strategy = %q", cfg.Outgoing.ProxyStrategy)
	}
	if cfg.Outgoing.ProxyCooldown != 120 {
		t.Fatalf("cooldown = %v", cfg.Outgoing.ProxyCooldown)
	}
	if cfg.Outgoing.ProxyMaxFailures != 3 {
		t.Fatalf("max failures = %d", cfg.Outgoing.ProxyMaxFailures)
	}
}
