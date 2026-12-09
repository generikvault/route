package openapi

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"reflect"
	"strings"
)

type codecSchema struct {
	schema   openAPISchema
	complete bool
}

func (s *jsonSchemas) codecSchema(typ types.Type, method string) openAPISchema {
	use := schemaUse{schemaKey: schemaKey{typ: typ, v2: s.v2}, decoding: s.decoding}
	if existing := s.codecs[use]; existing != nil {
		if !existing.complete {
			s.err = fmt.Errorf("cannot infer JSON schema for %s: recursive custom JSON delegation", typ)
		}
		return existing.schema
	}
	entry := &codecSchema{}
	s.codecs[use] = entry
	s.codecOrder = append(s.codecOrder, use)
	if method == "" {
		entry.schema = s.defaultSchema(typ)
	} else {
		payload, err := s.codecPayload(typ, method)
		if err != nil {
			s.err = fmt.Errorf("cannot infer JSON schema for %s: custom %s: %w", typ, method, err)
			return openAPISchema{}
		}
		version := s.v2
		s.v2 = payload.v2
		entry.schema = s.schema(payload.typ)
		s.v2 = version
	}
	entry.complete = true
	return entry.schema
}

func (s *jsonSchemas) codecPayload(typ types.Type, name string) (requestPayload, error) {
	object, _, _ := types.LookupFieldOrMethod(typ, true, nil, name)
	method, _ := object.(*types.Func)
	if s.methodSource == nil || method == nil {
		return requestPayload{}, fmt.Errorf("method source is unavailable")
	}
	source, err := s.methodSource(method)
	if err != nil {
		return requestPayload{}, err
	}
	if source.Decl == nil || source.Decl.Body == nil || source.Info == nil {
		return requestPayload{}, fmt.Errorf("method source is unavailable")
	}
	scanner := requestScanner{
		info: source.Info, params: source.Func.Signature().Params(),
		locals: make(map[types.Object]ast.Expr),
	}
	scanner.collectLocals(source.Decl.Body)
	var calls []*ast.CallExpr
	var earlyReturns []ast.Stmt
	var inputUses int
	var invalid bool
	ast.PreorderStack(source.Decl.Body, nil, func(node ast.Node, stack []ast.Node) bool {
		if invalid {
			return false
		}
		switch node := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			if s.decoding {
				earlyReturns = append(earlyReturns, node)
			} else {
				if len(node.Results) != 1 {
					invalid = true
				} else if call, ok := ast.Unparen(node.Results[0]).(*ast.CallExpr); ok {
					calls = append(calls, call)
				} else {
					invalid = true
				}
			}
		case *ast.CallExpr:
			if s.decoding {
				switch scanner.function(node) {
				case "encoding/json.Unmarshal", "encoding/json/v2.Unmarshal", "encoding/json/v2.UnmarshalDecode":
					if directDecodeCall(stack) {
						calls = append(calls, node)
					} else {
						invalid = true
					}
				}
			}
		case *ast.Ident:
			if scanner.params.Len() == 1 && scanner.info.Uses[node] == scanner.params.At(0) {
				inputUses++
			}
		case *ast.GoStmt, *ast.DeferStmt:
			invalid = true
			return false
		case *ast.BranchStmt:
			invalid = node.Tok == token.GOTO
		}
		return !invalid
	})
	if invalid || len(calls) == 0 || s.decoding && len(calls) != 1 ||
		scanner.params.Len() == 1 && inputUses != 1 {
		return requestPayload{}, fmt.Errorf("%s: expected direct JSON delegation to one payload", source)
	}
	if s.decoding {
		for _, returned := range earlyReturns {
			if returned.End() < calls[0].Pos() {
				return requestPayload{}, fmt.Errorf("%s: expected JSON delegation before returning", source)
			}
		}
	}
	var result requestPayload
	for _, call := range calls {
		payload := scanner.delegatedPayload(call, name)
		if payload.typ == nil {
			return requestPayload{}, fmt.Errorf("%s: expected a direct JSON call with a concrete payload", source)
		}
		if result.typ != nil && (result.v2 != payload.v2 || !types.Identical(result.typ, payload.typ)) {
			return requestPayload{}, fmt.Errorf("%s: conflicting JSON payload types or versions", source)
		}
		result = payload
	}
	return result, nil
}

// Decoding must be an unconditional operation, not a call inside a branch or
// another expression. An if initializer runs before the condition is checked.
func directDecodeCall(stack []ast.Node) bool {
	if len(stack) < 2 {
		return false
	}
	parent := stack[len(stack)-1]
	switch parent.(type) {
	case *ast.AssignStmt, *ast.ExprStmt, *ast.ReturnStmt:
		if len(stack) == 2 {
			return true
		}
		if len(stack) == 3 {
			branch, ok := stack[1].(*ast.IfStmt)
			return ok && branch.Init == parent
		}
	}
	return false
}

func (s requestScanner) delegatedPayload(call *ast.CallExpr, method string) requestPayload {
	function := s.function(call)
	v2 := strings.HasPrefix(function, "encoding/json/v2.")
	switch method {
	case "MarshalJSON":
		if len(call.Args) == 1 && (function == "encoding/json.Marshal" || function == "encoding/json/v2.Marshal") {
			return s.encodedPayload(call.Args[0], v2)
		}
	case "MarshalJSONTo":
		if len(call.Args) == 2 && function == "encoding/json/v2.MarshalEncode" && s.isCodecInput(call.Args[0]) {
			return s.encodedPayload(call.Args[1], true)
		}
	case "UnmarshalJSON", "UnmarshalJSONFrom":
		if len(call.Args) != 2 || !s.isCodecInput(call.Args[0]) {
			break
		}
		buffer := function == "encoding/json.Unmarshal" || function == "encoding/json/v2.Unmarshal"
		stream := function == "encoding/json/v2.UnmarshalDecode"
		if method == "UnmarshalJSON" && buffer || method == "UnmarshalJSONFrom" && stream {
			if pointer, ok := s.info.TypeOf(call.Args[1]).Underlying().(*types.Pointer); ok {
				return concretePayload(pointer.Elem(), v2)
			}
		}
	}
	return requestPayload{}
}

func (s requestScanner) encodedPayload(expression ast.Expr, v2 bool) requestPayload {
	if address, ok := ast.Unparen(expression).(*ast.UnaryExpr); ok && address.Op == token.AND {
		// Taking an address produces a non-nil pointer; JSON encodes its value.
		expression = address.X
	}
	return concretePayload(s.info.TypeOf(expression), v2)
}

func concretePayload(typ types.Type, v2 bool) requestPayload {
	if typ == nil || types.IsInterface(typ) {
		return requestPayload{}
	}
	// A method-local wire declaration is an implementation detail. Inline its
	// shape rather than giving it a package-wide component name.
	if named, ok := types.Unalias(typ).(*types.Named); ok {
		object := named.Obj()
		if object.Pkg() != nil && object.Parent() != nil && object.Parent() != object.Pkg().Scope() {
			typ = named.Underlying()
		}
	}
	return requestPayload{typ: typ, v2: v2}
}

func (s requestScanner) isCodecInput(expression ast.Expr) bool {
	id, ok := ast.Unparen(expression).(*ast.Ident)
	if !ok {
		return false
	}
	param := s.params.At(0)
	_, changed := s.locals[param]
	return !changed && s.info.ObjectOf(id) == param
}

func (s *jsonSchemas) checkCodecContracts() error {
	for _, output := range s.codecOrder {
		if output.decoding {
			continue
		}
		for _, input := range s.codecOrder {
			if input.decoding && sameSchemaType(output.typ, input.typ) &&
				!s.sameWireSchema(s.codecs[output].schema, s.codecs[input].schema) {
				return fmt.Errorf("%s has different JSON schemas for encoding and decoding", output.typ)
			}
		}
	}
	return nil
}

func (s *jsonSchemas) sameWireSchema(a, b openAPISchema) bool {
	seen := make(map[[2]string]bool)
	var equal func(a, b openAPISchema) bool
	equal = func(a, b openAPISchema) bool {
		if reflect.DeepEqual(a, b) {
			return true
		}
		if a.Ref != "" || b.Ref != "" {
			pair := [2]string{a.Ref, b.Ref}
			if a.Ref != "" && b.Ref != "" {
				if seen[pair] {
					return true
				}
				seen[pair] = true
			}
			if a.Ref != "" {
				a = s.definitions[strings.TrimPrefix(a.Ref, "#/components/schemas/")]
			}
			if b.Ref != "" {
				b = s.definitions[strings.TrimPrefix(b.Ref, "#/components/schemas/")]
			}
			return equal(a, b)
		}
		if len(a.Properties) != len(b.Properties) || len(a.AnyOf) != len(b.AnyOf) {
			return false
		}
		for name, prop := range a.Properties {
			if other, ok := b.Properties[name]; !ok || !equal(prop, other) {
				return false
			}
		}
		for i, variant := range a.AnyOf {
			if !equal(variant, b.AnyOf[i]) {
				return false
			}
		}
		for _, pair := range [][2]*openAPISchema{{a.Items, b.Items}, {a.AdditionalProperties, b.AdditionalProperties}} {
			if (pair[0] == nil) != (pair[1] == nil) || pair[0] != nil && !equal(*pair[0], *pair[1]) {
				return false
			}
		}
		a.Properties, b.Properties = nil, nil
		a.AnyOf, b.AnyOf = nil, nil
		a.Items, b.Items = nil, nil
		a.AdditionalProperties, b.AdditionalProperties = nil, nil
		return reflect.DeepEqual(a, b)
	}
	return equal(a, b)
}
