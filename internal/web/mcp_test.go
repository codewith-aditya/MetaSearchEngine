package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
	"metasucherengine/internal/search"
)

// The HTTP transport of the MCP server has guard rails that matter more than the
// protocol itself: it is the only endpoint that fetches arbitrary pages and runs
// searches on demand. These tests pin the refusals as carefully as the successes.

// newMCPHandler builds a server whose MCP endpoint is enabled, with the given
// token and host allowlist, over the same fake engine the other web tests use.
func newMCPHandler(t *testing.T, token string, allowedHosts []string) http.Handler {
	t.Helper()

	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("https://example.test/one|Alpha result|first snippet\n"))
	}))
	t.Cleanup(endpoint.Close)

	cfg := config.Default()
	cfg.MCP.HTTP = true
	cfg.MCP.AuthToken = token
	cfg.MCP.AllowedHosts = allowedHosts
	cfg.Engines = []config.EngineConfig{{
		Name:       "fake",
		Engine:     webFakeEngineKey,
		Shortcut:   "fk",
		Categories: []string{models.CategoryGeneral},
		Extra:      map[string]any{"url": endpoint.URL + "/results"},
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
	return srv.Handler()
}

// postMCP sends one JSON-RPC body to /mcp.
func postMCP(t *testing.T, h http.Handler, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const initializeBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`

func TestMCPDisabledByDefault(t *testing.T) {
	h := newTestHandler(t) // config.Default() leaves mcp.http false
	rec := postMCP(t, h, initializeBody, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 when mcp.http is off (body: %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "disabled") {
		t.Errorf("body does not explain the refusal: %s", rec.Body.String())
	}
}

func TestMCPLoopbackWithoutToken(t *testing.T) {
	h := newMCPHandler(t, "", nil)
	// httptest.NewRequest sets RemoteAddr to 192.0.2.1, which is not loopback, so
	// this is the refusal case first.
	rec := postMCP(t, h, initializeBody, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 for a non-loopback client without a token", rec.Code)
	}

	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(initializeBody))
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Content-Type", "application/json")
	loopback := httptest.NewRecorder()
	h.ServeHTTP(loopback, req)
	if loopback.Code != http.StatusOK {
		t.Fatalf("status = %d for a loopback client, want 200 (body: %s)", loopback.Code, loopback.Body.String())
	}
	var envelope map[string]any
	if err := json.Unmarshal(loopback.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	if _, ok := envelope["result"]; !ok {
		t.Errorf("no result in %v", envelope)
	}
}

func TestMCPTokenRequired(t *testing.T) {
	h := newMCPHandler(t, "s3cret", nil)
	if rec := postMCP(t, h, initializeBody, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d without a token, want 401", rec.Code)
	}
	if rec := postMCP(t, h, initializeBody, map[string]string{"Authorization": "Bearer wrong"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d with a wrong token, want 401", rec.Code)
	}
	rec := postMCP(t, h, initializeBody, map[string]string{"Authorization": "Bearer s3cret"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d with the right token, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	// A loopback client still needs the token when one is configured: the token is
	// the stronger statement of intent.
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(initializeBody))
	req.RemoteAddr = "127.0.0.1:5000"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d for loopback without a token, want 401", rec.Code)
	}
}

func TestMCPHostAllowlist(t *testing.T) {
	h := newMCPHandler(t, "s3cret", []string{"search.example"})
	headers := map[string]string{"Authorization": "Bearer s3cret"}
	if rec := postMCP(t, h, initializeBody, headers); rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d for a foreign Host, want 403", rec.Code)
	}

	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(initializeBody))
	req.Host = "search.example"
	req.Header.Set("Authorization", "Bearer s3cret")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d for the allowed Host, want 200", rec.Code)
	}

	// A dotted entry covers subdomains, which is how allowlists are written.
	h = newMCPHandler(t, "s3cret", []string{".example"})
	req = httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(initializeBody))
	req.Host = "mcp.example"
	req.Header.Set("Authorization", "Bearer s3cret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d for a subdomain of an allowed host, want 200", rec.Code)
	}
}

func TestMCPGetIsMethodNotAllowed(t *testing.T) {
	h := newMCPHandler(t, "", nil)
	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	req.RemoteAddr = "127.0.0.1:5000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405 for GET", rec.Code)
	}
	if got := rec.Header().Get("Allow"); got != http.MethodPost {
		t.Errorf("Allow = %q, want POST", got)
	}
}

func TestMCPNotificationIsAccepted(t *testing.T) {
	h := newMCPHandler(t, "", nil)
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	req.RemoteAddr = "127.0.0.1:5000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d for a notification, want 202", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("notification got a body: %s", rec.Body.String())
	}
}

func TestMCPToolsCallOverHTTP(t *testing.T) {
	h := newMCPHandler(t, "", nil)
	body := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search","arguments":{"query":"golang","max_results":1}}}`
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:5000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (body: %s)", rec.Code, rec.Body.String())
	}
	var envelope struct {
		Result struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			Structured struct {
				Results []struct {
					URL string `json:"url"`
				} `json:"results"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	if len(envelope.Result.Content) == 0 || envelope.Result.Content[0].Type != "text" {
		t.Fatalf("no text content in %s", rec.Body.String())
	}
	if len(envelope.Result.Structured.Results) != 1 {
		t.Fatalf("structured results = %d, want 1", len(envelope.Result.Structured.Results))
	}
	if envelope.Result.Structured.Results[0].URL != "https://example.test/one" {
		t.Errorf("url = %q", envelope.Result.Structured.Results[0].URL)
	}
}
