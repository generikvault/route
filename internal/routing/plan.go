package routing

import (
	"fmt"
	"go/types"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ettle/strcase"
	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
)

type routingTypes struct {
	context, request, writer types.Type
}

type bindingKind uint8

const (
	bindGetter bindingKind = iota
	bindContext
	bindRequest
	bindPathValue
	bindRemainingPath
	bindQuery
	bindCallback
	bindHandlerArgument
)

type argumentPlan struct {
	index            int
	kind             bindingKind
	name             string
	typ              types.Type
	getter           getterPlan
	variables        map[int]int
	inputs           map[int]int
	query            queryPlan
	constructorIndex int
}

type handlerPlan struct {
	project.Function
	method     string
	path       []string
	pathParams []generator.PathParameter
	remainder  string
	receiver   bool
	arguments  []argumentPlan
	bindings   []argumentPlan
	result     types.Type
	hasError   bool
}

type routingPlan struct {
	handlers    []handlerPlan
	serveResult project.Function
	constructor []handlerArgument
}

type handlerArgument struct {
	runtimeType reflect.Type
	typ         types.Type
}

func matchHandlerArgument(arguments []handlerArgument, typ types.Type) int {
	index := slices.IndexFunc(arguments, func(argument handlerArgument) bool {
		return matchesRuntimeType(typ, argument.runtimeType)
	})
	if index >= 0 && arguments[index].typ == nil {
		arguments[index].typ = typ
	}
	return index
}

var (
	errorType  = types.Universe.Lookup("error").Type()
	anyType    = types.Universe.Lookup("any").Type()
	stringType = types.Typ[types.String]
)

func loadRoutingTypes(p *project.Project) routingTypes {
	contextScope := p.Package("context").Types().Scope()
	httpScope := p.Package("net/http").Types().Scope()
	return routingTypes{
		context: contextScope.Lookup("Context").Type(),
		request: types.NewPointer(httpScope.Lookup("Request").Type()),
		writer:  httpScope.Lookup("ResponseWriter").Type(),
	}
}

func planHandlers(declarations []project.Function, source routingTypes, bindings bindingPlan, cfg *Compiler) (routingPlan, error) {
	plan := routingPlan{
		handlers:    make([]handlerPlan, 0, len(declarations)),
		serveResult: bindings.serveResult,
		constructor: make([]handlerArgument, len(cfg.handlerArguments)),
	}
	for i, typ := range cfg.handlerArguments {
		plan.constructor[i].runtimeType = typ
	}
	paths := make(map[string]project.Function, len(declarations))
	used := make(map[string]bool, len(cfg.queryNames))
	for _, decl := range declarations {
		if !decl.Func.Exported() {
			continue
		}
		method := httpMethod(decl.Func.Name())
		if method == "" {
			continue
		}
		handler, err := planHandler(decl, method, source, bindings.getters, cfg, used, plan.constructor)
		if err != nil {
			return plan, err
		}
		if err := handler.checkProviderPrefixes(cfg.providerPrefixes); err != nil {
			return plan, fmt.Errorf("%s: %w", decl, err)
		}
		if handler.result != nil && plan.serveResult.Func == nil {
			return plan, fmt.Errorf("%s: value-returning handler requires a ServeResult in a binding package", decl)
		}
		key := fmt.Sprintf("%s %q %t", method, handler.path, handler.remainder != "")
		if existing, ok := paths[key]; ok {
			segments := slices.Clone(handler.path)
			for i, segment := range segments {
				if segment == "" {
					segments[i] = "<value>"
				}
			}
			if handler.remainder != "" {
				segments = append(segments, "{"+handler.remainder+"...}")
			}
			return plan, fmt.Errorf("duplicate %s /%s: %s and %s", method, strings.Join(segments, "/"), existing, decl)
		}
		paths[key] = decl
		plan.handlers = append(plan.handlers, handler)
	}
	if len(plan.handlers) == 0 {
		return plan, fmt.Errorf("no exported HTTP-prefixed handlers found in the resolved sources")
	}
	for _, argument := range plan.constructor {
		if argument.typ == nil {
			return plan, fmt.Errorf("HandlerArgument for type %s did not match a handler argument, receiver, or provider dependency", argument.runtimeType)
		}
	}
	var unused []string
	for name := range cfg.queryNames {
		if !used[name] {
			unused = append(unused, name)
		}
	}
	if len(unused) != 0 {
		slices.Sort(unused)
		return plan, fmt.Errorf("configured bindings did not match handler arguments: %s", strings.Join(unused, ", "))
	}
	return plan, nil
}

func httpMethod(name string) string {
	methods := [...]string{http.MethodConnect, http.MethodDelete, http.MethodGet, http.MethodHead,
		http.MethodOptions, http.MethodPatch, http.MethodPost, http.MethodPut, http.MethodTrace}
	for _, method := range methods {
		for _, prefix := range []string{method, method[:1] + strings.ToLower(method[1:])} {
			if rest, found := strings.CutPrefix(name, prefix); found {
				next, _ := utf8.DecodeRuneInString(rest)
				if rest == "" || unicode.IsUpper(next) || unicode.IsDigit(next) || next == '_' {
					return method
				}
			}
		}
	}
	return ""
}

func planHandler(decl project.Function, method string, source routingTypes, getters []getterPlan, cfg *Compiler, used map[string]bool, constructor []handlerArgument) (handlerPlan, error) {
	handler := handlerPlan{Function: decl, method: method, arguments: make([]argumentPlan, 0, decl.Func.Signature().Params().Len()+1)}
	sig := decl.Func.Signature()
	if sig.Variadic() || sig.TypeParams().Len() != 0 || sig.RecvTypeParams().Len() != 0 {
		return handler, fmt.Errorf("%s: variadic or generic handlers are unsupported", decl)
	}
	results := sig.Results()
	if results.Len() != 0 {
		handler.hasError = types.Identical(results.At(results.Len()-1).Type(), errorType)
		count := results.Len()
		if handler.hasError {
			count--
		}
		if count > 1 {
			return handler, fmt.Errorf("%s: expected at most one response value and an optional final error", decl)
		}
		if count == 1 {
			handler.result = results.At(0).Type()
		}
	}
	params := make([]*types.Var, 0, sig.Params().Len()+1)
	if recv := sig.Recv(); recv != nil {
		handler.receiver = true
		params = append(params, recv)
	}
	for v := range sig.Params().Variables() {
		params = append(params, v)
	}
	for i, param := range params {
		name, typ := param.Name(), param.Type()
		argument := argumentPlan{name: name, typ: typ}
		switch {
		case types.Identical(typ, source.context):
			argument.kind = bindContext
		case types.Identical(typ, source.request):
			argument.kind = bindRequest
		default:
			if index := matchHandlerArgument(constructor, typ); index >= 0 {
				argument.kind = bindHandlerArgument
				argument.constructorIndex = index
				break
			}
			query := cfg.queryNames[name]
			if handler.receiver && i == 0 {
				query = false
				if name == "" || name == "_" {
					name = "receiver"
				}
			}
			if name == "" || name == "_" {
				return handler, fmt.Errorf("%s: argument %d (%s) must be named", decl, i+1, typ)
			}
			argument.name = name
			var err error
			if query {
				argument.kind = bindQuery
				argument.query, err = planQuery(typ)
				used[name] = true
			} else {
				argument, err = handler.resolveProvider(name, typ, source, getters, constructor, nil)
			}
			if err != nil {
				return handler, fmt.Errorf("%s: argument %s: %w", decl, name, err)
			}
		}
		if argument.kind != bindGetter {
			argument.index = len(handler.bindings)
			handler.bindings = append(handler.bindings, argument)
		}
		handler.arguments = append(handler.arguments, argument)
	}
	return handler, nil
}

// sameBinding mirrors provider selection, with the argument name included only
// when the selected provider uses it in its path.
func sameBinding(a, b argumentPlan) bool {
	if a.getter.Func != b.getter.Func || !types.Identical(a.typ, b.typ) {
		return false
	}
	for _, segment := range a.getter.segments {
		if segment.literal == "{argname}" {
			return strcase.ToKebab(a.name) == strcase.ToKebab(b.name)
		}
	}
	return true
}

func (handler *handlerPlan) resolveProvider(name string, typ types.Type, source routingTypes, getters []getterPlan, constructor []handlerArgument, active []argumentPlan) (argumentPlan, error) {
	arg := argumentPlan{name: name, typ: typ}
	// Instantiating a generic input can turn it into a request-supplied type.
	switch {
	case types.Identical(typ, source.context):
		arg.kind = bindContext
	case types.Identical(typ, source.request):
		arg.kind = bindRequest
	default:
		if index := matchHandlerArgument(constructor, typ); index >= 0 {
			arg.kind = bindHandlerArgument
			arg.constructorIndex = index
		}
	}
	if arg.kind != bindGetter {
		arg.index = len(handler.bindings)
		handler.bindings = append(handler.bindings, arg)
		return arg, nil
	}
	if name == "" || name == "_" {
		return arg, fmt.Errorf("provider dependency (%s) must be named", typ)
	}
	g, err := chooseGetter(name, typ, getters)
	if err != nil {
		return arg, err
	}
	arg.getter = g
	for _, bound := range handler.bindings {
		if bound.kind == bindGetter && sameBinding(arg, bound) {
			return bound, nil
		}
	}
	for _, ancestor := range active {
		if sameBinding(arg, ancestor) {
			var chain []string
			for _, dependency := range append(active, arg) {
				chain = append(chain, dependency.getter.Func.FullName())
			}
			return arg, fmt.Errorf("provider dependency cycle: %s", strings.Join(chain, " -> "))
		}
	}
	if len(active) >= 256 {
		return arg, fmt.Errorf("provider dependency depth exceeded at %s (possibly expanding generic recursion)", g.Function)
	}
	sig := g.Func.Signature()
	if g.generic {
		instantiated, err := types.Instantiate(nil, sig, []types.Type{typ}, true)
		if err != nil {
			return arg, err
		}
		sig = instantiated.(*types.Signature)
	}
	arg.inputs = make(map[int]int)
	for i, kind := range g.inputs {
		if kind != bindGetter {
			continue
		}
		param := sig.Params().At(i)
		dependency, err := handler.resolveProvider(param.Name(), param.Type(), source, getters, constructor, append(active, arg))
		if err != nil {
			return arg, fmt.Errorf("%s: dependency %s: %w", g.Function, param.Name(), err)
		}
		arg.inputs[i] = dependency.index
	}
	if err := handler.addProviderPath(&arg); err != nil {
		return arg, err
	}
	arg.index = len(handler.bindings)
	handler.bindings = append(handler.bindings, arg)
	return arg, nil
}

type queryPlan struct {
	structType types.Type
	pointer    bool
	fields     []queryField
}

type queryField struct {
	field, key string
	typ        types.Type
	scalar     types.Type
	kind       types.BasicKind
	pointer    bool
	slice      bool
}

func planQuery(typ types.Type) (queryPlan, error) {
	plan := queryPlan{structType: typ}
	if pointer, ok := typ.Underlying().(*types.Pointer); ok {
		plan.structType, plan.pointer = pointer.Elem(), true
	}
	fields, ok := plan.structType.Underlying().(*types.Struct)
	if !ok {
		return plan, fmt.Errorf("QueryByName requires a struct or pointer to a struct, got %s", typ)
	}
	plan.fields = make([]queryField, 0, fields.NumFields())
	for i := 0; i < fields.NumFields(); i++ {
		field := fields.Field(i)
		if field.Embedded() {
			continue
		}
		if !field.Exported() {
			return plan, fmt.Errorf("query field %s is not exported", field.Name())
		}
		query := queryField{field: field.Name(), typ: field.Type(), scalar: field.Type()}
		query.key = reflect.StructTag(fields.Tag(i)).Get("getter")
		if query.key == "" {
			query.key = strcase.ToKebab(query.field)
		}
		switch wrapped := query.typ.Underlying().(type) {
		case *types.Pointer:
			query.pointer, query.scalar = true, wrapped.Elem()
		case *types.Slice:
			query.slice, query.scalar = true, wrapped.Elem()
		}
		basic, ok := query.scalar.Underlying().(*types.Basic)
		if !ok || (basic.Kind() != types.String && basic.Kind() != types.Int && basic.Kind() != types.Bool) {
			return plan, fmt.Errorf("query field %s: unsupported type %s (expected string, int, bool, pointer or slice)", query.field, query.typ)
		}
		query.kind = basic.Kind()
		plan.fields = append(plan.fields, query)
	}
	return plan, nil
}
