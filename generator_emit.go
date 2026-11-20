package route

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strconv"

	"github.com/generikvault/route/generate"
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
		factory.Append(statement(invoke(member(router, "Register"), literal(handler.method), path,
			ast.NewIdent(strconv.FormatBool(handler.remainder != "")), adapterHandler)))
	}
	factory.Append(returning(router))
	file.AST.Decls = append([]ast.Decl{&ast.FuncDecl{
		Name: ast.NewIdent("Handler"),
		Type: functionType(nil, field(nil, &ast.StarExpr{X: routerType})),
		Body: factory.AST(),
	}}, file.AST.Decls...)
	return file.Format(generatorName)
}

type adapterEmitter struct {
	file     *generate.File
	handler  handlerPlan
	request  *ast.Ident
	response *ast.Ident
	args     []ast.Expr
}

func emitAdapter(file *generate.File, plan routingPlan, handler handlerPlan, name *ast.Ident) (*ast.FuncDecl, error) {
	body := file.NewBlock()
	w := body.Name("w")
	e := adapterEmitter{
		file: file, handler: handler,
		request: body.Name("r"),
		args:    make([]ast.Expr, len(handler.arguments)),
	}
	if handler.result != nil {
		resultType, err := file.Type(handler.result)
		if err != nil {
			return nil, err
		}
		e.response = body.Var("response", resultType)
	}
	work := body.Child()
	if err := e.bind(work, 0); err != nil {
		return nil, err
	}
	run := &ast.FuncLit{Type: functionType(nil, field(nil, ast.NewIdent("error"))), Body: work.AST()}
	workFailure := body.Child()
	workErr := workFailure.Name("err")
	if plan.handleErr != nil {
		workFailure.Append(statement(invoke(file.Symbol(plan.handleErr), e.context(), w, workErr)))
	} else {
		workFailure.Append(statement(invoke(packageMember(file, "net/http", "http", "Error"), w, invoke(member(workErr, "Error")),
			packageMember(file, "net/http", "http", "StatusInternalServerError"))))
	}
	if e.response != nil {
		workFailure.Append(returning())
	}
	body.Append(&ast.IfStmt{
		Init: define(workErr, invoke(run)),
		Cond: binary(workErr, token.NEQ, ast.NewIdent("nil")),
		Body: workFailure.AST(),
	})
	if e.response != nil {
		if handler.method == "GET" {
			body.Append(e.skipHead(returning()))
		}
		body.Append(statement(invoke(file.Symbol(plan.encoder), e.context(), w, e.request, e.response)))
	}
	return &ast.FuncDecl{
		Name: name,
		Type: functionType([]*ast.Field{
			field(w, packageMember(file, "net/http", "http", "ResponseWriter")),
			field(e.request, &ast.StarExpr{X: packageMember(file, "net/http", "http", "Request")}),
		}, nil),
		Body: body.AST(),
	}, nil
}

func (e *adapterEmitter) context() ast.Expr {
	return invoke(member(e.request, "Context"))
}

func (e *adapterEmitter) skipHead(exit ast.Stmt) ast.Stmt {
	method := packageMember(e.file, "net/http", "http", "MethodHead")
	return &ast.IfStmt{Cond: binary(member(e.request, "Method"), token.EQL, method), Body: block(exit)}
}

func (e *adapterEmitter) bind(body *generate.Block, index int) error {
	for ; index < len(e.handler.arguments); index++ {
		arg := e.handler.arguments[index]
		switch arg.kind {
		case bindContext:
			e.args[index] = e.context()
		case bindRequest:
			e.args[index] = e.request
		case bindQuery:
			value, err := e.emitQuery(body, arg.name, arg.query)
			if err != nil {
				return err
			}
			e.args[index] = value
		case bindGetter:
			getterCall, err := e.getterCall(arg)
			if err != nil {
				return err
			}
			if arg.getter.callback {
				return e.callback(body, index, arg, getterCall)
			}
			if !arg.getter.hasError {
				e.args[index] = body.Define(arg.name, getterCall)
				continue
			}
			value := body.Name(arg.name)
			e.args[index] = value
			failure := body.Name("err")
			body.Append(assign(token.DEFINE, []ast.Expr{value, failure}, getterCall),
				returnIfError(failure))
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
	typ, err := e.file.Type(arg.typ)
	if err != nil {
		return err
	}
	callbackBody := body.Child()
	value := callbackBody.Name(arg.name)
	e.args[index] = value
	if err := e.bind(callbackBody, index+1); err != nil {
		return err
	}
	callback := &ast.FuncLit{
		Type: functionType([]*ast.Field{field(value, typ)}, field(nil, ast.NewIdent("error"))),
		Body: callbackBody.AST(),
	}
	getterCall.Args = append(getterCall.Args, callback)
	body.Append(returning(getterCall))
	return nil
}

func (e *adapterEmitter) invokeHandler(body *generate.Block) {
	var function ast.Expr
	args := e.args
	if e.handler.receiver {
		function, args = member(args[0], e.handler.Func.Name()), args[1:]
	} else {
		function = e.file.Symbol(e.handler.Func)
	}
	call := invoke(function, args...)
	if e.handler.method == "GET" {
		body.Append(e.skipHead(returning(ast.NewIdent("nil"))))
	}
	exit := ast.Expr(ast.NewIdent("nil"))
	switch {
	case e.response != nil && e.handler.hasError:
		errName := body.Var("handlerErr", ast.NewIdent("error"))
		body.Append(assign(token.ASSIGN, []ast.Expr{e.response, errName}, call))
		exit = errName
	case e.response != nil:
		body.Append(assign(token.ASSIGN, []ast.Expr{e.response}, call))
	case e.handler.hasError:
		exit = call
	default:
		body.Append(statement(call))
	}
	body.Append(returning(exit))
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
		fieldBody := body.Child()
		if err := e.emitQueryField(fieldBody, value, values, queryField); err != nil {
			return nil, err
		}
		body.Append(fieldBody.AST())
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
		loop := body.Child()
		i, text := loop.Name("i"), loop.Name("text")
		parsed, err := e.parseQueryScalar(loop, text, query)
		if err != nil {
			return err
		}
		loop.Append(assign(token.ASSIGN, []ast.Expr{&ast.IndexExpr{X: slot, Index: i}}, parsed))
		body.Append(
			assign(token.ASSIGN, []ast.Expr{slot}, invoke(ast.NewIdent("make"), sliceType, count)),
			&ast.RangeStmt{Key: i, Value: text, Tok: token.DEFINE, X: raw, Body: loop.AST()},
		)
		return nil
	}

	parseBody := body
	if query.pointer {
		parseBody = body.Child()
	}
	message := "query field " + query.field
	parseBody.Append(&ast.IfStmt{
		Cond: binary(count, token.NEQ, integer(1)),
		Body: block(returning(invoke(packageMember(e.file, "fmt", "fmt", "Errorf"), literal("%s: expected 1 value, got %d"), literal(message), count))),
	})
	parsed, err := e.parseQueryScalar(parseBody, &ast.IndexExpr{X: raw, Index: integer(0)}, query)
	if err != nil {
		return err
	}
	if query.pointer {
		item := parseBody.Define("item", parsed)
		parseBody.Append(assign(token.ASSIGN, []ast.Expr{slot}, &ast.UnaryExpr{Op: token.AND, X: item}))
		body.Append(&ast.IfStmt{Cond: binary(count, token.NEQ, integer(0)), Body: parseBody.AST()})
	} else {
		body.Append(assign(token.ASSIGN, []ast.Expr{slot}, parsed))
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
		body.Append(
			assign(token.DEFINE, []ast.Expr{parsed, errName}, invoke(packageMember(e.file, "strconv", "strconv", parser), raw)),
			returnIfError(errName),
		)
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

func functionType(params []*ast.Field, result *ast.Field) *ast.FuncType {
	typ := &ast.FuncType{Params: &ast.FieldList{List: params}}
	if result != nil {
		typ.Results = &ast.FieldList{List: []*ast.Field{result}}
	}
	return typ
}

func block(statements ...ast.Stmt) *ast.BlockStmt {
	return &ast.BlockStmt{List: statements}
}

func statement(expr ast.Expr) ast.Stmt {
	return &ast.ExprStmt{X: expr}
}

func define(name *ast.Ident, value ast.Expr) ast.Stmt {
	return assign(token.DEFINE, []ast.Expr{name}, value)
}

func assign(op token.Token, lhs []ast.Expr, value ast.Expr) ast.Stmt {
	return &ast.AssignStmt{Tok: op, Lhs: lhs, Rhs: []ast.Expr{value}}
}

func returning(values ...ast.Expr) ast.Stmt {
	return &ast.ReturnStmt{Results: values}
}

func binary(left ast.Expr, op token.Token, right ast.Expr) ast.Expr {
	return &ast.BinaryExpr{X: left, Op: op, Y: right}
}

func returnIfError(failure ast.Expr) ast.Stmt {
	return &ast.IfStmt{Cond: binary(failure, token.NEQ, ast.NewIdent("nil")), Body: block(returning(failure))}
}

func literal(value string) *ast.BasicLit {
	return &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(value)}
}

func integer(value int) *ast.BasicLit {
	return &ast.BasicLit{Kind: token.INT, Value: strconv.Itoa(value)}
}
