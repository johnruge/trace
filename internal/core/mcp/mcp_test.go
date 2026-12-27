package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const meta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`

func newServer(log *bytes.Buffer) http.Handler {
	return New(Config{
		Name: "test", Version: "1", Instructions: "Read me.",
		Origin: &url.URL{Scheme: "https", Host: "trace.example"},
		Log:    slog.New(slog.NewTextHandler(log, nil)),
		Tools: []Tool{{
			Name: "echo", Title: "Echo", Description: "Repeats.", Input: json.RawMessage(`{"type":"object"}`),
			Call: func(_ context.Context, _ *http.Request, args json.RawMessage) (any, string, error) {
				switch {
				case strings.Contains(string(args), "problem"):
					return nil, "Try another word.", nil
				case strings.Contains(string(args), "secret"):
					return nil, "", errors.New("password is hunter2")
				}
				return map[string]any{"args": args, "link": "/a?b=1&c=<2>"}, "", nil
			},
		}},
	})
}

func send(h http.Handler, method, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/mcp", strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestReplies(t *testing.T) {
	const v = "MCP-Protocol-Version"
	now := func(more ...string) []string { return append([]string{v, current}, more...) }
	old := []string{v, older}
	call := func(name, args string) string {
		return `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `,` + meta + `}}`
	}
	ask := func(method, params string) string {
		return `{"jsonrpc":"2.0","id":"a","method":"` + method + `","params":{` + params + `}}`
	}
	future := strings.ReplaceAll(meta, current, "2099-01-01")

	for _, c := range []struct {
		name, body string
		headers    []string
		status     int
		want       string // part of the reply; empty means no body at all
	}{
		// The current version.
		{"discover", ask("server/discover", meta), now("Mcp-Method", "server/discover"), 200, `"supportedVersions":["2026-07-28","2025-11-25","2025-06-18"]`},
		{"list", ask("tools/list", meta), now("Mcp-Method", "tools/list"), 200, `"ttlMs":3600000`},
		{"list says read-only", ask("tools/list", meta), now("Mcp-Method", "tools/list"), 200, `"readOnlyHint":true`},
		{"call", call("echo", `{"x":1}`), now("Mcp-Method", "tools/call", "Mcp-Name", "echo"), 200, `"structuredContent":{"args":{"x":1},"link":"/a?b=1&c=<2>"}`},
		{"call says complete", call("echo", `{}`), now("Mcp-Method", "tools/call", "Mcp-Name", "echo"), 200, `"resultType":"complete"`},
		{"wrapped name", call("echo", `{}`), now("Mcp-Method", "tools/call", "Mcp-Name", "=?base64?ZWNobw==?="), 200, `"isError":false`},
		{"badly wrapped name", call("echo", `{}`), now("Mcp-Method", "tools/call", "Mcp-Name", "=?base64?!!?="), 400, `-32020`},
		{"wrong name", call("echo", `{}`), now("Mcp-Method", "tools/call", "Mcp-Name", "other"), 400, `-32020`},
		{"no name header", call("echo", `{}`), now("Mcp-Method", "tools/call"), 400, `-32020`},
		{"wrong method header", ask("tools/list", meta), now("Mcp-Method", "tools/call"), 400, `-32020`},
		{"no version header", ask("tools/list", meta), []string{"Mcp-Method", "tools/list"}, 400, `-32020`},
		{"versions differ", ask("tools/list", meta), []string{v, older, "Mcp-Method", "tools/list"}, 400, `-32020`},
		{"no meta", ask("tools/list", ""), now("Mcp-Method", "tools/list"), 400, `-32602`},
		{"no capabilities", ask("tools/list", `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}`), now("Mcp-Method", "tools/list"), 400, `-32602`},
		{"later version", ask("tools/list", future), []string{v, "2099-01-01", "Mcp-Method", "tools/list"}, 400, `"supported":["2026-07-28","2025-11-25","2025-06-18"]`},
		{"ping is gone", ask("ping", meta), now("Mcp-Method", "ping"), 404, `-32601`},
		{"initialize is gone", ask("initialize", meta), now("Mcp-Method", "initialize"), 404, `-32601`},
		{"subscriptions", ask("subscriptions/listen", meta), now("Mcp-Method", "subscriptions/listen"), 404, `-32601`},
		{"unknown tool", call("nope", `{}`), now("Mcp-Method", "tools/call", "Mcp-Name", "nope"), 200, `Unknown tool: nope`},
		{"notification", `{"jsonrpc":"2.0","method":"notifications/x"}`, now(), 202, ``},

		// The versions before it.
		{"initialize", ask("initialize", `"protocolVersion":"2025-06-18"`), nil, 200, `"protocolVersion":"2025-06-18"`},
		{"initialize with an unknown version", ask("initialize", `"protocolVersion":"2024-11-05"`), nil, 200, `"protocolVersion":"2025-11-25"`},
		{"initialized", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, old, 202, ``},
		{"old ping", ask("ping", ""), old, 200, `"result":{}`},
		{"no params", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, old, 200, `"result":{}`},
		{"old list", ask("tools/list", ""), old, 200, `"inputSchema":{"type":"object"}`},
		{"old call", ask("tools/call", `"name":"echo"`), []string{v, oldest}, 200, `"structuredContent":{"args":{}`},
		{"old call, null arguments", ask("tools/call", `"name":"echo","arguments":null`), old, 200, `{"args":{}`},
		{"arguments not an object", ask("tools/call", `"name":"echo","arguments":[1]`), old, 200, `-32602`},
		{"old unknown method", ask("resources/list", ""), old, 200, `-32601`},
		{"version left out", ask("tools/list", ""), nil, 400, `-32020`},
		{"version left out of a notification", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, nil, 400, `-32020`},
		{"unknown version", ask("tools/list", ""), []string{v, "1900-01-01"}, 400, `"requested":"1900-01-01"`},

		// Neither.
		{"bad JSON", `{"jsonrpc":`, old, 400, `-32700`},
		{"several at once", `[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, old, 400, `-32600`},
		{"null", `null`, old, 400, `-32600`},
		{"null ID", `{"jsonrpc":"2.0","id":null,"method":"ping"}`, old, 400, `-32600`},
		{"fractional ID", `{"jsonrpc":"2.0","id":1.5,"method":"ping"}`, old, 400, `-32600`},
		{"object ID", `{"jsonrpc":"2.0","id":{},"method":"ping"}`, old, 400, `-32600`},
		{"a response", `{"jsonrpc":"2.0","id":1,"result":{}}`, old, 400, `-32600`},
		{"params not an object", `{"jsonrpc":"2.0","id":1,"method":"ping","params":[1]}`, old, 400, `-32602`},
		{"meta not an object", ask("tools/list", `"_meta":3`), old, 400, `-32602`},
		{"over 4 KB is fine", ask("ping", `"x":"`+strings.Repeat("a", 5000)+`"`), old, 200, `"result":{}`},
		{"over 64 KB isn't", ask("ping", `"x":"`+strings.Repeat("a", maxBody)+`"`), old, 413, `-32600`},
		{"our own site", ask("ping", ""), append([]string{"Origin", "https://trace.example"}, old...), 200, `"result":{}`},
		{"another site", ask("ping", ""), append([]string{"Origin", "https://evil.example"}, old...), 403, `error`},
		{"a hidden origin", ask("ping", ""), append([]string{"Origin", "null"}, old...), 403, `error`},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := send(newServer(new(bytes.Buffer)), "POST", c.body, c.headers...)
			got := w.Body.String()
			if w.Code != c.status || !strings.Contains(got, c.want) || c.want == "" && got != "" {
				t.Fatalf("got %d %s, want %d %s", w.Code, got, c.status, c.want)
			}
			if got != "" && !json.Valid([]byte(got)) {
				t.Fatalf("not JSON: %s", got)
			}
		})
	}
}

func TestIDComesBack(t *testing.T) {
	h := newServer(new(bytes.Buffer))
	for _, id := range []string{`7`, `-1`, `"abc"`, `12345678901234567890`} {
		w := send(h, "POST", `{"jsonrpc":"2.0","id":`+id+`,"method":"ping"}`, "MCP-Protocol-Version", older)
		if !strings.Contains(w.Body.String(), `"id":`+id) {
			t.Errorf("sent %s, got %s", id, w.Body)
		}
	}
	if w := send(h, "POST", `{`); strings.Contains(w.Body.String(), `"id"`) {
		t.Errorf("made up an ID: %s", w.Body)
	}
}

// Old clients check replies strictly, so they mustn't get the new fields.
func TestOlderRepliesHaveNoNewFields(t *testing.T) {
	h := newServer(new(bytes.Buffer))
	for _, body := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo"}}`,
	} {
		got := send(h, "POST", body, "MCP-Protocol-Version", older).Body.String()
		for _, field := range []string{"resultType", "ttlMs", "cacheScope", "_meta"} {
			if strings.Contains(got, field) {
				t.Errorf("%s has %s", got, field)
			}
		}
	}
}

func TestOtherMethodsAreRefused(t *testing.T) {
	for _, method := range []string{"GET", "DELETE", "PUT", "OPTIONS"} {
		w := send(newServer(new(bytes.Buffer)), method, "")
		if w.Code != 405 || w.Header().Get("Allow") != "POST" || w.Body.Len() > 0 {
			t.Errorf("%s: %d %v %s", method, w.Code, w.Header(), w.Body)
		}
	}
}

func TestProblemsAndFailures(t *testing.T) {
	var log bytes.Buffer
	h := newServer(&log)
	body := func(arg string) string {
		return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo","arguments":{"a":"` + arg + `"}}}`
	}

	got := send(h, "POST", body("problem"), "MCP-Protocol-Version", older).Body.String()
	if !strings.Contains(got, `"isError":true`) || !strings.Contains(got, "Try another word.") {
		t.Errorf("problem: %s", got)
	}

	got = send(h, "POST", body("secret"), "MCP-Protocol-Version", older).Body.String()
	if !strings.Contains(got, `"isError":true`) || strings.Contains(got, "hunter2") {
		t.Errorf("failure: %s", got)
	}
	if !strings.Contains(log.String(), "hunter2") {
		t.Error("the real error wasn't logged")
	}
}

func FuzzServer(f *testing.F) {
	f.Add(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo","arguments":{},`+meta+`}}`, current)
	f.Add(`{"jsonrpc":"2.0","id":null,"method":"initialize","params":null}`, "")
	f.Fuzz(func(t *testing.T, body, version string) {
		w := send(newServer(new(bytes.Buffer)), "POST", body, "MCP-Protocol-Version", version, "Mcp-Method", "tools/call", "Mcp-Name", "echo")
		if w.Body.Len() > 0 && !json.Valid(w.Body.Bytes()) {
			t.Fatalf("not JSON: %s", w.Body)
		}
	})
}
