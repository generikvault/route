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
	router := ast.NewIdent(file.Name("routes"))
	factory := []ast.Stmt{define(router, &ast.UnaryExpr{Op: token.AND, X: &ast.CompositeLit{Type: routerType}})}
	for _, handler := range plan.handlers {
		name := ast.NewIdent(file.Name("serve" + handler.fn.Name()))
		adapter, err := emitAdapter(file, plan, handler, name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", handler.declaration, err)
		}
		file.AST.Decls = append(file.AST.Decls, adapter)
		var wrapped ast.Expr = invoke(packageMember(file, "net/http", "http", "HandlerFunc"), name)
		for _, middleware := range plan.middleware {
			wrapped = invoke(file.Symbol(middleware), wrapped)
		}
		path := &ast.CompositeLit{Type: &ast.ArrayType{Elt: ast.NewIdent("string")}}
		for _, segment := range handler.path {
			path.Elts = append(path.Elts, literal(segment))
		}
		factory = append(factory, statement(invoke(member(router, "Register"), literal(handler.method), path,
			ast.NewIdent(strconv.FormatBool(handler.remainder)), wrapped)))
	}
	factory = append(factory, returning(router))
	file.AST.Decls = append([]ast.Decl{&ast.FuncDecl{
		Name: ast.NewIdent("Handler"),
		Type: functionType(nil, field(nil, &ast.StarExpr{X: routerType})),
		Body: block(factory...),
	}}, file.AST.Decls...)
	return file.Format(generatorName)
}

type adapterEmitter struct {
	file     *generate.File
	handler  handlerPlan
	local    func(string) string
	request  *ast.Ident
	response *ast.Ident
	ready    *ast.Ident
	args     []ast.Expr
}

func emitAdapter(file *generate.File, plan routingPlan, handler handlerPlan, name *ast.Ident) (*ast.FuncDecl, error) {
	local := file.LocalNames()
	w := ast.NewIdent(local("w"))
	e := adapterEmitter{
		file: file, handler: handler,
		local:   local,
		request: ast.NewIdent(local("r")),
		args:    make([]ast.Expr, len(handler.arguments)),
	}
	var body []ast.Stmt
	if handler.result != nil {
		resultType, err := file.Type(handler.result)
		if err != nil {
			return nil, err
		}
		e.response = ast.NewIdent(local("response"))
		body = append(body, variable(e.response, resultType))
		for _, arg := range handler.arguments {
			if arg.getter.callback {
				e.ready = ast.NewIdent(local("hasResponse"))
				body = append(body, variable(e.ready, ast.NewIdent("bool")))
				break
			}
		}
	}
	work, err := e.bind(0)
	if err != nil {
		return nil, err
	}
	run := &ast.FuncLit{Type: functionType(nil, field(nil, ast.NewIdent("error"))), Body: block(work...)}
	errName := ast.NewIdent(local("err"))
	report := func(context string, writer ast.Expr) ast.Expr {
		errArg := wrapError(file, context, errName)
		if plan.handleErr != nil {
			return invoke(file.Symbol(plan.handleErr), e.context(), writer, errArg)
		}
		return invoke(packageMember(file, "net/http", "http", "Error"), writer, invoke(member(errArg, "Error")),
			packageMember(file, "net/http", "http", "StatusInternalServerError"))
	}
	body = append(body, &ast.IfStmt{
		Init: define(errName, invoke(run)),
		Cond: binary(errName, token.NEQ, ast.NewIdent("nil")),
		Body: block(statement(report(handler.fn.FullName(), w)), returning()),
	})
	if e.response != nil {
		if e.ready != nil {
			body = append(body, &ast.IfStmt{
				Cond: &ast.UnaryExpr{Op: token.NOT, X: e.ready},
				Body: block(returning()),
			})
		} else if handler.method == "GET" {
			body = append(body, e.skipHead(returning()))
		}
		writer := ast.NewIdent(local("writer"))
		body = append(body,
			define(writer, invoke(packageMember(file, routerPackage, "router", "TrackEncoding"), w)),
			&ast.IfStmt{
				Init: define(errName, invoke(file.Symbol(plan.encoder), e.context(), writer, e.request, e.response)),
				Cond: binary(errName, token.NEQ, ast.NewIdent("nil")),
				Body: block(statement(report("encoding response for "+handler.fn.FullName(), invoke(member(writer, "ErrorWriter"))))),
			},
		)
	}
	return &ast.FuncDecl{
		Name: name,
		Type: functionType([]*ast.Field{
			field(w, packageMember(file, "net/http", "http", "ResponseWriter")),
			field(e.request, &ast.StarExpr{X: packageMember(file, "net/http", "http", "Request")}),
		}, nil),
		Body: block(body...),
	}, nil
}

func (e *adapterEmitter) context() ast.Expr {
	return invoke(member(e.request, "Context"))
}

func (e *adapterEmitter) skipHead(exit ast.Stmt) ast.Stmt {
	method := packageMember(e.file, "net/http", "http", "MethodHead")
	return &ast.IfStmt{Cond: binary(member(e.request, "Method"), token.EQL, method), Body: block(exit)}
}

func (e *adapterEmitter) bind(index int) ([]ast.Stmt, error) {
	var body []ast.Stmt
	for ; index < len(e.handler.arguments); index++ {
		arg := e.handler.arguments[index]
		switch arg.kind {
		case bindContext:
			e.args[index] = e.context()
			continue
		case bindRequest:
			e.args[index] = e.request
			continue
		}
		value := ast.NewIdent(e.local(arg.name))
		e.args[index] = value
		switch arg.kind {
		case bindRemainder:
			body = append(body, define(value, invoke(packageMember(e.file, routerPackage, "router", "RemainingPath"), e.request)))
		case bindQuery:
			query, err := e.emitQuery(value, arg.query)
			if err != nil {
				return nil, err
			}
			body = append(body, query...)
		case bindGetter:
			getterCall, err := e.getterCall(arg)
			if err != nil {
				return nil, err
			}
			if arg.getter.callback {
				nested, err := e.bind(index + 1)
				if err != nil {
					return nil, err
				}
				scope, err := e.callback(arg, value, getterCall, nested)
				return append(body, scope...), err
			}
			if arg.getter.hasError {
				failure := ast.NewIdent(e.local("err"))
				body = append(body, assign(token.DEFINE, []ast.Expr{value, failure}, getterCall),
					returnIfError(failure, wrapError(e.file, arg.getter.fn.FullName(), failure)))
			} else {
				body = append(body, define(value, getterCall))
			}
		}
	}
	return append(body, e.invokeHandler()...), nil
}

func (e *adapterEmitter) getterCall(arg argumentPlan) (*ast.CallExpr, error) {
	g := arg.getter
	function := e.file.Symbol(g.fn)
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
		}
	}
	return invoke(function, inputs...), nil
}

func (e *adapterEmitter) callback(arg argumentPlan, value *ast.Ident, getterCall *ast.CallExpr, nested []ast.Stmt) ([]ast.Stmt, error) {
	typ, err := e.file.Type(arg.typ)
	if err != nil {
		return nil, err
	}
	// Retain a handler error even if the provider discards its callback result.
	scopeErr := ast.NewIdent(e.local("scopeErr"))
	callbackErr := ast.NewIdent(e.local("callbackErr"))
	getterErr := ast.NewIdent(e.local("err"))
	capture := &ast.DeferStmt{Call: invoke(&ast.FuncLit{
		Type: functionType(nil, nil),
		Body: block(assign(token.ASSIGN, []ast.Expr{scopeErr}, callbackErr)),
	})}
	callback := &ast.FuncLit{
		Type: functionType([]*ast.Field{field(value, typ)}, field(callbackErr, ast.NewIdent("error"))),
		Body: block(append([]ast.Stmt{capture}, nested...)...),
	}
	getterCall.Args = append(getterCall.Args, callback)
	wrapped := wrapError(e.file, arg.getter.fn.FullName(), getterErr)
	bothFailed := binary(binary(scopeErr, token.NEQ, ast.NewIdent("nil")), token.LAND, &ast.UnaryExpr{
		Op: token.NOT, X: invoke(packageMember(e.file, "errors", "errors", "Is"), getterErr, scopeErr),
	})
	return []ast.Stmt{
		variable(scopeErr, ast.NewIdent("error")),
		define(getterErr, getterCall),
		&ast.IfStmt{
			Cond: binary(getterErr, token.NEQ, ast.NewIdent("nil")),
			Body: block(
				&ast.IfStmt{Cond: bothFailed, Body: block(returning(invoke(packageMember(e.file, "errors", "errors", "Join"), scopeErr, wrapped)))},
				returning(wrapped),
			),
		},
		returning(scopeErr),
	}, nil
}

func (e *adapterEmitter) invokeHandler() []ast.Stmt {
	var function ast.Expr
	args := e.args
	if e.handler.receiver {
		function, args = member(args[0], e.handler.fn.Name()), args[1:]
	} else {
		function = e.file.Symbol(e.handler.fn)
	}
	call := invoke(function, args...)
	var body []ast.Stmt
	if e.handler.method == "GET" {
		body = append(body, e.skipHead(returning(ast.NewIdent("nil"))))
	}
	exit := ast.Expr(ast.NewIdent("nil"))
	switch {
	case e.response != nil && e.handler.hasError:
		errName := ast.NewIdent(e.local("err"))
		body = append(body, variable(errName, ast.NewIdent("error")), assign(token.ASSIGN, []ast.Expr{e.response, errName}, call))
		exit = errName
	case e.response != nil:
		body = append(body, assign(token.ASSIGN, []ast.Expr{e.response}, call))
	case e.handler.hasError:
		exit = call
	default:
		body = append(body, statement(call))
	}
	if e.ready != nil {
		body = append(body, assign(token.ASSIGN, []ast.Expr{e.ready}, ast.NewIdent("true")))
	}
	return append(body, returning(exit))
}

func (e *adapterEmitter) emitQuery(value *ast.Ident, query queryPlan) ([]ast.Stmt, error) {
	typ, err := e.file.Type(query.structType)
	if err != nil {
		return nil, err
	}
	var initial ast.Stmt = variable(value, typ)
	if query.pointer {
		initial = define(value, invoke(ast.NewIdent("new"), typ))
	}
	body := []ast.Stmt{initial}
	if len(query.fields) == 0 {
		return body, nil
	}
	values := ast.NewIdent(e.local("query"))
	body = append(body, define(values, invoke(member(member(e.request, "URL"), "Query"))))
	for _, queryField := range query.fields {
		stmts, err := e.emitQueryField(value, values, queryField)
		if err != nil {
			return nil, err
		}
		body = append(body, stmts...)
	}
	return body, nil
}

func (e *adapterEmitter) emitQueryField(value, values *ast.Ident, query queryField) ([]ast.Stmt, error) {
	raw := ast.NewIdent(e.local("values"))
	count := invoke(ast.NewIdent("len"), raw)
	slot := member(value, query.field)
	message := "query field " + query.field
	body := []ast.Stmt{define(raw, &ast.IndexExpr{X: values, Index: literal(query.key)})}
	if query.slice {
		sliceType, err := e.file.Type(query.typ)
		if err != nil {
			return nil, err
		}
		i, text := ast.NewIdent(e.local("i")), ast.NewIdent(e.local("text"))
		parse, parsed, err := e.parseQueryScalar(text, query)
		if err != nil {
			return nil, err
		}
		body = append(body,
			assign(token.ASSIGN, []ast.Expr{slot}, invoke(ast.NewIdent("make"), sliceType, count)),
			&ast.RangeStmt{Key: i, Value: text, Tok: token.DEFINE, X: raw,
				Body: block(append(parse, assign(token.ASSIGN, []ast.Expr{&ast.IndexExpr{X: slot, Index: i}}, parsed))...)},
		)
		return body, nil
	}
	parse, parsed, err := e.parseQueryScalar(&ast.IndexExpr{X: raw, Index: integer(0)}, query)
	if err != nil {
		return nil, err
	}
	exactlyOne := &ast.IfStmt{
		Cond: binary(count, token.NEQ, integer(1)),
		Body: block(returning(invoke(packageMember(e.file, "fmt", "fmt", "Errorf"), literal("%s: expected 1 value, got %d"), literal(message), count))),
	}
	stmts := append([]ast.Stmt{exactlyOne}, parse...)
	if query.pointer {
		item := ast.NewIdent(e.local("item"))
		stmts = append(stmts, define(item, parsed), assign(token.ASSIGN, []ast.Expr{slot}, &ast.UnaryExpr{Op: token.AND, X: item}))
		return append(body, &ast.IfStmt{Cond: binary(count, token.NEQ, integer(0)), Body: block(stmts...)}), nil
	}
	return append(append(body, stmts...), assign(token.ASSIGN, []ast.Expr{slot}, parsed)), nil
}

func (e *adapterEmitter) parseQueryScalar(raw ast.Expr, query queryField) ([]ast.Stmt, ast.Expr, error) {
	var statements []ast.Stmt
	value := raw
	if query.kind != types.String {
		parser := "Atoi"
		if query.kind == types.Bool {
			parser = "ParseBool"
		}
		parsed, errName := ast.NewIdent(e.local("parsed")), ast.NewIdent(e.local("err"))
		statements = append(statements,
			assign(token.DEFINE, []ast.Expr{parsed, errName}, invoke(packageMember(e.file, "strconv", "strconv", parser), raw)),
			returnIfError(errName, wrapError(e.file, "query field "+query.field, errName)),
		)
		value = parsed
	}
	if !types.Identical(query.scalar, types.Typ[query.kind]) {
		typ, err := e.file.Type(query.scalar)
		if err != nil {
			return nil, nil, err
		}
		value = invoke(typ, value)
	}
	return statements, value, nil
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

func variable(name *ast.Ident, typ ast.Expr) ast.Stmt {
	return &ast.DeclStmt{Decl: &ast.GenDecl{Tok: token.VAR, Specs: []ast.Spec{&ast.ValueSpec{Names: []*ast.Ident{name}, Type: typ}}}}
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

func returnIfError(name, failure ast.Expr) ast.Stmt {
	return &ast.IfStmt{Cond: binary(name, token.NEQ, ast.NewIdent("nil")), Body: block(returning(failure))}
}

func wrapError(file *generate.File, context string, failure ast.Expr) ast.Expr {
	return invoke(packageMember(file, "fmt", "fmt", "Errorf"), literal("%s: %w"), literal(context), failure)
}

func literal(value string) *ast.BasicLit {
	return &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(value)}
}

func integer(value int) *ast.BasicLit {
	return &ast.BasicLit{Kind: token.INT, Value: strconv.Itoa(value)}
}
