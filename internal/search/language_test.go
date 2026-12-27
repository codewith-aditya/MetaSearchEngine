package search

import (
	"net/http"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/netx"
)

// The search language reaches an engine in two ways: a real parameter for the
// engines that have one (handled inside each adapter) and an Accept-Language
// header for everybody else. These tests cover the header, because it is the one
// path that must hold for all 170-odd adapters.

func TestAcceptLanguage(t *testing.T) {
	tests := []struct {
		language string
		want     string
	}{
		{"", ""},     // no choice: let netx keep its default
		{"auto", ""}, // same, spelled out
		{"all", ""},  // "any language" is not a language
		{"en", "en-US,en;q=0.9"},
		{"de", "de,en;q=0.6"},
		{"de_AT", "de-at,de;q=0.9,en;q=0.6"},
		{"pt-BR", "pt-br,pt;q=0.9,en;q=0.6"},
		{"zh-Hant", "zh-hant,zh;q=0.9,en;q=0.6"},
		{"  FR  ", "fr,en;q=0.6"},
	}
	for _, tt := range tests {
		if got := acceptLanguage(tt.language); got != tt.want {
			t.Errorf("acceptLanguage(%q) = %q, want %q", tt.language, got, tt.want)
		}
	}
}

func newRequest() *netx.Request {
	return netx.NewRequest(http.MethodGet, "https://example.test/search")
}

func TestApplyLanguage(t *testing.T) {
	req := newRequest()
	applyLanguage(req, "de", config.EngineConfig{})
	if got := req.Header.Get("Accept-Language"); got != "de,en;q=0.6" {
		t.Errorf("Accept-Language = %q, want the German value", got)
	}

	// An engine that chose its own value keeps it: 360 search and Baidu build
	// the header from their own tables.
	own := newRequest()
	own.Header.Set("Accept-Language", "ja-JP")
	applyLanguage(own, "de", config.EngineConfig{})
	if got := own.Header.Get("Accept-Language"); got != "ja-JP" {
		t.Errorf("Accept-Language = %q, want the engine's own value", got)
	}

	// settings.yml can opt one engine out.
	off := false
	optedOut := newRequest()
	applyLanguage(optedOut, "de", config.EngineConfig{SendAcceptHdr: &off})
	if got := optedOut.Header.Get("Accept-Language"); got != "" {
		t.Errorf("Accept-Language = %q, want none for an opted-out engine", got)
	}

	// auto must not overwrite the client default with an invented language.
	auto := newRequest()
	applyLanguage(auto, "auto", config.EngineConfig{})
	if got := auto.Header.Get("Accept-Language"); got != "" {
		t.Errorf("Accept-Language = %q, want it untouched for auto", got)
	}

	if req := newRequest(); true {
		applyLanguage(req, "", config.EngineConfig{})
		if got := req.Header.Get("Accept-Language"); got != "" {
			t.Errorf("Accept-Language = %q, want it untouched for an empty language", got)
		}
	}
}

// TestEngineSettings pins the helper that finds an engine's settings entry: a
// real adapter embeds *engine.Base and answers, a bare test double does not.
func TestEngineSettingsFallsBackToZeroValue(t *testing.T) {
	ec := config.EngineConfig{Name: "fake"}
	eng := &fakeEngine{Base: engine.NewBase(ec, engine.Info{})}
	if got := engineSettings(eng); got.Name != "fake" {
		t.Errorf("engineSettings = %+v, want the engine's own entry", got)
	}
}
