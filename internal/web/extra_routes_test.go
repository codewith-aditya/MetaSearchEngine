package web

// Tests for the routes in extra_routes.go.
//
// They do not go through Server.Handler(): those five mux lines are not in
// server.go yet, so extraRoutesMux registers exactly the patterns the router
// owner has to add. Once the lines are in, both paths agree.

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
	"metasucherengine/internal/prefs"
	"metasucherengine/internal/search"
)

// extraRoutesSecret is the cookie secret of the test server, so a preferences
// cookie can be minted without guessing the key.
const extraRoutesSecret = "extra-routes-test-secret"

// newExtraRoutesServer builds the Server the five handlers are methods of. It
// mirrors newPrefsHandler from preferences_test.go but returns the *Server, and
// it needs no engine endpoint: none of these routes searches.
func newExtraRoutesServer(t *testing.T) *Server {
	t.Helper()

	cfg := config.Default()
	cfg.Server.SecretKey = extraRoutesSecret
	cfg.Engines = []config.EngineConfig{{
		Name:       "fake",
		Engine:     webFakeEngineKey,
		Shortcut:   "fk",
		Categories: []string{models.CategoryGeneral},
	}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate config: %v", err)
	}

	searcher, err := search.New(cfg, nil)
	if err != nil {
		t.Fatalf("new searcher: %v", err)
	}
	srv, err := New(cfg, searcher, nil)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(srv.Close)
	return srv
}

// extraRoutesMux is the wiring server.go needs, verbatim.
func extraRoutesMux(srv *Server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /manifest.json", srv.handleManifest)
	mux.HandleFunc("GET /logo/{size}", srv.handleLogo)
	mux.HandleFunc("GET /rss.xsl", srv.handleRSSXSL)
	mux.HandleFunc("GET /client.css", srv.handleClientCSS)
	mux.HandleFunc("GET /info/{page}", srv.handleInfo)
	return mux
}

// extraRoute performs one request against the test mux.
func extraRoute(t *testing.T, h http.Handler, method, target string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// extraRouteCookie signs preferences the way the server does.
func extraRouteCookie(t *testing.T, p prefs.Preferences) string {
	t.Helper()
	value, err := p.Encode(extraRoutesSecret)
	if err != nil {
		t.Fatalf("encode preferences: %v", err)
	}
	return prefs.CookieName + "=" + value
}

func TestExtraManifestJSON(t *testing.T) {
	srv := newExtraRoutesServer(t)
	h := extraRoutesMux(srv)

	rec := extraRoute(t, h, http.MethodGet, "/manifest.json", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/manifest+json") {
		t.Errorf("Content-Type = %q, want application/manifest+json", ct)
	}

	var doc struct {
		Name            string `json:"name"`
		ShortName       string `json:"short_name"`
		StartURL        string `json:"start_url"`
		Display         string `json:"display"`
		BackgroundColor string `json:"background_color"`
		ThemeColor      string `json:"theme_color"`
		Icons           []struct {
			Src   string `json:"src"`
			Sizes string `json:"sizes"`
			Type  string `json:"type"`
		} `json:"icons"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("manifest is not valid JSON: %v\nbody: %s", err, rec.Body.String())
	}

	if doc.Name != "metasucherengine" {
		t.Errorf("name = %q, want the instance name metasucherengine", doc.Name)
	}
	if doc.ShortName != "metasucherengine" {
		t.Errorf("short_name = %q, want metasucherengine", doc.ShortName)
	}
	if doc.StartURL != "/" {
		t.Errorf("start_url = %q, want /", doc.StartURL)
	}
	if doc.Display != "standalone" {
		t.Errorf("display = %q, want standalone", doc.Display)
	}
	if doc.BackgroundColor != "#0f1115" {
		t.Errorf("background_color = %q, want #0f1115", doc.BackgroundColor)
	}
	if doc.ThemeColor != "#2563eb" {
		t.Errorf("theme_color = %q, want #2563eb", doc.ThemeColor)
	}
	if len(doc.Icons) != 1 {
		t.Fatalf("icons = %+v, want exactly the one SVG icon", doc.Icons)
	}
	if icon := doc.Icons[0]; icon.Src != "/logo/192" || icon.Sizes != "192x192" || icon.Type != "image/svg+xml" {
		t.Errorf("icon = %+v, want {/logo/192 192x192 image/svg+xml}", doc.Icons[0])
	}

	// The route is declared GET-only: a manifest is never submitted.
	if post := extraRoute(t, h, http.MethodPost, "/manifest.json", nil); post.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST status = %d, want 405", post.Code)
	}
}

func TestExtraManifestShortName(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "single word", in: "metasucherengine", want: "metasucherengine"},
		{name: "first word wins", in: "My Test Instance", want: "My"},
		{name: "empty falls back", in: "", want: "metasucherengine"},
		{name: "punctuation only", in: "—", want: "metasucherengine"},
		{name: "long word is cut", in: "metasearchengineinstX", want: "metasearchengineinst"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := manifestShortName(tc.in); got != tc.want {
				t.Fatalf("manifestShortName(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestExtraLogoScaling(t *testing.T) {
	srv := newExtraRoutesServer(t)
	h := extraRoutesMux(srv)

	tests := []struct {
		name string
		size string
		code int
		px   string // expected width, empty when the request is refused
	}{
		{name: "mid range", size: "192", code: http.StatusOK, px: "192"},
		{name: "minimum", size: "48", code: http.StatusOK, px: "48"},
		{name: "maximum", size: "512", code: http.StatusOK, px: "512"},
		{name: "below the minimum is clamped", size: "32", code: http.StatusOK, px: "48"},
		{name: "above the maximum is clamped", size: "9999", code: http.StatusOK, px: "512"},
		{name: "not a number", size: "abc", code: http.StatusBadRequest},
		{name: "negative", size: "-1", code: http.StatusBadRequest},
		{name: "zero", size: "0", code: http.StatusBadRequest},
		{name: "units are not a size", size: "12px", code: http.StatusBadRequest},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := extraRoute(t, h, http.MethodGet, "/logo/"+tc.size, nil)
			if rec.Code != tc.code {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.code, rec.Body.String())
			}
			if tc.code != http.StatusOK {
				return
			}

			if ct := rec.Header().Get("Content-Type"); ct != "image/svg+xml" {
				t.Errorf("Content-Type = %q, want image/svg+xml", ct)
			}
			cache := rec.Header().Get("Cache-Control")
			if !strings.Contains(cache, "public") || !strings.Contains(cache, "max-age=86400") {
				t.Errorf("Cache-Control = %q, want public, max-age=86400", cache)
			}

			var svg struct {
				XMLName xml.Name
				Width   string `xml:"width,attr"`
				Height  string `xml:"height,attr"`
			}
			if err := xml.Unmarshal(rec.Body.Bytes(), &svg); err != nil {
				t.Fatalf("logo is not valid XML: %v\nbody: %s", err, rec.Body.String())
			}
			if svg.XMLName.Local != "svg" {
				t.Errorf("root element = %q, want svg", svg.XMLName.Local)
			}
			if svg.Width != tc.px || svg.Height != tc.px {
				t.Errorf("width×height = %s×%s, want %s×%s", svg.Width, svg.Height, tc.px, tc.px)
			}
			if body := rec.Body.String(); !strings.Contains(body, "<text") {
				t.Error("logo has no wordmark")
			}
		})
	}
}

func TestExtraRSSXSL(t *testing.T) {
	srv := newExtraRoutesServer(t)
	h := extraRoutesMux(srv)

	rec := extraRoute(t, h, http.MethodGet, "/rss.xsl", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/xml") {
		t.Fatalf("Content-Type = %q, want application/xml", ct)
	}

	var sheet struct {
		XMLName xml.Name
		Version string `xml:"version,attr"`
	}
	if err := xml.Unmarshal(rec.Body.Bytes(), &sheet); err != nil {
		t.Fatalf("stylesheet is not valid XML: %v\nbody: %s", err, rec.Body.String())
	}
	if sheet.XMLName.Local != "stylesheet" {
		t.Errorf("root element = %q, want stylesheet", sheet.XMLName.Local)
	}
	if sheet.XMLName.Space != "http://www.w3.org/1999/XSL/Transform" {
		t.Errorf("root namespace = %q, want the XSLT namespace", sheet.XMLName.Space)
	}
	if sheet.Version != "1.0" {
		t.Errorf("version = %q, want 1.0", sheet.Version)
	}

	// It has to shape the document writeRSS emits: channel metadata and items.
	body := rec.Body.String()
	for _, want := range []string{
		`select="/rss/channel/title"`,
		`select="/rss/channel/description"`,
		`select="/rss/channel/item"`,
		`<xsl:for-each`,
		`href="{link}"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("stylesheet does not contain %q", want)
		}
	}
}

func TestExtraClientCSSFollowsThemeCookie(t *testing.T) {
	srv := newExtraRoutesServer(t)
	h := extraRoutesMux(srv)

	tests := []struct {
		name    string
		cookie  string
		want    []string
		notWant []string
	}{
		{
			name:    "dark",
			cookie:  extraRouteCookie(t, prefs.Preferences{Theme: prefs.ThemeDark}),
			want:    []string{`html[data-theme="dark"]`, "--accent:#6ea8fe"},
			notWant: []string{"#2563eb"},
		},
		{
			name:    "light",
			cookie:  extraRouteCookie(t, prefs.Preferences{Theme: prefs.ThemeLight}),
			want:    []string{`html[data-theme="light"]`, "--accent:#2563eb"},
			notWant: []string{"#6ea8fe"},
		},
		{
			name:   "no cookie follows the system",
			cookie: "",
			want:   []string{`html[data-theme="auto"]`, "prefers-color-scheme", "#2563eb", "#6ea8fe"},
		},
		{
			name:    "forged cookie is ignored",
			cookie:  prefs.CookieName + "=eyJ2IjoxfQ.AAAA",
			want:    []string{`html[data-theme="auto"]`, "prefers-color-scheme"},
			notWant: []string{`html[data-theme="dark"]`},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var headers map[string]string
			if tc.cookie != "" {
				headers = map[string]string{"Cookie": tc.cookie}
			}
			rec := extraRoute(t, h, http.MethodGet, "/client.css", headers)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
				t.Fatalf("Content-Type = %q, want text/css", ct)
			}
			cache := rec.Header().Get("Cache-Control")
			if !strings.HasPrefix(cache, "private") || !strings.Contains(cache, "max-age=300") {
				t.Errorf("Cache-Control = %q, want private, max-age=300", cache)
			}
			if vary := rec.Header().Get("Vary"); !strings.Contains(vary, "Cookie") {
				t.Errorf("Vary = %q, want Cookie", vary)
			}

			body := rec.Body.String()
			if !strings.Contains(body, "/static/style.css") {
				t.Error("the sheet does not point at the base stylesheet")
			}
			if strings.Contains(body, "{--bg") || strings.Contains(body, "--font") {
				t.Error("the sheet overrides more than the theme variables")
			}
			for _, want := range tc.want {
				if !strings.Contains(body, want) {
					t.Errorf("body does not contain %q:\n%s", want, body)
				}
			}
			for _, unwanted := range tc.notWant {
				if strings.Contains(body, unwanted) {
					t.Errorf("body unexpectedly contains %q:\n%s", unwanted, body)
				}
			}
		})
	}
}

func TestExtraClientStylesheetSanitisesInstanceName(t *testing.T) {
	body := clientStylesheet(prefs.ThemeDark, "evil */ } body{display:none}\nx")
	if strings.Contains(body, "*/ } body") {
		t.Fatalf("an instance name escaped the comment: %s", body)
	}
	if strings.Contains(body, "\nx") {
		t.Errorf("a newline survived in the comment: %q", body)
	}
	if !strings.Contains(body, "html[data-theme=\"dark\"]{--accent:#6ea8fe") {
		t.Errorf("the variable block is missing: %s", body)
	}
}

func TestExtraInfoPages(t *testing.T) {
	srv := newExtraRoutesServer(t)
	h := extraRoutesMux(srv)

	tests := []struct {
		name string
		path string
		want []string
	}{
		{
			name: "privacy",
			path: "/info/privacy",
			// The page has to state the behaviour, not a slogan.
			want: []string{"cookie", "metasucherengine_prefs", "no-referrer", "image proxy", "tracking parameters", "/stats"},
		},
		{
			name: "about",
			path: "/info/about",
			want: []string{"AGPL-3.0-or-later", "metasucherengine", "Engines", "Output formats"},
		},
		{
			name: "engines",
			path: "/info/engines",
			want: []string{"fake", "!fk", "general", "compiled into this build"},
		},
		{
			name: "case insensitive",
			path: "/info/PRIVACY",
			want: []string{"<h1>Privacy</h1>"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := extraRoute(t, h, http.MethodGet, tc.path, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
				t.Fatalf("Content-Type = %q, want text/html", ct)
			}

			body := rec.Body.String()
			for _, want := range tc.want {
				if !strings.Contains(body, want) {
					t.Errorf("%s does not contain %q", tc.path, want)
				}
			}
			// The CSP forbids inline script and inline style, so the pages must
			// not carry either.
			for _, forbidden := range []string{"<script", "style=\"", "<style"} {
				if strings.Contains(body, forbidden) {
					t.Errorf("%s contains %q, which the CSP blocks", tc.path, forbidden)
				}
			}
			if !strings.Contains(body, "/static/style.css") {
				t.Errorf("%s does not link the base stylesheet", tc.path)
			}
		})
	}
}

func TestExtraInfoUnknownPageIs404(t *testing.T) {
	srv := newExtraRoutesServer(t)
	h := extraRoutesMux(srv)

	rec := extraRoute(t, h, http.MethodGet, "/info/nope", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Page not found") {
		t.Errorf("body does not explain the 404: %s", rec.Body.String())
	}
}

func TestExtraInfoFollowsThemeCookie(t *testing.T) {
	srv := newExtraRoutesServer(t)
	h := extraRoutesMux(srv)

	dark := extraRoute(t, h, http.MethodGet, "/info/privacy", map[string]string{
		"Cookie": extraRouteCookie(t, prefs.Preferences{Theme: prefs.ThemeDark}),
	})
	if !strings.Contains(dark.Body.String(), `data-theme="dark"`) {
		t.Error("the stored theme was not applied to the info page")
	}

	def := extraRoute(t, h, http.MethodGet, "/info/privacy", nil)
	if !strings.Contains(def.Body.String(), `data-theme="auto"`) {
		t.Error("a visitor without preferences should get the auto theme")
	}
}

// TestExtraRoutesBehindMiddleware runs the five handlers through the chain
// Handler() composes, not just the bare mux. The point is that the Cache-Control
// values they set have to survive cacheHeaders, which pre-sets "no-cache" on
// everything it does not recognise as a static asset.
func TestExtraRoutesBehindMiddleware(t *testing.T) {
	srv := newExtraRoutesServer(t)
	h := srv.recover(srv.securityHeaders(srv.limit(srv.logRequests(srv.compress(srv.cacheHeaders(extraRoutesMux(srv)))))))

	tests := []struct {
		name        string
		path        string
		headers     map[string]string
		code        int
		contentType string
		cache       string
	}{
		{
			name:        "manifest",
			path:        "/manifest.json",
			code:        http.StatusOK,
			contentType: "application/manifest+json",
		},
		{
			name:        "logo",
			path:        "/logo/192",
			code:        http.StatusOK,
			contentType: "image/svg+xml",
			cache:       "public, max-age=86400",
		},
		{
			name:        "stylesheet",
			path:        "/rss.xsl",
			code:        http.StatusOK,
			contentType: "application/xml",
		},
		{
			name:        "client css",
			path:        "/client.css",
			headers:     map[string]string{"Cookie": extraRouteCookie(t, prefs.Preferences{Theme: prefs.ThemeDark})},
			code:        http.StatusOK,
			contentType: "text/css",
			cache:       "private, max-age=300",
		},
		{
			name:        "info page",
			path:        "/info/privacy",
			code:        http.StatusOK,
			contentType: "text/html",
		},
		{
			name:        "unknown info page",
			path:        "/info/nope",
			code:        http.StatusNotFound,
			contentType: "text/html",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := extraRoute(t, h, http.MethodGet, tc.path, tc.headers)
			if rec.Code != tc.code {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.code, rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, tc.contentType) {
				t.Errorf("Content-Type = %q, want %q", ct, tc.contentType)
			}
			if tc.cache != "" {
				if got := rec.Header().Get("Cache-Control"); got != tc.cache {
					t.Errorf("Cache-Control = %q, want %q", got, tc.cache)
				}
			}
			if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
				t.Errorf("Content-Security-Policy = %q, want the instance policy", csp)
			}
		})
	}
}
