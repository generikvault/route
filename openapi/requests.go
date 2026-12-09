package openapi

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
)

type requestPayload struct {
	typ types.Type
	v2  bool
}

func requestBody(providers []generator.ProviderBinding, schemas *jsonSchemas) (*openAPIRequestBody, error) {
	var body *openAPIRequestBody
	var reader string
	for _, provider := range providers {
		payload, err := providerPayload(provider)
		if err != nil {
			return nil, err
		}
		if payload.typ == nil {
			continue
		}
		if body != nil {
			return nil, fmt.Errorf("multiple JSON body providers: %s and %s", reader, provider.Function)
		}
		schemas.v2 = payload.v2
		schemas.decoding = true
		body = &openAPIRequestBody{Content: map[string]openAPIMediaType{
			"application/json": {Schema: schemas.schema(payload.typ)},
		}}
		if schemas.err != nil {
			return nil, fmt.Errorf("%s: %w", provider.Function, schemas.err)
		}
		reader = provider.Function.String()
	}
	return body, nil
}

func providerPayload(provider generator.ProviderBinding) (requestPayload, error) {
	if provider.Decl == nil || provider.Decl.Body == nil || provider.Info == nil {
		return requestPayload{}, nil
	}
	scanner := requestScanner{
		info: provider.Info, params: provider.Func.Signature().Params(),
		locals: make(map[types.Object]ast.Expr),
	}
	scanner.collectLocals(provider.Decl.Body)
	var payload requestPayload
	var err error
	ast.Inspect(provider.Decl.Body, func(node ast.Node) bool {
		if _, nested := node.(*ast.FuncLit); nested || err != nil {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		target, v2 := scanner.decode(call)
		if target == nil {
			return true
		}
		pointer, ok := scanner.info.TypeOf(target).Underlying().(*types.Pointer)
		if !ok {
			err = fmt.Errorf("%s: use a typed pointer as the JSON request decode target", provider.Function)
			return false
		}
		typ := pointer.Elem()
		params := provider.Func.Signature().TypeParams()
		if params.Len() == 1 && types.Identical(typ, params.At(0)) {
			typ = provider.Type
		}
		if payload.typ != nil && (payload.v2 != v2 || !types.Identical(payload.typ, typ)) {
			err = fmt.Errorf("%s: conflicting JSON request decode targets or versions", provider.Function)
			return false
		}
		payload = requestPayload{typ: typ, v2: v2}
		return true
	})
	return payload, err
}

type requestScanner struct {
	info   *types.Info
	params *types.Tuple
	locals map[types.Object]ast.Expr
}

// Only follow local initializers whose variables are not reassigned or addressed.
func (s requestScanner) collectLocals(body *ast.BlockStmt) {
	remember := func(names, values []ast.Expr) {
		for i, name := range names {
			if id, ok := ast.Unparen(name).(*ast.Ident); ok {
				object := s.info.ObjectOf(id)
				if s.info.Defs[id] != nil && i < len(values) {
					s.locals[object] = values[i]
				} else {
					s.locals[object] = nil
				}
			}
		}
	}
	ast.Inspect(body, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.AssignStmt:
			remember(node.Lhs, node.Rhs)
		case *ast.ValueSpec:
			names := make([]ast.Expr, len(node.Names))
			for i, name := range node.Names {
				names[i] = name
			}
			remember(names, node.Values)
		case *ast.UnaryExpr:
			if id, ok := ast.Unparen(node.X).(*ast.Ident); node.Op == token.AND && ok {
				s.locals[s.info.ObjectOf(id)] = nil
			}
		}
		return true
	})
}

func (s requestScanner) origin(expression ast.Expr) ast.Expr {
	expression = ast.Unparen(expression)
	for id, ok := expression.(*ast.Ident); ok; id, ok = expression.(*ast.Ident) {
		initial := s.locals[s.info.ObjectOf(id)]
		if initial == nil || initial.Pos() >= id.Pos() {
			break
		}
		expression = ast.Unparen(initial)
	}
	return expression
}

func (s requestScanner) decode(call *ast.CallExpr) (target ast.Expr, v2 bool) {
	switch s.function(call) {
	case "encoding/json/v2.UnmarshalRead":
		if len(call.Args) == 2 && s.isBody(call.Args[0]) {
			return call.Args[1], true
		}
	case "encoding/json/v2.UnmarshalDecode":
		if len(call.Args) == 2 && s.bodyCall(call.Args[0], "encoding/json/jsontext.NewDecoder") {
			return call.Args[1], true
		}
	case "encoding/json.Unmarshal", "encoding/json/v2.Unmarshal":
		if len(call.Args) == 2 && s.bodyCall(call.Args[0], "io.ReadAll") {
			return call.Args[1], s.function(call) == "encoding/json/v2.Unmarshal"
		}
	default:
		if selector, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && selector.Sel.Name == "Decode" &&
			len(call.Args) == 1 && s.bodyCall(selector.X, "encoding/json.NewDecoder") {
			return call.Args[0], false
		}
	}
	return nil, false
}

func (s requestScanner) function(call *ast.CallExpr) string {
	fn := project.NamedFunction(s.info, call.Fun)
	if fn == nil || fn.Pkg() == nil {
		return ""
	}
	return fn.Pkg().Path() + "." + fn.Name()
}

func (s requestScanner) bodyCall(expression ast.Expr, name string) bool {
	call, ok := s.origin(expression).(*ast.CallExpr)
	return ok && s.function(call) == name && len(call.Args) == 1 && s.isBody(call.Args[0])
}

func (s requestScanner) isBody(expression ast.Expr) bool {
	selector, ok := s.origin(expression).(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Body" {
		return false
	}
	// Match the actual net/http field, not a local object named Body.
	selection := s.info.Selections[selector]
	if selection == nil || selection.Obj().Pkg() == nil ||
		selection.Obj().Pkg().Path() != "net/http" || len(selection.Index()) != 1 {
		return false
	}
	request, ok := s.origin(selector.X).(*ast.Ident)
	if !ok {
		return false
	}
	object := s.info.ObjectOf(request)
	if _, changed := s.locals[object]; changed {
		return false
	}
	for parameter := range s.params.Variables() {
		if object == parameter {
			return true
		}
	}
	return false
}
