package openapi

import (
	"go/types"
	"reflect"
	"slices"
	"strings"

	"github.com/generikvault/route/internal/project"
)

// jsonSchemas describes the default representations of both JSON packages.
// Requests and responses share the same wire contract for a given JSON version.
type jsonSchemas struct {
	names        map[schemaKey]string
	definitions  map[string]openAPISchema
	owners       map[string]schemaKey
	prefixes     []prefixRule
	v2           bool
	decoding     bool
	visited      map[schemaUse]bool
	methodSource func(*types.Func) (project.Function, error)
	codecs       map[schemaUse]*codecSchema
	codecOrder   []schemaUse
	err          error
}

type schemaKey struct {
	typ types.Type
	v2  bool
}

type schemaUse struct {
	schemaKey
	decoding bool
}

func newJSONSchemas(prefixes ...prefixRule) *jsonSchemas {
	return &jsonSchemas{
		names: make(map[schemaKey]string), definitions: make(map[string]openAPISchema),
		owners: make(map[string]schemaKey), prefixes: prefixes,
		visited: make(map[schemaUse]bool), codecs: make(map[schemaUse]*codecSchema),
	}
}

// isNullable reports whether the default JSON encoding permits null for typ.
func (s *jsonSchemas) isNullable(typ types.Type) bool {
	switch typ.Underlying().(type) {
	case *types.Pointer, *types.Interface:
		return true
	case *types.Slice, *types.Map:
		return !s.v2
	}
	return false
}

func (s *jsonSchemas) nullableSchema(typ types.Type, schema openAPISchema) openAPISchema {
	if !s.isNullable(typ) || schema.Type == "" && schema.Ref == "" && len(schema.AnyOf) == 0 {
		return schema
	}
	return openAPISchema{AnyOf: []openAPISchema{schema, {Type: "null"}}}
}

func (s *jsonSchemas) schema(typ types.Type) openAPISchema {
	if s.err != nil {
		return openAPISchema{}
	}
	typ = types.Unalias(typ)
	if pointer, ok := typ.(*types.Pointer); ok {
		return s.nullableSchema(typ, s.schema(pointer.Elem()))
	}
	if named, ok := typ.(*types.Named); ok {
		if obj := named.Obj(); obj.Pkg() != nil && obj.Pkg().Path() == "time" && obj.Name() == "Time" {
			return openAPISchema{Type: "string", Format: "date-time"}
		}
	}
	encode, decode := s.customJSONMethods(typ)
	if encode != "" || decode != "" || !s.v2 && (hasStreamingMarshaler(typ) || hasDecodeMethod(typ, "UnmarshalJSONFrom")) {
		method := encode
		if s.decoding {
			method = decode
		}
		return s.codecSchema(typ, method)
	}
	return s.defaultSchema(typ)
}

func (s *jsonSchemas) defaultSchema(typ types.Type) openAPISchema {
	if hasTextConversion(typ) {
		return openAPISchema{Type: "string"}
	}
	if named, ok := typ.(*types.Named); ok {
		// Scalars remain inline; composite definitions can refer to themselves.
		if _, basic := named.Underlying().(*types.Basic); !basic {
			key := schemaKey{typ: typ, v2: s.v2}
			name, exists := s.names[key]
			var definitionNeeded bool
			if !exists {
				var err error
				name, definitionNeeded, err = s.claimName(key)
				if err != nil {
					s.err = err
					return openAPISchema{}
				}
				s.names[key] = name
			}
			// A shared component can contain custom types. Visit its fields in
			// each direction to check their contracts even when the name is cached.
			use := schemaUse{schemaKey: key, decoding: s.decoding}
			if !s.visited[use] {
				s.visited[use] = true
				definition := s.schema(named.Underlying())
				if definitionNeeded {
					s.definitions[name] = definition
				}
			}
			return openAPISchema{Ref: "#/components/schemas/" + name}
		}
	}
	switch typ := typ.Underlying().(type) {
	case *types.Pointer:
		return s.nullableSchema(typ, s.schema(typ.Elem()))
	case *types.Basic:
		if typ.Kind() == types.UntypedNil {
			return openAPISchema{Type: "null"}
		}
		if typ.Info()&(types.IsString|types.IsBoolean|types.IsInteger|types.IsFloat) != 0 {
			return scalarSchema(typ.Kind())
		}
	case *types.Slice:
		if s.isJSONByte(typ.Elem()) {
			return s.nullableSchema(typ, openAPISchema{Type: "string", Format: "byte"})
		}
		item := s.schema(typ.Elem())
		return s.nullableSchema(typ, openAPISchema{Type: "array", Items: &item})
	case *types.Array:
		if s.v2 && s.isJSONByte(typ.Elem()) {
			return openAPISchema{Type: "string", Format: "byte"}
		}
		item := s.schema(typ.Elem())
		return openAPISchema{Type: "array", Items: &item}
	case *types.Map:
		value := s.schema(typ.Elem())
		return s.nullableSchema(typ, openAPISchema{Type: "object", AdditionalProperties: &value})
	case *types.Struct:
		return s.structSchema(typ)
	}
	return openAPISchema{}
}

func hasDecodeMethod(typ types.Type, name string) bool {
	object, _, _ := types.LookupFieldOrMethod(typ, true, nil, name)
	method, ok := object.(*types.Func)
	if !ok {
		return false
	}
	sig := method.Signature()
	if sig.Variadic() || sig.Params().Len() != 1 || sig.Results().Len() != 1 ||
		!types.Identical(sig.Results().At(0).Type(), errorType) {
		return false
	}
	param := sig.Params().At(0).Type()
	if name != "UnmarshalJSONFrom" {
		return types.Identical(param, types.NewSlice(types.Typ[types.Byte]))
	}
	pointer, ok := types.Unalias(param).(*types.Pointer)
	if !ok {
		return false
	}
	named, ok := types.Unalias(pointer.Elem()).(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "encoding/json/jsontext" &&
		named.Obj().Name() == "Decoder"
}

func (s *jsonSchemas) isJSONByte(typ types.Type) bool {
	basic, ok := typ.Underlying().(*types.Basic)
	if !ok || basic.Kind() != types.Uint8 {
		return false
	}
	encode, decode := s.customJSONMethods(typ)
	return encode == "" && decode == "" && !hasTextConversion(typ)
}

func hasTextConversion(typ types.Type) bool {
	return hasMarshalMethod(typ, "MarshalText") || hasMarshalMethod(typ, "AppendText") ||
		hasDecodeMethod(typ, "UnmarshalText")
}

func (s *jsonSchemas) customJSONMethods(typ types.Type) (encode, decode string) {
	switch {
	case s.v2 && hasStreamingMarshaler(typ):
		encode = "MarshalJSONTo"
	case hasMarshalMethod(typ, "MarshalJSON"):
		encode = "MarshalJSON"
	}
	switch {
	case s.v2 && hasDecodeMethod(typ, "UnmarshalJSONFrom"):
		decode = "UnmarshalJSONFrom"
	case hasDecodeMethod(typ, "UnmarshalJSON"):
		decode = "UnmarshalJSON"
	}
	return encode, decode
}

func hasStreamingMarshaler(typ types.Type) bool {
	obj, _, _ := types.LookupFieldOrMethod(typ, true, nil, "MarshalJSONTo")
	method, ok := obj.(*types.Func)
	if !ok {
		return false
	}
	sig := method.Signature()
	if sig.Variadic() || sig.Params().Len() != 1 || sig.Results().Len() != 1 || !types.Identical(sig.Results().At(0).Type(), errorType) {
		return false
	}
	pointer, ok := sig.Params().At(0).Type().(*types.Pointer)
	if !ok {
		return false
	}
	named, ok := pointer.Elem().(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "encoding/json/jsontext" && named.Obj().Name() == "Encoder"
}

func hasMarshalMethod(typ types.Type, name string) bool {
	// Include pointer methods because nested addressable values can use them.
	obj, _, _ := types.LookupFieldOrMethod(typ, true, nil, name)
	method, ok := obj.(*types.Func)
	if !ok {
		return false
	}
	sig := method.Signature()
	bytes := types.NewSlice(types.Typ[types.Byte])
	paramsMatch := sig.Params().Len() == 0
	if name == "AppendText" {
		paramsMatch = sig.Params().Len() == 1 && types.Identical(sig.Params().At(0).Type(), bytes)
	}
	return !sig.Variadic() && sig.TypeParams().Len() == 0 && paramsMatch &&
		sig.Results().Len() == 2 && types.Identical(sig.Results().At(0).Type(), bytes) &&
		types.Identical(sig.Results().At(1).Type(), errorType)
}

type jsonSchemaField struct {
	typ      types.Type
	depth    int
	tagged   bool
	optional bool
	quoted   bool
}

func (s *jsonSchemas) structSchema(typ *types.Struct) openAPISchema {
	fields := make(map[string][]jsonSchemaField)
	var visit func(*types.Struct, int, bool, map[*types.Struct]bool)
	visit = func(typ *types.Struct, depth int, optional bool, ancestors map[*types.Struct]bool) {
		if ancestors[typ] {
			return
		}
		ancestors[typ] = true
		defer delete(ancestors, typ)
		for i := 0; i < typ.NumFields(); i++ {
			field := typ.Field(i)
			parts := strings.Split(reflect.StructTag(typ.Tag(i)).Get("json"), ",")
			name := parts[0]
			if name == "-" {
				continue
			}
			embedded := field.Type().Underlying()
			pointer, isPointer := embedded.(*types.Pointer)
			if isPointer {
				embedded = pointer.Elem().Underlying()
			}
			if field.Embedded() && name == "" {
				if nested, ok := embedded.(*types.Struct); ok {
					visit(nested, depth+1, optional || isPointer, ancestors)
					continue
				}
			}
			_, embeddedStruct := embedded.(*types.Struct)
			if !field.Exported() && !(field.Embedded() && embeddedStruct) {
				continue
			}
			tagged := name != ""
			if name == "" {
				name = field.Name()
			}
			omitEmpty := slices.Contains(parts[1:], "omitempty")
			if s.v2 && omitEmpty && !hasTextConversion(field.Type()) {
				if basic, ok := field.Type().Underlying().(*types.Basic); ok && basic.Info()&(types.IsBoolean|types.IsInteger|types.IsFloat) != 0 {
					omitEmpty = false // JSON false and zero are not empty in v2.
				}
			}
			fields[name] = append(fields[name], jsonSchemaField{
				typ: field.Type(), depth: depth, tagged: tagged,
				optional: optional || omitEmpty || slices.Contains(parts[1:], "omitzero"),
				quoted:   slices.Contains(parts[1:], "string"),
			})
		}
	}
	visit(typ, 0, false, make(map[*types.Struct]bool))
	result := openAPISchema{Type: "object", Properties: make(map[string]openAPISchema)}
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		candidates := fields[name]
		slices.SortStableFunc(candidates, func(a, b jsonSchemaField) int {
			if a.depth != b.depth {
				return a.depth - b.depth
			}
			if a.tagged != b.tagged {
				if a.tagged {
					return -1
				}
				return 1
			}
			return 0
		})
		field := candidates[0]
		if len(candidates) > 1 && field.depth == candidates[1].depth && field.tagged == candidates[1].tagged {
			continue // encoding/json ignores ambiguous embedded fields.
		}
		schema := s.schema(field.typ)
		if field.quoted {
			typ := field.typ.Underlying()
			pointer, isPointer := typ.(*types.Pointer)
			if isPointer {
				typ = pointer.Elem().Underlying()
			}
			quotedTypes := types.IsString | types.IsBoolean | types.IsInteger | types.IsFloat
			if s.v2 {
				quotedTypes = types.IsInteger | types.IsFloat
			}
			if basic, ok := typ.(*types.Basic); ok && basic.Info()&quotedTypes != 0 {
				schema = s.nullableSchema(field.typ, openAPISchema{Type: "string"})
			}
		}
		result.Properties[name] = schema
		if !field.optional {
			result.Required = append(result.Required, name)
		}
	}
	return result
}
