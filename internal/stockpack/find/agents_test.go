package find

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/johnruge/trace/internal/core/mcp"
)

func call(t *testing.T, tools []mcp.Tool, name, args string) (any, string, error) {
	t.Helper()
	i := slices.IndexFunc(tools, func(tool mcp.Tool) bool { return tool.Name == name })
	if i < 0 {
		t.Fatalf("no tool %s", name)
	}
	return tools[i].Call(t.Context(), httptest.NewRequest("POST", "/mcp", nil), json.RawMessage(args))
}

func TestSearchArguments(t *testing.T) {
	for _, c := range []struct {
		args string
		want Asked // zero if it should be refused
	}{
		{`{"question":"Tesla revenue"}`, Asked{Q: "Tesla revenue", Limit: 5}},
		{`{"question":"risks","company":"AAPL","form":"10-K","from":"2025-01-01","to":"2025-12-31","limit":10}`,
			Asked{Q: "risks", Company: "AAPL", Form: "10-K", From: "2025-01-01", To: "2025-12-31", Limit: 10}},
		{`{"question":"risks","company":null}`, Asked{Q: "risks", Limit: 5}},
		{`{"question":"risks","limit":3.0}`, Asked{Q: "risks", Limit: 3}},
		{`{"question":"risks","limit":null}`, Asked{Q: "risks", Limit: 5}},
		{`{"question":"risks","limit":3.5}`, Asked{}},
		{`{"question":"risks","limit":"3"}`, Asked{}},
		{`{}`, Asked{}},
		{`{"question":"  "}`, Asked{}},
		{`{"question":7}`, Asked{}},
		{`{"question":"x","filed_after":"2025-01-01"}`, Asked{}},
		{`{"question":"` + strings.Repeat("x", 301) + `"}`, Asked{}},
		{`{"question":"x","company":"` + strings.Repeat("x", 101) + `"}`, Asked{}},
		{`{"question":"x","form":"DEF 14A"}`, Asked{}},
		{`{"question":"x","from":"last year"}`, Asked{}},
		{`{"question":"x","to":"2025-02-30"}`, Asked{}},
		{`{"question":"x","from":"2025-02-02","to":"2025-02-01"}`, Asked{}},
		{`{"question":"x","limit":0}`, Asked{}},
		{`{"question":"x","limit":11}`, Asked{}},
	} {
		var got Asked
		tools := Tools(func(_ context.Context, _ *http.Request, in Asked) (Reply, error) {
			got = in
			return Reply{}, nil
		}, nil)
		_, problem, err := call(t, tools, "search_filings", c.args)
		if err != nil || got != c.want || (problem != "") != (c.want == Asked{}) {
			t.Errorf("%.80s: got %+v, problem %q, err %v", c.args, got, problem, err)
		}
	}
}

func TestReadArguments(t *testing.T) {
	type asked struct {
		id         int64
		start, max int
	}
	for _, c := range []struct {
		args string
		want asked
	}{
		{`{"document_id":12}`, asked{12, 0, 8000}},
		{`{"document_id":12,"start":40,"max_bytes":500}`, asked{12, 40, 500}},
		{`{}`, asked{}},
		{`{"document_id":12.0,"start":40.0,"max_bytes":500.0}`, asked{12, 40, 500}},
		{`{"document_id":12.5}`, asked{}},
		{`{"document_id":99999999999999999999}`, asked{}},
		{`{"document_id":"12"}`, asked{}},
		{`{"document_id":12,"start":-1}`, asked{}},
		{`{"document_id":12,"max_bytes":499}`, asked{}},
		{`{"document_id":12,"max_bytes":20001}`, asked{}},
	} {
		var got asked
		tools := Tools(nil, func(_ context.Context, _ *http.Request, id int64, start, max int) (any, error) {
			got = asked{id, start, max}
			return nil, nil
		})
		_, problem, err := call(t, tools, "read_document", c.args)
		if err != nil || got != c.want || (problem != "") != (c.want == asked{}) {
			t.Errorf("%s: got %+v, problem %q, err %v", c.args, got, problem, err)
		}
	}
}

// Only a Problem's message may reach the agent.
func TestToolErrors(t *testing.T) {
	fails := func(err error) []mcp.Tool {
		return Tools(
			func(context.Context, *http.Request, Asked) (Reply, error) { return Reply{}, err },
			func(context.Context, *http.Request, int64, int, int) (any, error) { return nil, err })
	}
	secret := errors.New("secret")
	for name, args := range map[string]string{"search_filings": `{"question":"x"}`, "read_document": `{"document_id":1}`} {
		if _, problem, err := call(t, fails(Problem("Try later.")), name, args); problem != "Try later." || err != nil {
			t.Errorf("%s: %q, %v", name, problem, err)
		}
		if _, problem, err := call(t, fails(secret), name, args); problem != "" || err != secret {
			t.Errorf("%s: %q, %v", name, problem, err)
		}
	}
}

// Goes through the real MCP server, which also proves the schemas are valid JSON.
func TestToolsOverMCP(t *testing.T) {
	tools := Tools(func(context.Context, *http.Request, Asked) (Reply, error) {
		return Reply{Notice: Notice, Status: Complete, Results: []Result{{Kind: "passage", DocumentID: 12}}}, nil
	}, nil)
	h := mcp.New(mcp.Config{Name: "trace", Version: "1", Instructions: Instructions, Tools: tools,
		Origin: &url.URL{Scheme: "https", Host: "trace.example"}, Log: slog.New(slog.DiscardHandler)})
	for body, want := range map[string]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`:                                                                 `"document_id"`,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_filings","arguments":{"question":"x"}}}`: `"documentId":12`,
	} {
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
		r.Header.Set("MCP-Protocol-Version", "2025-11-25")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if len(Instructions) > 512 {
		t.Errorf("the instructions are %d characters; some apps keep only 512", len(Instructions))
	}
}

type schema struct {
	Ref         string            `json:"$ref"`
	Type        any               `json:"type"` // a name, or a list of them
	Description string            `json:"description"`
	Properties  map[string]schema `json:"properties"`
	Required    []string          `json:"required"`
	Items       *schema           `json:"items"`
	OneOf       []schema          `json:"oneOf"`
}

// Compares openapi.json with the Go types, so that neither can change alone.
func TestOpenAPIMatchesReply(t *testing.T) {
	var doc struct {
		OpenAPI    string                    `json:"openapi"`
		Servers    []struct{ URL string }    `json:"servers"`
		Paths      map[string]map[string]any `json:"paths"`
		Components struct{ Schemas map[string]schema }
	}
	if err := json.Unmarshal(OpenAPI("https://trace.example"), &doc); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.1.") || len(doc.Servers) != 1 || doc.Servers[0].URL != "https://trace.example" {
		t.Errorf("version %q, servers %v", doc.OpenAPI, doc.Servers)
	}
	for _, path := range []string{"/api/find", "/api/understand", "/api/documents/{id}"} {
		if doc.Paths[path]["get"] == nil {
			t.Errorf("GET %s isn't described", path)
		}
	}

	var check func(where string, typ reflect.Type, s schema)
	check = func(where string, typ reflect.Type, s schema) {
		if typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		if len(s.OneOf) > 0 { // something, or null
			s = s.OneOf[0]
		}
		if name, ok := strings.CutPrefix(s.Ref, "#/components/schemas/"); ok {
			s = doc.Components.Schemas[name]
		}
		want := map[reflect.Kind]string{reflect.Struct: "object", reflect.Slice: "array", reflect.String: "string",
			reflect.Bool: "boolean", reflect.Int: "integer", reflect.Int64: "integer"}[typ.Kind()]
		if s.Type != want {
			t.Errorf("%s is described as %v, but is %s", where, s.Type, want)
			return
		}
		switch typ.Kind() {
		case reflect.Slice:
			if s.Items == nil {
				t.Errorf("%s doesn't say what it lists", where)
				return
			}
			check(where+"[]", typ.Elem(), *s.Items)
		case reflect.Struct:
			for name := range s.Properties {
				if !slices.ContainsFunc(reflect.VisibleFields(typ), func(f reflect.StructField) bool {
					tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
					return tag == name
				}) {
					t.Errorf("%s.%s is described but doesn't exist", where, name)
				}
			}
			for _, f := range reflect.VisibleFields(typ) {
				if !f.IsExported() { // never sent
					continue
				}
				name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
				field, ok := s.Properties[name]
				if !ok || field.Description == "" {
					t.Errorf("%s.%s isn't described", where, name)
					continue
				}
				if always := options != "omitempty"; always != slices.Contains(s.Required, name) {
					t.Errorf("%s.%s: always present is %v, but the description disagrees", where, name, always)
				}
				check(where+"."+name, f.Type, field)
			}
		}
	}
	check("Reply", reflect.TypeFor[Reply](), schema{Ref: "#/components/schemas/Reply"})

	// A mistyped link would leave readers without a description.
	for _, part := range strings.Split(string(openAPI), `"$ref": "#/components/schemas/`)[1:] {
		name, _, _ := strings.Cut(part, `"`)
		if _, ok := doc.Components.Schemas[name]; !ok {
			t.Errorf("%s is used but not described", name)
		}
	}
}

func TestSiteAddressIsFilledIn(t *testing.T) {
	for name, file := range map[string][]byte{"openapi.json": OpenAPI("https://trace.example/"), "llms.txt": LLMs("https://trace.example/")} {
		if s := string(file); strings.Contains(s, "ORIGIN") || !strings.Contains(s, "https://trace.example/mcp") {
			t.Errorf("%s: the address wasn't filled in", name)
		}
	}
}
