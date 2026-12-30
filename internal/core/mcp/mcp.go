// Package mcp lets AI agents call Go functions through the Model Context
// Protocol (https://modelcontextprotocol.io). It speaks the current version and
// the two before it, which work differently:
//
//   - 2026-07-28 has no greeting. Every request says which version it uses.
//   - 2025-11-25 and 2025-06-18 start with an "initialize" request.
//
// Nothing is remembered between requests, so any copy of the server can answer.
package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

const (
	current = "2026-07-28"
	older   = "2025-11-25"
	oldest  = "2025-06-18"

	maxBody = 64 << 10
	// The tools change only when the server does, so clients may keep the list an hour.
	keepFor = 60 * 60 * 1000 // milliseconds
)

var versions = []string{current, older, oldest}

// Error codes set by JSON-RPC, the message format MCP uses, and by MCP itself.
const (
	badJSON            = -32700
	badRequest         = -32600
	unknownMethod      = -32601
	badParams          = -32602
	headerMismatch     = -32020
	unsupportedVersion = -32022
)

// Tool is something an agent can call. It must only read, because every tool is
// announced as safe to use without asking the person first.
type Tool struct {
	Name, Title, Description string
	Input                    json.RawMessage // a JSON Schema for the arguments
	// Call gets the arguments as the agent sent them, so it must check them. The
	// result must become a JSON object. A problem is a sentence telling the agent
	// what to do differently. An err is only logged.
	Call func(ctx context.Context, r *http.Request, args json.RawMessage) (result any, problem string, err error)
}

type Config struct {
	Name, Version string
	Instructions  string // tells the agent what the tools are for
	Origin        *url.URL
	Tools         []Tool
	Log           *slog.Logger
}

type server struct {
	Config
	origin string
}

// New makes a handler for one address. Send it every method, not only POST, so
// that it can turn the others away as MCP requires.
func New(cfg Config) http.Handler {
	return &server{Config: cfg, origin: cfg.Origin.Scheme + "://" + cfg.Origin.Host}
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type params struct {
	Name            string          `json:"name"`
	Arguments       json.RawMessage `json:"arguments"`
	ProtocolVersion string          `json:"protocolVersion"` // sent by initialize
	Meta            struct {
		Version      string          `json:"io.modelcontextprotocol/protocolVersion"`
		Capabilities json.RawMessage `json:"io.modelcontextprotocol/clientCapabilities"`
	} `json:"_meta"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Only browsers send Origin. Checking it stops other sites, and names that
	// were secretly pointed at this server, from using the owner's browser.
	if from := r.Header.Values("Origin"); len(from) > 0 && (len(from) > 1 || from[0] != s.origin) {
		fail(w, http.StatusForbidden, nil, badRequest, "This request came from another site.")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		if _, tooBig := errors.AsType[*http.MaxBytesError](err); tooBig {
			fail(w, http.StatusRequestEntityTooLarge, nil, badRequest, "The request is too large.")
		} else {
			fail(w, http.StatusBadRequest, nil, badRequest, "The request couldn't be read.")
		}
		return
	}
	if !json.Valid(body) {
		fail(w, http.StatusBadRequest, nil, badJSON, "The request isn't valid JSON.")
		return
	}
	var req request
	if json.Unmarshal(body, &req) != nil || req.JSONRPC != "2.0" || req.Method == "" || !validID(req.ID) {
		fail(w, http.StatusBadRequest, nil, badRequest, "The body must be one JSON-RPC 2.0 request.")
		return
	}

	version := r.Header.Get("MCP-Protocol-Version")
	if req.ID == nil {
		// A notification wants no answer, and none of them matter here.
		if e := checkVersion(version); e != nil {
			reply(w, http.StatusBadRequest, nil, nil, e)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		return
	}

	var p params
	if req.Params != nil && (!isObject(req.Params) || json.Unmarshal(req.Params, &p) != nil) {
		fail(w, http.StatusBadRequest, req.ID, badParams, "The params weren't understood.")
		return
	}
	named := p.Meta.Version
	if version == current || named != "" && named != older && named != oldest {
		s.serveCurrent(w, r, req, p)
	} else {
		s.serveOlder(w, r, req, p)
	}
}

func (s *server) serveCurrent(w http.ResponseWriter, r *http.Request, req request, p params) {
	if e := checkCurrent(r.Header, req.Method, p); e != nil {
		reply(w, http.StatusBadRequest, req.ID, nil, e)
		return
	}
	var result map[string]any
	switch req.Method {
	case "server/discover":
		result = map[string]any{
			"supportedVersions": versions, "capabilities": capabilities(), "instructions": s.Instructions,
			"ttlMs": keepFor, "cacheScope": "public",
		}
	case "tools/list":
		result = map[string]any{"tools": s.list(), "ttlMs": keepFor, "cacheScope": "public"}
	case "tools/call":
		var e *rpcError
		if result, e = s.call(r, p); e != nil {
			reply(w, http.StatusOK, req.ID, nil, e)
			return
		}
	default:
		fail(w, http.StatusNotFound, req.ID, unknownMethod, "Method not found")
		return
	}
	result["resultType"] = "complete"
	result["_meta"] = map[string]any{"io.modelcontextprotocol/serverInfo": s.info()}
	reply(w, http.StatusOK, req.ID, result, nil)
}

func (s *server) serveOlder(w http.ResponseWriter, r *http.Request, req request, p params) {
	// The first request can't know the version yet, so it may leave the header out.
	version := r.Header.Get("MCP-Protocol-Version")
	if version != "" || req.Method != "initialize" {
		if e := checkVersion(version); e != nil {
			reply(w, http.StatusBadRequest, req.ID, nil, e)
			return
		}
	}
	var result map[string]any
	var e *rpcError
	switch req.Method {
	case "initialize":
		agreed := older
		if p.ProtocolVersion == oldest {
			agreed = oldest
		}
		result = map[string]any{
			"protocolVersion": agreed, "capabilities": capabilities(),
			"serverInfo": s.info(), "instructions": s.Instructions,
		}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		result = map[string]any{"tools": s.list()}
	case "tools/call":
		result, e = s.call(r, p)
	default:
		e = &rpcError{Code: unknownMethod, Message: "Method not found"}
	}
	reply(w, http.StatusOK, req.ID, result, e)
}

func checkVersion(version string) *rpcError {
	if version == "" {
		return &rpcError{Code: headerMismatch, Message: "The MCP-Protocol-Version header is missing."}
	}
	if !slices.Contains(versions, version) {
		return &rpcError{Code: unsupportedVersion, Message: "Unsupported protocol version",
			Data: map[string]any{"supported": versions, "requested": version}}
	}
	return nil
}

// checkCurrent makes sure the headers repeat what the body says. Proxies may
// decide by the headers alone, so the two must not disagree.
func checkCurrent(h http.Header, method string, p params) *rpcError {
	if p.Meta.Version == "" || !isObject(p.Meta.Capabilities) {
		return &rpcError{Code: badParams, Message: "params._meta needs io.modelcontextprotocol/protocolVersion and io.modelcontextprotocol/clientCapabilities."}
	}
	for _, c := range []struct{ header, got, want string }{
		{"MCP-Protocol-Version", h.Get("MCP-Protocol-Version"), p.Meta.Version},
		{"Mcp-Method", h.Get("Mcp-Method"), method},
	} {
		if c.got != c.want {
			return mismatch(c.header)
		}
	}
	if method == "tools/call" {
		name, ok := decodeHeader(h.Get("Mcp-Name"))
		if !ok || name == "" || name != p.Name {
			return mismatch("Mcp-Name")
		}
	}
	return checkVersion(p.Meta.Version)
}

func mismatch(header string) *rpcError {
	return &rpcError{Code: headerMismatch, Message: "Header mismatch: " + header + " is missing or differs from the body."}
}

// decodeHeader undoes the wrapping used for names a header can't hold as they are.
func decodeHeader(v string) (string, bool) {
	inside, wrapped := strings.CutPrefix(v, "=?base64?")
	if !wrapped {
		return v, true
	}
	inside, wrapped = strings.CutSuffix(inside, "?=")
	if !wrapped {
		return v, true
	}
	b, err := base64.StdEncoding.DecodeString(inside)
	return string(b), err == nil
}

func (s *server) call(r *http.Request, p params) (map[string]any, *rpcError) {
	i := slices.IndexFunc(s.Tools, func(t Tool) bool { return t.Name == p.Name })
	if i < 0 {
		return nil, &rpcError{Code: badParams, Message: "Unknown tool: " + p.Name}
	}
	args := p.Arguments
	if args == nil || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	if !isObject(args) {
		return nil, &rpcError{Code: badParams, Message: "The arguments must be an object."}
	}

	result, problem, err := s.Tools[i].Call(r.Context(), r, args)
	var text []byte
	if err == nil && problem == "" {
		text, err = encode(result)
	}
	if err != nil {
		if r.Context().Err() == nil { // otherwise the agent just hung up
			s.Log.Error("tool failed", "tool", p.Name, "err", err)
		}
		problem = "Something went wrong. Please try again later."
	}
	if problem != "" {
		return map[string]any{"isError": true, "content": textContent(problem)}, nil
	}
	return map[string]any{
		"isError": false,
		// The same thing twice: some clients read only the text.
		"content":           textContent(string(text)),
		"structuredContent": json.RawMessage(text),
	}, nil
}

func textContent(text string) []map[string]string {
	return []map[string]string{{"type": "text", "text": text}}
}

func (s *server) list() []map[string]any {
	tools := make([]map[string]any, 0, len(s.Tools))
	for _, t := range s.Tools {
		tools = append(tools, map[string]any{
			"name": t.Name, "title": t.Title, "description": t.Description, "inputSchema": t.Input,
			// Without these, some clients ask the person to approve every call.
			"annotations": map[string]bool{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": true},
		})
	}
	return tools
}

func (s *server) info() map[string]string {
	return map[string]string{"name": s.Name, "version": s.Version}
}

func capabilities() map[string]any { return map[string]any{"tools": map[string]any{}} }

// validID accepts text or a whole number. A missing ID is fine too: that makes
// the message a notification.
func validID(id json.RawMessage) bool {
	if id == nil || id[0] == '"' {
		return true
	}
	return (id[0] == '-' || id[0] >= '0' && id[0] <= '9') && !bytes.ContainsAny(id, ".eE")
}

func isObject(raw json.RawMessage) bool { return len(raw) > 0 && raw[0] == '{' }

func fail(w http.ResponseWriter, status int, id json.RawMessage, code int, message string) {
	reply(w, status, id, nil, &rpcError{Code: code, Message: message})
}

func reply(w http.ResponseWriter, status int, id json.RawMessage, result map[string]any, e *rpcError) {
	message := map[string]any{"jsonrpc": "2.0"}
	if id != nil {
		message["id"] = id
	}
	if e != nil {
		message["error"] = e
	} else {
		message["result"] = result
	}
	body, err := encode(message)
	if err != nil { // only possible if a tool's Input isn't JSON
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// encode leaves & and < as they are. Go would write them as \u0026 and \u003c,
// which agents reading the text would see in every link.
func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	err := e.Encode(v)
	return bytes.TrimSpace(b.Bytes()), err
}
