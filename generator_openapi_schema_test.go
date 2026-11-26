package route

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"reflect"
	"slices"
	"strings"
	"testing"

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
type JSON struct { Wrong int }
func (JSON) MarshalJSON() ([]byte, error) { return nil, nil }
type Textual struct { Wrong int }
func (*Textual) MarshalText() ([]byte, error) { return nil, nil }
type Generic[T any] struct { Value T }
type Result struct { A Generic[int]; B Generic[string] }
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
		{"JSON", "{}"},
		{"Textual", "type: string"},
	} {
		t.Run(tt.expression, func(t *testing.T) {
			value, err := types.Eval(token.NewFileSet(), pkg, token.NoPos, tt.expression)
			if err != nil {
				t.Fatal(err)
			}
			got := newJSONSchemas().schema(value.Type)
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
	content, err := emitOpenAPI("test", routingPlan{serveResult: source.Func, serveSource: source, handlers: []handlerPlan{
		{method: "GET", path: []string{"object"}, result: pkg.Scope().Lookup("Object").Type()},
		{method: "GET", path: []string{"empty"}},
	}})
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
