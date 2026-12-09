package openapi

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/generikvault/route/internal/project"
)

func TestDelegatedJSONSchemas(t *testing.T) {
	p, err := project.New(project.Destination{PackageName: "generated", ImportPath: "example.com/generated"})
	if err != nil {
		t.Fatal(err)
	}
	sources := make(map[string]project.PackageSource)
	for path, content := range map[string]string{
		"encoding/json": `package json
			func Marshal(any) ([]byte, error)
			func Unmarshal([]byte, any) error`,
		"encoding/json/jsontext": `package jsontext
			type Encoder struct{}
			type Decoder struct{}`,
		"encoding/json/v2": `package json
			import "encoding/json/jsontext"
			func MarshalEncode(*jsontext.Encoder, any) error
			func UnmarshalDecode(*jsontext.Decoder, any) error`,
		"example.com/model": `package model
			import (
				"encoding/json"
				"encoding/json/jsontext"
				jsonv2 "encoding/json/v2"
			)
			type Record struct { Code int }
			func (r Record) MarshalJSON() ([]byte, error) {
				type wire struct { Number int }
				return json.Marshal(wire{Number: r.Code})
			}
			func (r *Record) UnmarshalJSON(data []byte) error {
				type wire struct { Number int }
				var value wire
				if err := json.Unmarshal(data, &value); err != nil { return err }
				r.Code = value.Number
				return nil
			}
			type Counter int
			func (n *Counter) UnmarshalJSON(data []byte) error {
				return json.Unmarshal(data, (*int)(n))
			}
			type Streaming int
			func (n Streaming) MarshalJSONTo(output *jsontext.Encoder) error {
				return jsonv2.MarshalEncode(output, int(n))
			}
			func (n *Streaming) UnmarshalJSONFrom(input *jsontext.Decoder) error {
				return jsonv2.UnmarshalDecode(input, (*int)(n))
			}
			type Conflict struct { Mismatch int }
			func (c Conflict) MarshalJSON() ([]byte, error) { return json.Marshal(c.Mismatch) }
			func (c *Conflict) UnmarshalJSON(data []byte) error {
				var value string
				return json.Unmarshal(data, &value)
			}
			type Envelope struct { Conflict Conflict }
			type Ambiguous bool
			func (a Ambiguous) MarshalJSON() ([]byte, error) {
				if a { return json.Marshal(true) }
				return json.Marshal("false")
			}
			type Recursive struct{}
			func (r Recursive) MarshalJSON() ([]byte, error) { return json.Marshal(r) }`,
	} {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "codec.go", content, 0)
		if err != nil {
			t.Fatal(err)
		}
		sources[path] = project.PackageSource{FileSet: fset, Files: []*ast.File{file}}
	}
	if err := p.AddSources(sources); err != nil {
		t.Fatal(err)
	}
	pkg := p.Package("example.com/model").Types()
	for _, tt := range []struct {
		name, kind, property, wantError string
		directions                      []bool
	}{
		{"Record", "object", "Number", "", []bool{false, true}},
		{"Counter", "integer", "", "", []bool{true}},
		{"Streaming", "integer", "", "", []bool{false, true}},
		{"Conflict", "integer", "", "", []bool{false}},
		{"Envelope", "", "", "different JSON schemas", []bool{false, true}},
		{"Ambiguous", "", "", "conflicting JSON payload types", []bool{false}},
		{"Recursive", "", "", "recursive custom JSON delegation", []bool{false}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			schemas := newJSONSchemas()
			schemas.v2 = true
			schemas.methodSource = p.MethodSource
			typ := pkg.Scope().Lookup(tt.name).Type()
			for _, decoding := range tt.directions {
				schemas.decoding = decoding
				schema := schemas.schema(typ)
				if tt.wantError == "" && (schema.Type != tt.kind ||
					tt.property != "" && schema.Properties[tt.property].Type != "integer") {
					t.Errorf("decoding=%t: schema = %+v, error = %v", decoding, schema, schemas.err)
				}
			}
			err := schemas.err
			if err == nil {
				err = schemas.checkCodecContracts()
			}
			if tt.wantError == "" && err != nil || tt.wantError != "" && (err == nil || !strings.Contains(err.Error(), tt.wantError)) {
				t.Fatalf("error = %v, want %q", err, tt.wantError)
			}
		})
	}
}
