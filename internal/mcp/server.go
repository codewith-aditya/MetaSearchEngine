// Package mcp implements the Model Context Protocol server: JSON-RPC 2.0 over
// stdio, plus the same dispatcher behind an HTTP transport.
//
// The protocol is small on purpose. An agent needs three things from a search
// engine: find pages (`search`), read one of them (`read_page`), and be told what
// the tools are (`tools/list`). Everything else in MCP - resources, prompts,
// sampling - is optional and unimplemented here; asking for it returns the
// standard "method not found" error instead of a half-answer.
//
// Two design choices are worth knowing before reading the code:
//
//   - read_page only fetches URLs that a previous `search` in the same session
//     returned. The tool exists to read a result the agent just saw, not to
//     become an open fetcher; the URL set is what keeps that promise enforceable.
//   - every capability is advertised only when it works. There is no
//     listChanged, no pagination and no subscriptions, so the initialize result
//     says so.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"metasucherengine/internal/models"
)

// ProtocolVersion is the MCP revision this server implements. A client asking for
// an older revision is answered with its own version, which is what the protocol
// asks for; a client asking for a newer one is answered with this one so it can
// decide whether to continue.
const ProtocolVersion = "2025-06-18"

// JSON-RPC error codes from the specification. The range -32000..-32099 is
// reserved for implementations; this server keeps to the standard set because a
// client already knows what they mean.
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
)

// Searcher is the part of the search engine the MCP tools use. It is an interface
// so a test can answer without starting 169 engines.
type Searcher interface {
	Search(ctx context.Context, q *models.SearchQuery) *models.Response
}

// Options configures a Server.
type Options struct {
	// Name and Version appear in initialize.serverInfo.
	Name    string
	Version string
	// Instructions are shown to the model on initialize: the one place where the
	// server can say what it is for and what it will not do.
	Instructions string
	// MaxResults caps the search tool's max_results argument.
	MaxResults int
	// ReadPageMaxChars caps read_page's max_chars argument.
	ReadPageMaxChars int
	// Fetch gets a page for read_page. Nil means the default safefetch client.
	Fetch PageFetcher
	// Now is injectable for tests; nil means time.Now.
	Now func() time.Time
}

// Page is what a fetch returns: already extracted, because the protocol has no
// room for a second round trip.
type Page struct {
	URL       string
	Title     string
	Text      string
	Truncated bool
}

// PageFetcher fetches and extracts one page. safefetch plus extract implement it
// in production; tests use a map.
type PageFetcher interface {
	Fetch(ctx context.Context, url string, maxChars int) (Page, error)
}

// Server answers JSON-RPC requests for one session. It is safe for concurrent use
// because an HTTP client may pipeline two calls, and two searches racing on the
// URL set would be a data race.
type Server struct {
	searcher Searcher
	opts     Options

	mu      sync.Mutex
	seen    map[string]struct{}
	order   []string
	seenMax int
}

// maxSeenURLs bounds the session URL set. An agent that searches a hundred times
// should not grow the process; the oldest entries drop out, and read_page refuses
// a URL it can no longer remember, which is the honest failure.
const maxSeenURLs = 2000

// New builds a server around a searcher.
func New(searcher Searcher, opts Options) *Server {
	if opts.Name == "" {
		opts.Name = "metasucherengine"
	}
	if opts.MaxResults <= 0 {
		opts.MaxResults = 10
	}
	if opts.MaxResults > 50 {
		opts.MaxResults = 50
	}
	if opts.ReadPageMaxChars <= 0 {
		opts.ReadPageMaxChars = 20000
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Server{
		searcher: searcher,
		opts:     opts,
		seen:     make(map[string]struct{}),
		seenMax:  maxSeenURLs,
	}
}

// rpcRequest is one JSON-RPC 2.0 message. ID is raw because the protocol allows a
// string or a number, and echoing the wrong type back breaks clients that match on
// identity.
type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// HandleMessage answers one already-decoded message.
//
// A notification (no id) returns nil: the protocol says a server must not answer
// one, and a client that gets an unexpected response may treat it as a protocol
// violation.
func (s *Server) HandleMessage(ctx context.Context, raw []byte) []byte {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return marshalResponse(rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: CodeParseError, Message: "invalid JSON: " + err.Error()}})
	}
	notification := len(req.ID) == 0 || string(req.ID) == "null"
	if req.JSONRPC != "" && req.JSONRPC != "2.0" {
		if notification {
			return nil
		}
		return marshalResponse(rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: CodeInvalidRequest, Message: "jsonrpc must be \"2.0\""}})
	}

	result, rpcErr := s.dispatch(ctx, req)
	if notification {
		return nil
	}
	resp := rpcResponse{JSONRPC: "2.0", ID: req.ID}
	if rpcErr != nil {
		resp.Error = rpcErr
	} else {
		resp.Result = result
	}
	return marshalResponse(resp)
}

// dispatch routes one method. It returns either a result or an error, never both.
func (s *Server) dispatch(ctx context.Context, req rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		return s.initialize(req.Params), nil
	case "notifications/initialized", "notifications/cancelled":
		// Notifications carry no result; HandleMessage drops it.
		return nil, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": s.toolDefinitions()}, nil
	case "tools/call":
		return s.callTool(ctx, req.Params)
	case "resources/list":
		return map[string]any{"resources": []any{}}, nil
	case "prompts/list":
		return map[string]any{"prompts": []any{}}, nil
	}
	return nil, &rpcError{Code: CodeMethodNotFound, Message: "method not found: " + req.Method}
}

type initializeParams struct {
	ProtocolVersion string          `json:"protocolVersion"`
	ClientInfo      json.RawMessage `json:"clientInfo"`
}

// initialize answers the handshake. The version rule is the protocol's: reply with
// the client's version when it is one we know, otherwise with ours so the client
// can decide whether to disconnect.
func (s *Server) initialize(params json.RawMessage) map[string]any {
	var p initializeParams
	_ = json.Unmarshal(params, &p)
	version := ProtocolVersion
	if p.ProtocolVersion == "2024-11-05" || p.ProtocolVersion == "2025-03-26" || p.ProtocolVersion == "2025-06-18" {
		version = p.ProtocolVersion
	}
	result := map[string]any{
		"protocolVersion": version,
		"capabilities": map[string]any{
			"tools": map[string]any{"listChanged": false},
		},
		"serverInfo": map[string]any{
			"name":    s.opts.Name,
			"version": s.opts.Version,
		},
	}
	if s.opts.Instructions != "" {
		result["instructions"] = s.opts.Instructions
	}
	return result
}

// TextResult is the content block an MCP tool returns. StructuredContent carries
// the same answer as JSON for clients that want fields instead of prose; the text
// block is what a model reads when it does not.
type TextResult struct {
	Content           []map[string]any `json:"content"`
	StructuredContent any              `json:"structuredContent,omitempty"`
	IsError           bool             `json:"isError,omitempty"`
}

func textResult(text string, structured any) TextResult {
	return TextResult{
		Content:           []map[string]any{{"type": "text", "text": text}},
		StructuredContent: structured,
	}
}

func errorResult(format string, args ...any) TextResult {
	return TextResult{
		Content: []map[string]any{{"type": "text", "text": fmt.Sprintf(format, args...)}},
		IsError: true,
	}
}

// callTool decodes the arguments for the named tool and runs it.
func (s *Server) callTool(ctx context.Context, params json.RawMessage) (any, *rpcError) {
	var call struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &call); err != nil {
		return nil, &rpcError{Code: CodeInvalidParams, Message: "invalid params: " + err.Error()}
	}
	if call.Name == "" {
		return nil, &rpcError{Code: CodeInvalidParams, Message: "tool name is required"}
	}
	switch call.Name {
	case "search":
		return s.searchTool(ctx, call.Arguments), nil
	case "read_page":
		return s.readPageTool(ctx, call.Arguments), nil
	}
	return nil, &rpcError{Code: CodeInvalidParams, Message: "unknown tool: " + call.Name}
}

// remember records a URL a search returned, so read_page can accept it later.
func (s *Server) remember(urls []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, url := range urls {
		if url == "" {
			continue
		}
		if _, ok := s.seen[url]; ok {
			continue
		}
		s.seen[url] = struct{}{}
		s.order = append(s.order, url)
		for len(s.order) > s.seenMax {
			delete(s.seen, s.order[0])
			s.order = s.order[1:]
		}
	}
}

// allowedURL reports whether read_page may fetch this URL in this session.
func (s *Server) allowedURL(url string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.seen[url]
	return ok
}

// ErrURLNotFromSearch is returned when read_page is asked for a URL the session
// never saw. It is a refusal, not a failure: fetching it would be a different tool.
var ErrURLNotFromSearch = errors.New("url was not returned by search in this session")

func marshalResponse(resp rpcResponse) []byte {
	// json.Marshal of the fixed rpcResponse shape cannot fail; if it ever does,
	// the empty string makes the client report a protocol error instead of the
	// server dying on a log line.
	out, err := json.Marshal(resp)
	if err != nil {
		return nil
	}
	return out
}
