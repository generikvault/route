package generator

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strconv"

	"github.com/generikvault/route/internal/generate"
)

func emitRoutes(file *generate.File, plan routingPlan) ([]byte, error) {
	routerType := packageMember(file, routerPackage, "router", "Router")
	factory := file.NewBlock()
	router := factory.Define("routes", &ast.UnaryExpr{Op: token.AND, X: &ast.CompositeLit{Type: routerType}})
	for _, handler := range plan.handlers {
		name := ast.NewIdent(file.Name("serve" + handler.Func.Name()))
		adapter, err := emitAdapter(file, plan, handler, name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", handler.Function, err)
		}
		file.AST.Decls = append(file.AST.Decls, adapter)
		adapterHandler := invoke(packageMember(file, "net/http", "http", "HandlerFunc"), name)
		path := &ast.CompositeLit{Type: &ast.ArrayType{Elt: ast.NewIdent("string")}}
		for _, segment := range handler.path {
			path.Elts = append(path.Elts, literal(segment))
		}
		factory.Call(invoke(member(router, "Register"), literal(handler.method), path,
			ast.NewIdent(strconv.FormatBool(handler.remainder != "")), adapterHandler))
	}
	factory.Return(router)
	file.AST.Decls = append([]ast.Decl{&ast.FuncDecl{
		Name: ast.NewIdent("Handler"),
		Type: functionType(nil, field(nil, &ast.StarExpr{X: routerType})),
		Body: factory.AST(),
	}}, file.AST.Decls...)
	return file.Format(generatorName)
}

type adapterEmitter struct {
	file          *generate.File
	handler       handlerPlan
	request       *ast.Ident
	response      *ast.Ident
	values        []ast.Expr
	returnsResult bool
}

func emitAdapter(file *generate.File, plan routingPlan, handler handlerPlan, name *ast.Ident) (*ast.FuncDecl, error) {
	body := file.NewBlock()
	w := body.Name("w")
	e := adapterEmitter{
		file: file, handler: handler,
		request:       body.Name("r"),
		values:        make([]ast.Expr, len(handler.bindings)),
		returnsResult: plan.serveResult != nil,
	}
	var results []*ast.Field
	if e.returnsResult {
		results = append(results, field(nil, ast.NewIdent("any")))
	}
	results = append(results, field(nil, ast.NewIdent("error")))
	run, work := body.FuncLit(functionType(nil, results...))
	if err := e.bind(work, 0); err != nil {
		return nil, err
	}
	if e.returnsResult {
		body.Call(invoke(file.Symbol(plan.serveResult), w, e.request, run))
	} else {
		workFailure, workErr := body.IfDefine("err", invoke(run), hasError)
		workFailure.Call(invoke(packageMember(file, "net/http", "http", "Error"), w, invoke(member(workErr, "Error")),
			packageMember(file, "net/http", "http", "StatusInternalServerError")))
	}
	return &ast.FuncDecl{
		Name: name,
		Type: functionType([]*ast.Field{
			field(w, packageMember(file, "net/http", "http", "ResponseWriter")),
			field(e.request, &ast.StarExpr{X: packageMember(file, "net/http", "http", "Request")}),
		}),
		Body: body.AST(),
	}, nil
}

func (e *adapterEmitter) context() ast.Expr {
	return invoke(member(e.request, "Context"))
}

func (e *adapterEmitter) returnWithoutResult(body *generate.Block, failure ast.Expr) {
	if e.returnsResult {
		body.Return(ast.NewIdent("nil"), failure)
	} else {
		body.Return(failure)
	}
}

func (e *adapterEmitter) bind(body *generate.Block, index int) error {
	for ; index < len(e.handler.bindings); index++ {
		arg := e.handler.bindings[index]
		switch arg.kind {
		case bindContext:
			e.values[index] = e.context()
		case bindRequest:
			e.values[index] = e.request
		case bindQuery:
			value, err := e.emitQuery(body, arg.name, arg.query)
			if err != nil {
				return err
			}
			e.values[index] = value
		case bindGetter:
			getterCall, err := e.getterCall(arg)
			if err != nil {
				return err
			}
			if arg.getter.callback {
				return e.callback(body, index, arg, getterCall)
			}
			if !arg.getter.hasError {
				e.values[index] = body.Define(arg.name, getterCall)
				continue
			}
			value := body.Name(arg.name)
			e.values[index] = value
			failure := body.Name("err")
			body.Assign(token.DEFINE, []ast.Expr{value, failure}, getterCall)
			e.returnWithoutResult(body.If(hasError(failure)), failure)
		}
	}
	e.invokeHandler(body)
	return nil
}

func (e *adapterEmitter) getterCall(arg argumentPlan) (*ast.CallExpr, error) {
	g := arg.getter
	function := e.file.Symbol(g.Func)
	if g.generic {
		typ, err := e.file.Type(arg.typ)
		if err != nil {
			return nil, err
		}
		function = &ast.IndexExpr{X: function, Index: typ}
	}
	var inputs []ast.Expr
	for i, input := range g.inputs {
		switch input {
		case bindGetter:
			inputs = append(inputs, e.values[arg.inputs[i]])
		case bindContext:
			inputs = append(inputs, e.context())
		case bindRequest:
			inputs = append(inputs, e.request)
		case bindPathValue:
			inputs = append(inputs, invoke(packageMember(e.file, routerPackage, "router", "PathValue"), e.request, integer(arg.variables[i])))
		case bindRemainingPath:
			inputs = append(inputs, invoke(packageMember(e.file, routerPackage, "router", "RemainingPath"), e.request))
		}
	}
	return invoke(function, inputs...), nil
}

func (e *adapterEmitter) callback(body *generate.Block, index int, arg argumentPlan, getterCall *ast.CallExpr) error {
	if e.returnsResult && e.handler.result != nil {
		resultType, err := e.file.Type(e.handler.result)
		if err != nil {
			return err
		}
		e.response = body.Var("response", resultType)
	}
	typ, err := e.file.Type(arg.typ)
	if err != nil {
		return err
	}
	signature := functionType(nil, field(nil, ast.NewIdent("error")))
	callback, callbackBody := body.FuncLit(signature)
	value := callbackBody.Name(arg.name)
	signature.Params.List = []*ast.Field{field(value, typ)}
	e.values[index] = value
	nested := *e
	nested.returnsResult = false
	if err := nested.bind(callbackBody, index+1); err != nil {
		return err
	}
	getterCall.Args = append(getterCall.Args, callback)
	if e.returnsResult && e.response != nil {
		failure, errName := body.IfDefine("err", getterCall, hasError)
		e.returnWithoutResult(failure, errName)
		body.Return(e.response, ast.NewIdent("nil"))
	} else {
		e.returnWithoutResult(body, getterCall)
	}
	return nil
}

func (e *adapterEmitter) invokeHandler(body *generate.Block) {
	var function ast.Expr
	args := make([]ast.Expr, len(e.handler.arguments))
	for i, argument := range e.handler.arguments {
		args[i] = e.values[argument.index]
	}
	if e.handler.receiver {
		function, args = member(args[0], e.handler.Func.Name()), args[1:]
	} else {
		function = e.file.Symbol(e.handler.Func)
	}
	call := invoke(function, args...)
	if e.returnsResult && e.handler.result != nil {
		if e.handler.hasError {
			value, failure := body.Name("response"), body.Name("err")
			body.Assign(token.DEFINE, []ast.Expr{value, failure}, call)
			e.returnWithoutResult(body.If(hasError(failure)), failure)
			body.Return(value, ast.NewIdent("nil"))
		} else {
			body.Return(call, ast.NewIdent("nil"))
		}
		return
	}
	exit := ast.Expr(ast.NewIdent("nil"))
	switch {
	case e.response != nil && e.handler.hasError:
		errName := body.Var("handlerErr", ast.NewIdent("error"))
		body.Assign(token.ASSIGN, []ast.Expr{e.response, errName}, call)
		exit = errName
	case e.response != nil:
		body.Assign(token.ASSIGN, []ast.Expr{e.response}, call)
	case e.handler.hasError:
		exit = call
	default:
		body.Call(call)
	}
	e.returnWithoutResult(body, exit)
}

func (e *adapterEmitter) emitQuery(body *generate.Block, name string, query queryPlan) (*ast.Ident, error) {
	typ, err := e.file.Type(query.structType)
	if err != nil {
		return nil, err
	}
	var value *ast.Ident
	if query.pointer {
		value = body.Define(name, invoke(ast.NewIdent("new"), typ))
	} else {
		value = body.Var(name, typ)
	}
	if len(query.fields) == 0 {
		return value, nil
	}
	values := body.Define("query", invoke(member(member(e.request, "URL"), "Query")))
	for _, queryField := range query.fields {
		if err := e.emitQueryField(body.Block(), value, values, queryField); err != nil {
			return nil, err
		}
	}
	return value, nil
}

func (e *adapterEmitter) emitQueryField(body *generate.Block, value, values *ast.Ident, query queryField) error {
	raw := body.Define("values", &ast.IndexExpr{X: values, Index: literal(query.key)})
	count := invoke(ast.NewIdent("len"), raw)
	slot := member(value, query.field)
	if query.slice {
		sliceType, err := e.file.Type(query.typ)
		if err != nil {
			return err
		}
		body.Assign(token.ASSIGN, []ast.Expr{slot}, invoke(ast.NewIdent("make"), sliceType, count))
		loop, i, text := body.Range(raw, "i", "text")
		parsed, err := e.parseQueryScalar(loop, text, query)
		if err != nil {
			return err
		}
		loop.Assign(token.ASSIGN, []ast.Expr{&ast.IndexExpr{X: slot, Index: i}}, parsed)
		return nil
	}

	parseBody := body
	if query.pointer {
		parseBody = body.If(binary(count, token.NEQ, integer(0)))
	}
	message := "query field " + query.field
	invalidCount := parseBody.If(binary(count, token.NEQ, integer(1)))
	e.returnWithoutResult(invalidCount, invoke(packageMember(e.file, "fmt", "fmt", "Errorf"), literal("%s: expected 1 value, got %d"), literal(message), count))
	parsed, err := e.parseQueryScalar(parseBody, &ast.IndexExpr{X: raw, Index: integer(0)}, query)
	if err != nil {
		return err
	}
	if query.pointer {
		item := parseBody.Define("item", parsed)
		parseBody.Assign(token.ASSIGN, []ast.Expr{slot}, &ast.UnaryExpr{Op: token.AND, X: item})
	} else {
		body.Assign(token.ASSIGN, []ast.Expr{slot}, parsed)
	}
	return nil
}

func (e *adapterEmitter) parseQueryScalar(body *generate.Block, raw ast.Expr, query queryField) (ast.Expr, error) {
	value := raw
	if query.kind != types.String {
		parser := "Atoi"
		if query.kind == types.Bool {
			parser = "ParseBool"
		}
		parsed, errName := body.Name("parsed"), body.Name("err")
		body.Assign(token.DEFINE, []ast.Expr{parsed, errName}, invoke(packageMember(e.file, "strconv", "strconv", parser), raw))
		e.returnWithoutResult(body.If(hasError(errName)), errName)
		value = parsed
	}
	if !types.Identical(query.scalar, types.Typ[query.kind]) {
		typ, err := e.file.Type(query.scalar)
		if err != nil {
			return nil, err
		}
		value = invoke(typ, value)
	}
	return value, nil
}

func packageMember(file *generate.File, path, name, symbol string) ast.Expr {
	return member(ast.NewIdent(file.Import(path, name)), symbol)
}

func member(expr ast.Expr, name string) *ast.SelectorExpr {
	return &ast.SelectorExpr{X: expr, Sel: ast.NewIdent(name)}
}

func invoke(fun ast.Expr, args ...ast.Expr) *ast.CallExpr {
	return &ast.CallExpr{Fun: fun, Args: args}
}

func field(name *ast.Ident, typ ast.Expr) *ast.Field {
	f := &ast.Field{Type: typ}
	if name != nil {
		f.Names = []*ast.Ident{name}
	}
	return f
}

func functionType(params []*ast.Field, results ...*ast.Field) *ast.FuncType {
	typ := &ast.FuncType{Params: &ast.FieldList{List: params}}
	if len(results) != 0 {
		typ.Results = &ast.FieldList{List: results}
	}
	return typ
}

func binary(left ast.Expr, op token.Token, right ast.Expr) ast.Expr {
	return &ast.BinaryExpr{X: left, Op: op, Y: right}
}

func hasError(failure ast.Expr) ast.Expr {
	return binary(failure, token.NEQ, ast.NewIdent("nil"))
}

func literal(value string) *ast.BasicLit {
	return &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(value)}
}

func integer(value int) *ast.BasicLit {
	return &ast.BasicLit{Kind: token.INT, Value: strconv.Itoa(value)}
}
