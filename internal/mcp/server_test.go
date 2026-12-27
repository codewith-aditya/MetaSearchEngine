package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/models"
)

// These tests speak the protocol the way a client does: JSON in, JSON out. The
// searcher and the fetcher are fakes, so a failure here is a protocol failure and
// never a network one.

// fakeSearcher answers one canned response and records the query it was given, so
// a test can assert that arguments actually reached the search engine.
type fakeSearcher struct {
	response *models.Response
	last     *models.SearchQuery
}

func (f *fakeSearcher) Search(_ context.Context, q *models.SearchQuery) *models.Response {
	f.last = q
	if f.response != nil {
		return f.response
	}
	return &models.Response{
		Query:           q.Query,
		NumberOfResults: 2,
		Results: []models.Result{
			{
				Title:   "Alpha result",
				URL:     "https://example.com/one",
				Content: strings.Repeat("snippet ", 100),
				Engines: []string{"google", "bing"},
				Score:   4.5,
				Breakdown: &models.ScoreBreakdown{
					MergeScore: 4.5,
					Final:      4.5,
				},
			},
			{
				Title:   "Beta result",
				URL:     "https://example.com/two",
				Content: "second snippet",
				Engines: []string{"duckduckgo"},
				Score:   1.5,
			},
		},
	}
}

// fakeFetcher returns a page for any URL and records what it was asked for.
type fakeFetcher struct {
	page Page
	err  error
	urls []string
}

func (f *fakeFetcher) Fetch(_ context.Context, url string, maxChars int) (Page, error) {
	f.urls = append(f.urls, url)
	if f.err != nil {
		return Page{}, f.err
	}
	if f.page.URL == "" {
		f.page.URL = url
	}
	if maxChars > 0 && len([]rune(f.page.Text)) > maxChars {
		f.page.Text = string([]rune(f.page.Text)[:maxChars])
		f.page.Truncated = true
	}
	return f.page, nil
}

func newTestServer(t *testing.T) (*Server, *fakeSearcher, *fakeFetcher) {
	t.Helper()
	searcher := &fakeSearcher{}
	fetcher := &fakeFetcher{page: Page{
		Title: "Example page",
		Text:  "Tokio is an asynchronous runtime for Rust. It gives you async/await, tasks and timers.",
	}}
	server := New(searcher, Options{
		Version:          "0.1.0",
		Instructions:     "test instructions",
		MaxResults:       10,
		ReadPageMaxChars: 4000,
		Fetch:            fetcher,
		Now:              func() time.Time { return time.Unix(1700000000, 0) },
	})
	return server, searcher, fetcher
}

// call sends one request and decodes the response envelope.
func call(t *testing.T, server *Server, raw string) map[string]any {
	t.Helper()
	resp := server.HandleMessage(context.Background(), []byte(raw))
	if resp == nil {
		t.Fatalf("no response for %s", raw)
	}
	var envelope map[string]any
	if err := json.Unmarshal(resp, &envelope); err != nil {
		t.Fatalf("response is not JSON: %v (%s)", err, resp)
	}
	if got := envelope["jsonrpc"]; got != "2.0" {
		t.Errorf("jsonrpc = %v, want 2.0", got)
	}
	return envelope
}

func resultOf(t *testing.T, envelope map[string]any) map[string]any {
	t.Helper()
	result, ok := envelope["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result in %v (error: %v)", envelope, envelope["error"])
	}
	return result
}

func callTool(t *testing.T, server *Server, name string, args map[string]any) TextResult {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"name": name, "arguments": args})
	if err != nil {
		t.Fatalf("marshal arguments: %v", err)
	}
	envelope := call(t, server, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":`+string(payload)+`}`)
	encoded, err := json.Marshal(resultOf(t, envelope))
	if err != nil {
		t.Fatalf("re-marshal result: %v", err)
	}
	var out TextResult
	if err := json.Unmarshal(encoded, &out); err != nil {
		t.Fatalf("result is not a tool result: %v (%s)", err, encoded)
	}
	return out
}

func TestInitializeHandshake(t *testing.T) {
	server, _, _ := newTestServer(t)
	envelope := call(t, server, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"test"}}}`)
	result := resultOf(t, envelope)
	if result["protocolVersion"] != "2025-06-18" {
		t.Errorf("protocolVersion = %v", result["protocolVersion"])
	}
	info, _ := result["serverInfo"].(map[string]any)
	if info["name"] != "metasucherengine" || info["version"] != "0.1.0" {
		t.Errorf("serverInfo = %v", info)
	}
	if result["instructions"] != "test instructions" {
		t.Errorf("instructions = %v", result["instructions"])
	}
	caps, _ := result["capabilities"].(map[string]any)
	if _, ok := caps["tools"]; !ok {
		t.Error("tools capability is not advertised")
	}
	// An older version is echoed back, which is what the protocol asks for.
	envelope = call(t, server, `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`)
	if got := resultOf(t, envelope)["protocolVersion"]; got != "2024-11-05" {
		t.Errorf("negotiated version = %v, want the client's 2024-11-05", got)
	}
}

func TestToolsList(t *testing.T) {
	server, _, _ := newTestServer(t)
	envelope := call(t, server, `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`)
	result := resultOf(t, envelope)
	tools, ok := result["tools"].([]any)
	if !ok || len(tools) != 2 {
		t.Fatalf("tools = %v, want two", result["tools"])
	}
	names := map[string]bool{}
	for _, raw := range tools {
		tool, _ := raw.(map[string]any)
		name, _ := tool["name"].(string)
		names[name] = true
		schema, _ := tool["inputSchema"].(map[string]any)
		if schema["type"] != "object" {
			t.Errorf("%s: inputSchema type = %v", name, schema["type"])
		}
		required, _ := schema["required"].([]any)
		if len(required) == 0 {
			t.Errorf("%s: no required arguments declared", name)
		}
		if tool["description"] == "" {
			t.Errorf("%s: no description", name)
		}
	}
	if !names["search"] || !names["read_page"] {
		t.Errorf("tools = %v, want search and read_page", names)
	}
}

func TestSearchTool(t *testing.T) {
	server, searcher, _ := newTestServer(t)
	out := callTool(t, server, "search", map[string]any{
		"query":           "tokio runtime",
		"max_results":     1,
		"include_domains": "example.com",
		"explain":         true,
	})
	if out.IsError {
		t.Fatalf("tool reported an error: %+v", out.Content)
	}
	if searcher.last.Query != "tokio runtime" {
		t.Errorf("query reached the searcher as %q", searcher.last.Query)
	}
	if len(searcher.last.IncludeDomains) != 1 || searcher.last.IncludeDomains[0] != "example.com" {
		t.Errorf("include domains = %v", searcher.last.IncludeDomains)
	}
	if !searcher.last.Explain {
		t.Error("explain did not reach the searcher")
	}
	if len(searcher.last.Categories) != 1 || searcher.last.Categories[0] != models.CategoryGeneral {
		t.Errorf("categories = %v, want general", searcher.last.Categories)
	}

	answer, ok := out.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structured content is %T", out.StructuredContent)
	}
	results, _ := answer["results"].([]any)
	if len(results) != 1 {
		t.Fatalf("results = %d, want the requested 1", len(results))
	}
	first, _ := results[0].(map[string]any)
	if first["url"] != "https://example.com/one" {
		t.Errorf("first url = %v", first["url"])
	}
	snippet, _ := first["snippet"].(string)
	if len([]rune(snippet)) > snippetLimit+1 {
		t.Errorf("snippet is %d runes, want <= %d", len([]rune(snippet)), snippetLimit)
	}
	if _, ok := first["score_breakdown"]; !ok {
		t.Error("explain=true did not include score_breakdown")
	}
	if !strings.Contains(out.Content[0]["text"].(string), "Alpha result") {
		t.Error("text content does not name the result")
	}
}

func TestSearchToolRequiresQuery(t *testing.T) {
	server, _, _ := newTestServer(t)
	out := callTool(t, server, "search", map[string]any{})
	if !out.IsError {
		t.Fatal("empty query was accepted")
	}
	if !strings.Contains(out.Content[0]["text"].(string), "query is required") {
		t.Errorf("error text = %q", out.Content[0]["text"])
	}
}

func TestReadPageRefusesURLsNotFromSearch(t *testing.T) {
	server, _, fetcher := newTestServer(t)
	out := callTool(t, server, "read_page", map[string]any{"url": "https://evil.example/page"})
	if !out.IsError {
		t.Fatal("read_page fetched a URL the session never saw")
	}
	if len(fetcher.urls) != 0 {
		t.Errorf("fetcher was called with %v", fetcher.urls)
	}
}

func TestReadPageAfterSearch(t *testing.T) {
	server, _, fetcher := newTestServer(t)
	callTool(t, server, "search", map[string]any{"query": "tokio"})

	out := callTool(t, server, "read_page", map[string]any{
		"url":       "https://example.com/one",
		"max_chars": 40,
		"query":     "runtime",
	})
	if out.IsError {
		t.Fatalf("read_page failed: %+v", out.Content)
	}
	if len(fetcher.urls) != 1 || fetcher.urls[0] != "https://example.com/one" {
		t.Errorf("fetcher saw %v", fetcher.urls)
	}
	answer, _ := out.StructuredContent.(map[string]any)
	if answer["title"] != "Example page" {
		t.Errorf("title = %v", answer["title"])
	}
	passages, _ := answer["passages"].([]any)
	if len(passages) == 0 {
		t.Error("no passages for a query that is on the page")
	}
}

func TestUnknownMethodAndTool(t *testing.T) {
	server, _, _ := newTestServer(t)
	envelope := call(t, server, `{"jsonrpc":"2.0","id":9,"method":"resources/read","params":{}}`)
	errObj, ok := envelope["error"].(map[string]any)
	if !ok {
		t.Fatalf("no error for an unknown method: %v", envelope)
	}
	if int(errObj["code"].(float64)) != CodeMethodNotFound {
		t.Errorf("code = %v, want %d", errObj["code"], CodeMethodNotFound)
	}

	// An unknown tool is a JSON-RPC error, not a tool result: the protocol asks for
	// invalid params when the name does not exist, and a client that receives
	// isError:true would treat it as a failed call it can retry.
	envelope = call(t, server, `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"nope","arguments":{}}}`)
	if errObj, ok := envelope["error"].(map[string]any); !ok {
		t.Fatalf("unknown tool did not produce a protocol error: %v", envelope)
	} else if int(errObj["code"].(float64)) != CodeInvalidParams {
		t.Errorf("code = %v, want %d", errObj["code"], CodeInvalidParams)
	}
}

func TestNotificationsGetNoResponse(t *testing.T) {
	server, _, _ := newTestServer(t)
	if resp := server.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)); resp != nil {
		t.Fatalf("notification got a response: %s", resp)
	}
}

func TestInvalidJSON(t *testing.T) {
	server, _, _ := newTestServer(t)
	envelope := call(t, server, `{not json`)
	errObj, ok := envelope["error"].(map[string]any)
	if !ok {
		t.Fatalf("no error for invalid JSON: %v", envelope)
	}
	if int(errObj["code"].(float64)) != CodeParseError {
		t.Errorf("code = %v, want %d", errObj["code"], CodeParseError)
	}
}

func TestServeStdioRoundTrip(t *testing.T) {
	server, _, _ := newTestServer(t)
	in := strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}` + "\n" +
			`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
			`{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n")
	var out bytes.Buffer
	if err := server.ServeStdio(context.Background(), in, &out); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d response lines, want 2 (the notification has none): %q", len(lines), out.String())
	}
	for i, line := range lines {
		var envelope map[string]any
		if err := json.Unmarshal([]byte(line), &envelope); err != nil {
			t.Fatalf("line %d is not JSON: %v", i, err)
		}
	}
}

func TestServeStdioStopsOnClosedInput(t *testing.T) {
	server, _, _ := newTestServer(t)
	var out bytes.Buffer
	if err := server.ServeStdio(context.Background(), strings.NewReader(""), &out); err != nil {
		t.Fatalf("ServeStdio on empty input: %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("wrote %q for empty input", out.String())
	}
}
