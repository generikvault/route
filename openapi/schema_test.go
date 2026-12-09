package openapi

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/generikvault/route/internal/generator"
	"gopkg.in/yaml.v3"
)

func schemaTestPackage(t *testing.T) *types.Package {
	t.Helper()
	const source = `package response
type ID int64
type Text string
type Object struct {
	ID ID ` + "`json:\"id\"`" + `
	Name string ` + "`json:\"name,omitempty\"`" + `
	Next *Object ` + "`json:\"next,omitempty\"`" + `
	Count *int ` + "`json:\"count,string\"`" + `
	Ignored string ` + "`json:\"-\"`" + `
	hidden bool
}
type List []List
type Dictionary map[string]Dictionary
type Embedded struct { Value int; Collision string; Tagged bool }
type Other struct { Collision int; Flag string ` + "`json:\"Tagged\"`" + ` }
type Outer struct {
	*Embedded
	Other
	Value string
}
type Textual struct { Wrong int }
func (*Textual) MarshalText() ([]byte, error) { return nil, nil }
type Generic[T any] struct { Value T }
type Result struct { A Generic[int]; B Generic[string] }
type Defaults struct {
	Count int ` + "`json:\"count,omitempty\"`" + `
	Enabled bool ` + "`json:\"enabled,omitempty\"`" + `
	Zero int ` + "`json:\"zero,omitzero\"`" + `
	Label string ` + "`json:\"label,omitempty\"`" + `
	Quoted *int ` + "`json:\"quoted,string\"`" + `
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "response.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := new(types.Config).Check("example.com/response", fset, []*ast.File{file}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}

func TestJSONEncodingDefaults(t *testing.T) {
	for _, tt := range []struct {
		expression string
		value      any
		wire       [2]string
		schema     [2]string
	}{
		{"[]string", []string(nil), [2]string{"null", "[]"}, [2]string{
			"anyOf: [{type: array, items: {type: string}}, {type: 'null'}]", "type: array\nitems: {type: string}"}},
		{"map[string]int", map[string]int(nil), [2]string{"null", "{}"}, [2]string{
			"anyOf: [{type: object, additionalProperties: {type: integer}}, {type: 'null'}]", "type: object\nadditionalProperties: {type: integer}"}},
		{"[]byte", []byte(nil), [2]string{"null", `""`}, [2]string{
			"anyOf: [{type: string, format: byte}, {type: 'null'}]", "type: string\nformat: byte"}},
		{"[2]byte", [2]byte{1, 2}, [2]string{"[1,2]", `"AQI="`}, [2]string{
			"type: array\nitems: {type: integer}", "type: string\nformat: byte"}},
		{"*int", (*int)(nil), [2]string{"null", "null"}, [2]string{
			"anyOf: [{type: integer}, {type: 'null'}]", "anyOf: [{type: integer}, {type: 'null'}]"}},
	} {
		t.Run(tt.expression, func(t *testing.T) {
			value, err := types.Eval(token.NewFileSet(), nil, token.NoPos, tt.expression)
			if err != nil {
				t.Fatal(err)
			}
			for i, marshal := range []func(any) ([]byte, error){json.Marshal, func(v any) ([]byte, error) { return jsonv2.Marshal(v) }} {
				wire, err := marshal(tt.value)
				if err != nil || string(wire) != tt.wire[i] {
					t.Fatalf("v%d encoding = %s, %v; want %s", i+1, wire, err, tt.wire[i])
				}
				schemas := newJSONSchemas()
				schemas.v2 = i == 1
				got := schemas.schema(value.Type)
				var want openAPISchema
				if err := yaml.Unmarshal([]byte(tt.schema[i]), &want); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("v%d schema = %+v, want %+v", i+1, got, want)
				}
			}
		})
	}
}

func TestJSONV2StructDefaults(t *testing.T) {
	typ := schemaTestPackage(t).Scope().Lookup("Defaults").Type()
	for _, v2 := range []bool{false, true} {
		schemas := newJSONSchemas()
		schemas.v2 = v2
		ref := schemas.schema(typ)
		definition := schemas.definitions[strings.TrimPrefix(ref.Ref, "#/components/schemas/")]
		want := []string{"quoted"}
		if v2 {
			want = []string{"count", "enabled", "quoted"}
		}
		if !slices.Equal(definition.Required, want) {
			t.Errorf("v2=%t: required = %v, want %v", v2, definition.Required, want)
		}
		quoted := definition.Properties["quoted"]
		if len(quoted.AnyOf) != 2 || quoted.AnyOf[0].Type != "string" || quoted.AnyOf[1].Type != "null" {
			t.Errorf("v2=%t: unexpected quoted pointer %+v", v2, quoted)
		}
	}
}

func TestNamedSchemasKeepJSONVersionsSeparate(t *testing.T) {
	typ := schemaTestPackage(t).Scope().Lookup("List").Type()
	schemas := newJSONSchemas()
	v1 := schemas.schema(typ)
	schemas.v2 = true
	v2 := schemas.schema(typ)
	if schemas.err != nil || v1.Ref == "" || v2.Ref == "" || v1.Ref == v2.Ref {
		t.Fatalf("v1 = %+v, v2 = %+v, error = %v; want distinct components", v1, v2, schemas.err)
	}
	resolve := func(ref string) openAPISchema {
		return schemas.definitions[strings.TrimPrefix(ref, "#/components/schemas/")]
	}
	if v1Def, v2Def := resolve(v1.Ref), resolve(v2.Ref); len(v1Def.AnyOf) != 2 || v2Def.Type != "array" {
		t.Fatalf("v1 = %+v, v2 = %+v; want nullable v1 and non-nullable v2", v1Def, v2Def)
	}
}

func TestJSONResponseSchemas(t *testing.T) {
	pkg := schemaTestPackage(t)
	for _, tt := range []struct{ expression, want string }{
		{"ID", "type: integer"},
		{"Text", "type: string"},
		{"float64", "type: number"},
		{"bool", "type: boolean"},
		{"any", "{}"},
		{"*int", "anyOf: [{type: integer}, {type: 'null'}]"},
		{"[]string", "anyOf: [{type: array, items: {type: string}}, {type: 'null'}]"},
		{"[2]bool", "type: array\nitems: {type: boolean}"},
		{"[]byte", "anyOf: [{type: string, format: byte}, {type: 'null'}]"},
		{"map[string]int", "anyOf: [{type: object, additionalProperties: {type: integer}}, {type: 'null'}]"},
		{"Textual", "type: string"},
	} {
		t.Run(tt.expression, func(t *testing.T) {
			value, err := types.Eval(token.NewFileSet(), pkg, token.NoPos, tt.expression)
			if err != nil {
				t.Fatal(err)
			}
			schemas := newJSONSchemas()
			got := schemas.schema(value.Type)
			if schemas.err != nil {
				t.Fatal(schemas.err)
			}
			var want openAPISchema
			if err := yaml.Unmarshal([]byte(tt.want), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("schema = %+v, want %+v", got, want)
			}
		})
	}
}

func TestJSONStructSchemas(t *testing.T) {
	pkg := schemaTestPackage(t)
	schemas := newJSONSchemas()
	resolve := func(schema openAPISchema) openAPISchema {
		t.Helper()
		name, ok := strings.CutPrefix(schema.Ref, "#/components/schemas/")
		if !ok {
			t.Fatalf("expected component reference, got %+v", schema)
		}
		definition, ok := schemas.definitions[name]
		if !ok {
			t.Fatalf("missing component %s", name)
		}
		return definition
	}
	ref := schemas.schema(pkg.Scope().Lookup("Object").Type())
	object := resolve(ref)
	if object.Type != "object" || len(object.Properties) != 4 || !slices.Equal(object.Required, []string{"count", "id"}) {
		t.Fatalf("unexpected object schema: %+v", object)
	}
	if object.Properties["id"].Type != "integer" || object.Properties["name"].Type != "string" {
		t.Errorf("incorrect JSON field names or scalar types: %+v", object.Properties)
	}
	next := object.Properties["next"]
	if len(next.AnyOf) != 2 || next.AnyOf[0].Ref != ref.Ref || next.AnyOf[1].Type != "null" {
		t.Errorf("unexpected recursive pointer: %+v", next)
	}
	count := object.Properties["count"]
	if len(count.AnyOf) != 2 || count.AnyOf[0].Type != "string" || count.AnyOf[1].Type != "null" {
		t.Errorf("unexpected quoted pointer: %+v", count)
	}
	outer := resolve(schemas.schema(pkg.Scope().Lookup("Outer").Type()))
	if len(outer.Properties) != 2 || outer.Properties["Value"].Type != "string" || outer.Properties["Tagged"].Type != "string" || !slices.Equal(outer.Required, []string{"Tagged", "Value"}) {
		t.Errorf("unexpected embedded field selection: %+v", outer)
	}
	for _, name := range []string{"List", "Dictionary"} {
		ref := schemas.schema(pkg.Scope().Lookup(name).Type())
		definition := resolve(ref)
		if len(definition.AnyOf) != 2 {
			t.Fatalf("missing null for %s: %+v", name, definition)
		}
		collection := definition.AnyOf[0]
		item := collection.Items
		if name == "Dictionary" {
			item = collection.AdditionalProperties
		}
		if item == nil || item.Ref != ref.Ref {
			t.Errorf("unexpected recursive %s: %+v", name, definition)
		}
	}
	result := resolve(schemas.schema(pkg.Scope().Lookup("Result").Type()))
	a := resolve(result.Properties["A"])
	b := resolve(result.Properties["B"])
	if a.Properties["Value"].Type != "integer" || b.Properties["Value"].Type != "string" {
		t.Errorf("generic instantiations share a schema: %+v, %+v", a, b)
	}
}

func TestGeneratedOpenAPIResponses(t *testing.T) {
	// Exercise serialization through emitOpenAPI as well as schema inference.
	pkg := schemaTestPackage(t)
	source := responseTestFunction(t, `value, err := run()
	if err != nil { http.Error(w, err.Error(), http.StatusBadRequest); return }
	if value == nil { w.WriteHeader(http.StatusNoContent); return }
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(value)`)
	content, err := emitDocument("test", []generator.Route{
		{Method: "GET", Path: []string{"object"}, Result: pkg.Scope().Lookup("Object").Type()},
		{Method: "GET", Path: []string{"empty"}},
	}, source, newJSONSchemas())
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths      map[string]map[string]openAPIOperation `yaml:"paths"`
		Components struct {
			Schemas map[string]openAPISchema `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(content, &spec); err != nil {
		t.Fatal(err)
	}
	response := spec.Paths["/object"]["get"].Responses["200"]
	if response.Content["application/json"].Schema.Ref == "" || len(spec.Components.Schemas) != 1 {
		t.Errorf("missing JSON response or component: %s", content)
	}
	if response := spec.Paths["/empty"]["get"].Responses["204"]; response.Description == "" || len(response.Content) != 0 {
		t.Errorf("unexpected empty response: %+v", response)
	}
}
