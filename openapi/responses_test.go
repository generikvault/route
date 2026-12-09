package openapi

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
	"gopkg.in/yaml.v3"
)

func responseTestFunction(t *testing.T, body string) project.Function {
	t.Helper()
	source := `package binding
import ("net/http"; "encoding/json"; jsonv2 "encoding/json/v2"; "encoding/json/jsontext"; "io"; "fmt")
type Problem struct { Message string ` + "`json:\"message\"`" + ` }
type StreamingJSON struct { Wrong int }
func (StreamingJSON) MarshalJSONTo(*jsontext.Encoder) error { return nil }
type CustomOutput struct { Wrong int }
func (CustomOutput) MarshalJSON() ([]byte, error) { return nil, nil }
type CustomInput struct { Wrong int }
func (*CustomInput) UnmarshalJSON([]byte) error { return nil }
type CustomStreamingInput struct { Wrong int }
func (*CustomStreamingInput) UnmarshalJSONFrom(*jsontext.Decoder) error { return nil }
type AppendedText struct { Wrong int }
func (AppendedText) AppendText(b []byte) ([]byte, error) { return b, nil }
func custom(http.ResponseWriter) {}
func mutate([]byte) {}
func ServeResult(w http.ResponseWriter, r *http.Request, run func() (any, error)) {
` + body + "\n}"
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "bindings.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: make(map[ast.Expr]types.TypeAndValue), Defs: make(map[*ast.Ident]types.Object), Uses: make(map[*ast.Ident]types.Object), Selections: make(map[*ast.SelectorExpr]*types.Selection)}
	config := types.Config{Importer: importer.Default(), DisableUnusedImportCheck: true}
	pkg, err := config.Check("example.com/binding", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	decl := file.Decls[len(file.Decls)-1].(*ast.FuncDecl)
	return project.Function{Func: pkg.Scope().Lookup("ServeResult").(*types.Func), Decl: decl, Info: info, FileSet: fset, Position: fset.Position(decl.Pos())}
}

func TestServeResultResponses(t *testing.T) {
	for _, tt := range []struct {
		name, body, status, media, schemaType string
		result                                types.Type
	}{
		{"empty 200", `return`, "200", "", "", nil},
		{"explicit 204", `w.WriteHeader(http.StatusNoContent)`, "204", "", "", nil},
		{"plain text", `w.Header().Set("Content-Type", "text/plain"); io.WriteString(w, "hello")`, "200", "text/plain", "string", nil},
		{"created JSON", `value, err := run(); if err != nil { http.Error(w, err.Error(), 500); return }; w.Header().Set("Content-Type", "application/json"); w.WriteHeader(http.StatusCreated); json.NewEncoder(w).Encode(value)`, "201", "application/json", "integer", types.Typ[types.Int]},
		{"marshal bytes", `value, err := run(); if err != nil { http.Error(w, err.Error(), 500); return }; data, _ := json.Marshal(value); w.Header().Set("Content-Type", "application/json; charset=utf-8"); w.Write(append(data, '\n'))`, "200", "application/json; charset=utf-8", "string", stringType},
		{"error", `http.Error(w, "bad", http.StatusBadRequest)`, "400", "text/plain; charset=utf-8", "string", nil},
		{"JSON null", `w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(nil)`, "200", "application/json", "null", nil},
		{"marshaled null", `data, _ := json.Marshal(nil); w.Header().Set("Content-Type", "application/json"); w.Write(data)`, "200", "application/json", "null", nil},
		{"constant aliases", `const status = http.StatusAccepted; const media = "application/json"; value, err := run(); if err != nil { http.Error(w, err.Error(), 500); return }; enc := json.NewEncoder(w); w.Header().Set("Content-Type", media); w.WriteHeader(status); enc.Encode(value)`, "202", "application/json", "boolean", types.Typ[types.Bool]},
		{"problem JSON", `w.Header().Set("Content-Type", "application/problem+json"); w.WriteHeader(http.StatusConflict); json.NewEncoder(w).Encode(Problem{Message:"duplicate"})`, "409", "application/problem+json", "", nil},
		{"nil handler", `value, err := run(); if err != nil { http.Error(w, err.Error(), 500); return }; if value == nil { w.WriteHeader(204); return }; w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(value)`, "204", "", "", nil},
		{"boxed typed nil", `value, err := run(); if err != nil { return }; if value == nil { w.WriteHeader(204); return }; w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(value)`, "200", "application/json", "", types.NewPointer(types.Typ[types.Int])},
	} {
		t.Run(tt.name, func(t *testing.T) {
			source := responseTestFunction(t, tt.body)
			schemas := newJSONSchemas()
			responses, err := serveResponses(source, tt.result, schemas)
			if err != nil {
				t.Fatal(err)
			}
			response, exists := responses[tt.status]
			count := 1
			if strings.Contains(tt.body, "http.Error(w, err.Error(), 500)") {
				count++
			}
			if !exists || len(responses) != count {
				t.Fatalf("responses = %+v, want %s and its error responses", responses, tt.status)
			}
			if tt.media == "" {
				if len(response.Content) != 0 {
					t.Fatalf("body on empty response: %+v", response)
				}
			} else {
				media, exists := response.Content[tt.media]
				matches := media.Schema.Type == tt.schemaType
				if !exists || !matches {
					t.Fatalf("unexpected content: %+v", response.Content)
				}
			}
			if tt.name == "problem JSON" {
				ref := response.Content[tt.media].Schema.Ref
				problem := schemas.definitions[strings.TrimPrefix(ref, "#/components/schemas/")]
				if problem.Properties["message"].Type != "string" {
					t.Fatalf("missing error DTO schema: %+v", problem)
				}
			}
		})
	}
}

func TestServeResultRejectsAmbiguousResponses(t *testing.T) {
	for _, tt := range []struct{ name, body, diagnostic string }{
		{"implicit type", `w.Write([]byte("hello"))`, "explicit Content-Type"},
		{"dynamic type", `w.Header().Set("Content-Type", r.Header.Get("Accept"))`, "constant string"},
		{"invalid type", `w.Header().Set("Content-Type", "json")`, "valid media type"},
		{"dynamic status", `var status int; fmt.Sscan(r.Header.Get("Status"), &status); w.WriteHeader(status)`, "constant final HTTP status"},
		{"mutated status", `status := 200; fmt.Sscan(r.Header.Get("Status"), &status); w.WriteHeader(status)`, "constant final HTTP status"},
		{"helper", `custom(w)`, "custom response helpers"},
		{"alias", `other := w; custom(other)`, "aliases"},
		{"run alias", `callback := run; callback()`, "run callback"},
		{"multiple callbacks", `run(); run()`, "at most once"},
		{"reassigned writer", `w = nil`, "must not be reassigned"},
		{"header read", `w.Header().Clone()`, "Header().Set"},
		{"defer", `defer custom(w)`, "unsupported control flow"},
		{"loop", `for { w.WriteHeader(204); break }`, "unsupported control flow"},
		{"late header", `w.WriteHeader(201); w.Header().Set("Content-Type", "application/json")`, "before WriteHeader"},
		{"late status", `w.Header().Set("Content-Type", "text/plain"); io.WriteString(w, "hi"); w.WriteHeader(201)`, "before the body"},
		{"late error", `w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(1); http.Error(w, "failed", 500)`, "before the response is committed"},
		{"raw JSON", `w.Header().Set("Content-Type", "application/json"); w.Write([]byte("{}"))`, "JSON responses require"},
		{"wrong JSON type", `w.Header().Set("Content-Type", "text/plain"); json.NewEncoder(w).Encode(1)`, "matching Content-Type"},
		{"body on 204", `w.Header().Set("Content-Type", "text/plain"); w.WriteHeader(204); io.WriteString(w, "hi")`, "does not allow"},
		{"multiple writes", `w.Header().Set("Content-Type", "text/plain"); io.WriteString(w, "hi"); io.WriteString(w, "there")`, "once"},
		{"branch metadata", `if r.Method == "GET" { w.Header().Set("Content-Type", "text/plain") }; io.WriteString(w, "hi")`, "explicit Content-Type"},
		{"mutating helper", `data, _ := json.Marshal(1); mutate(data)`, "custom helpers"},
		{"mutating bytes", `data, _ := json.Marshal(1); data[0] = '2'`, "must not be modified"},
		{"v2 marshal options", `jsonv2.Marshal(1, jsonv2.FormatNilSliceAsNull(true))`, "default encoding only"},
		{"v2 write options", `jsonv2.MarshalWrite(w, 1, jsonv2.FormatNilMapAsNull(true))`, "default encoding only"},
		{"v2 encode options", `jsonv2.MarshalEncode(jsontext.NewEncoder(w), 1, jsonv2.StringifyNumbers(true))`, "default encoding only"},
		{"v2 encoder options", `jsonv2.MarshalEncode(jsontext.NewEncoder(w, jsontext.Multiline(true)), 1)`, "default encoding only"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := serveResponses(responseTestFunction(t, tt.body), stringType, newJSONSchemas())
			if err == nil || !strings.Contains(err.Error(), tt.diagnostic) || !strings.Contains(err.Error(), "bindings.go:") {
				t.Fatalf("error = %v, want source location and %q", err, tt.diagnostic)
			}
		})
	}
}

func TestServeResultBranchResponses(t *testing.T) {
	source := responseTestFunction(t, `value, err := run()
	if err != nil {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(Problem{Message: err.Error()})
		return
	}
	if value == nil { w.WriteHeader(http.StatusNoContent); return }
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "POST" { w.WriteHeader(http.StatusCreated) }
	json.NewEncoder(w).Encode(value)`)
	responses, err := serveResponses(source, anyType, newJSONSchemas())
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"200", "201", "204", "400"} {
		if _, exists := responses[status]; !exists {
			t.Fatalf("missing %s: %+v", status, responses)
		}
	}
	if len(responses) != 4 || len(responses["204"].Content) != 0 || responses["400"].Content["application/problem+json"].Schema.Ref == "" {
		t.Fatalf("incorrect branch responses: %+v", responses)
	}

	content, err := emitDocument("test", []generator.Route{
		{Method: "GET", Path: []string{"one"}, Result: stringType},
		{Method: "POST", Path: []string{"two"}, Result: types.Typ[types.Int]},
	}, source, newJSONSchemas())
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths      map[string]map[string]openAPIOperation `yaml:"paths"`
		Components struct {
			Responses map[string]openAPIResponse `yaml:"responses"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(content, &spec); err != nil {
		t.Fatal(err)
	}
	if len(spec.Components.Responses) != 1 || spec.Components.Responses["Error400"].Description == "" {
		t.Fatalf("missing shared error response:\n%s", content)
	}
	for _, operation := range []openAPIOperation{spec.Paths["/one"]["get"], spec.Paths["/two"]["post"]} {
		if operation.Responses["400"].Ref != "#/components/responses/Error400" {
			t.Fatalf("error not referenced: %+v", operation)
		}
	}
}

func TestServeResultRequiresCallbackErrorCheck(t *testing.T) {
	for _, body := range []string{
		`value, _ := run(); w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(value)`,
		`value, _ := run(); json.Marshal(value)`,
		`value, _ := run(); if value == nil { w.WriteHeader(204) }`,
		`value, err := run(); if err != nil { fmt.Println(err) }; json.Marshal(value)`,
		`value, err := run(); if err != nil { json.Marshal(value); return }`,
	} {
		_, err := serveResponses(responseTestFunction(t, body), types.Typ[types.Int], newJSONSchemas())
		if err == nil || !strings.Contains(err.Error(), "check run's error") || !strings.Contains(err.Error(), "bindings.go:") {
			t.Fatalf("error = %v, want diagnostic for unchecked callback result", err)
		}
	}
	// The success branch may also be written explicitly instead of using an
	// early return on failure. No artificial null alternative is needed.
	source := responseTestFunction(t, `value, err := run()
	if err == nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(value)
	} else { http.Error(w, err.Error(), 500) }`)
	responses, err := serveResponses(source, types.Typ[types.Int], newJSONSchemas())
	if err != nil {
		t.Fatal(err)
	}
	if schema := responses["200"].Content["application/json"].Schema; schema.Type != "integer" || len(schema.AnyOf) != 0 {
		t.Fatalf("unexpected successful schema: %+v", schema)
	}
}

func TestServeResultMergesBodyAlternatives(t *testing.T) {
	source := responseTestFunction(t, `w.Header().Set("Content-Type", "application/json")
	if r.Method == "POST" { json.NewEncoder(w).Encode(1); return }
	json.NewEncoder(w).Encode("text")`)
	responses, err := serveResponses(source, nil, newJSONSchemas())
	if err != nil {
		t.Fatal(err)
	}
	alternatives := responses["200"].Content["application/json"].Schema.AnyOf
	if len(alternatives) != 2 || alternatives[0].Type != "integer" || alternatives[1].Type != "string" {
		t.Fatalf("lost an alternative for the same status and media type: %+v", responses)
	}
}

func TestJSONV2Responses(t *testing.T) {
	for _, body := range []string{
		`data, _ := jsonv2.Marshal(value); w.Write(append(data, '\n'))`,
		`jsonv2.MarshalWrite(w, value)`,
		`jsonv2.MarshalEncode(jsontext.NewEncoder(w), value)`,
		`enc := jsontext.NewEncoder(w); jsonv2.MarshalEncode(enc, value)`,
	} {
		t.Run(body, func(t *testing.T) {
			source := responseTestFunction(t, `value, err := run()
			if err != nil { http.Error(w, err.Error(), 500); return }
			w.Header().Set("Content-Type", "application/json")
			`+body)
			schemas := newJSONSchemas()
			responses, err := serveResponses(source, types.NewSlice(stringType), schemas)
			if err != nil {
				t.Fatal(err)
			}
			schema := responses["200"].Content["application/json"].Schema
			if schema.Type != "array" || schema.Items == nil || schema.Items.Type != "string" || len(schema.AnyOf) != 0 {
				t.Fatalf("unexpected v2 slice schema: %+v", schema)
			}
		})
	}
}

func TestServeResultRejectsMixedJSONPackages(t *testing.T) {
	for _, body := range []string{
		`if r.Method == "POST" { json.Marshal(1); return }; jsonv2.Marshal(1)`,
		`if r.Method == "POST" { jsonv2.Marshal(1); return }; json.Marshal(1)`,
		`w.Header().Set("Content-Type", "application/json");
		if r.Method == "POST" { json.NewEncoder(w).Encode(1); return };
		jsonv2.MarshalEncode(jsontext.NewEncoder(w), 1)`,
	} {
		_, err := serveResponses(responseTestFunction(t, body), nil, newJSONSchemas())
		if err == nil || !strings.Contains(err.Error(), "cannot be mixed") || !strings.Contains(err.Error(), "bindings.go:") {
			t.Fatalf("error = %v, want source location and mixed JSON package diagnostic", err)
		}
	}
}

func TestJSONCustomMethods(t *testing.T) {
	source := responseTestFunction(t, `return`)
	for _, tt := range []struct {
		name, method string
		decoding     bool
	}{
		{"CustomOutput", "MarshalJSON", false},
		{"StreamingJSON", "MarshalJSONTo", false},
		{"CustomInput", "UnmarshalJSON", true},
		{"CustomStreamingInput", "UnmarshalJSONFrom", true},
	} {
		schemas := newJSONSchemas()
		schemas.v2 = true
		schemas.decoding = tt.decoding
		schemas.schema(source.Func.Pkg().Scope().Lookup(tt.name).Type())
		if schemas.err == nil || !strings.Contains(schemas.err.Error(), "custom "+tt.method) {
			t.Errorf("%s: error %v, want custom %s error", tt.name, schemas.err, tt.method)
		}
	}
	schemas := newJSONSchemas()
	schemas.v2 = true
	schema := schemas.schema(source.Func.Pkg().Scope().Lookup("AppendedText").Type())
	if schemas.err != nil || schema.Type != "string" || schema.Ref != "" {
		t.Errorf("AppendText-only schema = %+v, error = %v; want string", schema, schemas.err)
	}
}
