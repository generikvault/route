package generator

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
)

type getterPlan struct {
	project.Function
	name     string
	byName   bool
	segments []providerSegment
	value    types.Type
	inputs   []bindingKind
	callback bool
	hasError bool
	generic  bool
	fallback bool
	problem  string
}

type argumentPlan struct {
	index     int
	kind      bindingKind
	name      string
	typ       types.Type
	getter    getterPlan
	variables map[int]int
	inputs    map[int]int
	query     queryPlan
}

type handlerPlan struct {
	project.Function
	method     string
	path       []string
	pathParams []pathParameter
	remainder  string
	receiver   bool
	arguments  []argumentPlan
	bindings   []argumentPlan
	result     types.Type
	hasError   bool
}

type routingPlan struct {
	handlers    []handlerPlan
	serveResult *types.Func
	serveSource project.Function
}

var (
	errorType  = types.Universe.Lookup("error").Type()
	anyType    = types.Universe.Lookup("any").Type()
	stringType = types.Typ[types.String]
)

func planRoutes(p *project.Project, cfg Config) (routingPlan, error) {
	contextScope := p.Package("context").Scope()
	httpScope := p.Package("net/http").Scope()
	source := routingTypes{
		context: contextScope.Lookup("Context").Type(),
		request: types.NewPointer(httpScope.Lookup("Request").Type()),
		writer:  httpScope.Lookup("ResponseWriter").Type(),
	}
	var plan routingPlan
	var getters []getterPlan
	var serveResult project.Function
	runResult := types.NewSignatureType(nil, nil, nil, nil, types.NewTuple(
		types.NewVar(0, nil, "", anyType),
		types.NewVar(0, nil, "", errorType),
	), false)
	for decl := range p.Functions(project.InPackages(cfg.Bindings...), project.Exported, project.WithoutReceiver) {
		switch decl.Func.Name() {
		case "ServeResult":
			if serveResult.Func != nil {
				return plan, fmt.Errorf("duplicate ServeResult bindings: %s and %s", serveResult, decl)
			}
			if !matchesSignature(decl.Func.Signature(), []types.Type{source.writer, source.request, runResult}, nil) {
				return plan, fmt.Errorf("%s: expected func(http.ResponseWriter, *http.Request, func() (any, error))", decl)
			}
			serveResult = decl
		default:
			getter := classifyGetter(decl, source)
			getter.fallback = decl.Func.Pkg().Path() == routePackage
			getters = append(getters, getter)
		}
	}
	plan.serveResult = serveResult.Func
	plan.serveSource = serveResult
	paths := make(map[string]project.Function)
	used := make(map[string]bool)
	for decl := range p.Functions(project.InPackages(cfg.Handlers...), project.Exported) {
		method := httpMethod(decl.Func.Name())
		if method == "" {
			continue
		}
		handler, err := planHandler(decl, method, source, getters, cfg, used)
		if err != nil {
			return plan, err
		}
		if err := handler.checkProviderPrefixes(cfg.ProviderPrefixes); err != nil {
			return plan, fmt.Errorf("%s: %w", decl, err)
		}
		if handler.result != nil && plan.serveResult == nil {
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
		return plan, fmt.Errorf("no exported HTTP-prefixed handlers found in %q", cfg.Handlers)
	}
	var unused []string
	for name := range cfg.QueryNames {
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

func matchesSignature(sig *types.Signature, inputs, outputs []types.Type) bool {
	if sig.Variadic() || sig.TypeParams().Len() != 0 ||
		sig.Params().Len() != len(inputs) || sig.Results().Len() != len(outputs) {
		return false
	}
	for i, typ := range inputs {
		if !types.Identical(sig.Params().At(i).Type(), typ) {
			return false
		}
	}
	for i, typ := range outputs {
		if !types.Identical(sig.Results().At(i).Type(), typ) {
			return false
		}
	}
	return true
}

func classifyGetter(decl project.Function, source routingTypes) getterPlan {
	g := getterPlan{Function: decl, name: decl.Func.Name()}
	if base, found := strings.CutSuffix(g.name, "ByName"); found && base != "" {
		g.name, g.byName = base, true
	}
	g.name = strcase.ToKebab(g.name)
	sig := decl.Func.Signature()
	segments, pathErr := providerPath(decl.Doc, sig.Params())
	g.segments = segments
	g.generic = sig.TypeParams().Len() != 0
	if sig.Variadic() {
		g.problem = "variadic getters are unsupported"
	}
	results := sig.Results()
	if results.Len() > 0 && !types.Identical(results.At(0).Type(), errorType) {
		g.value = results.At(0).Type()
		g.hasError = results.Len() == 2 && types.Identical(results.At(1).Type(), errorType)
		if results.Len() != 1 && !g.hasError {
			g.problem = "expected a single value with an optional error result"
		}
	}
	for i := 0; i < sig.Params().Len(); i++ {
		param := sig.Params().At(i)
		segment := slices.IndexFunc(segments, func(segment providerSegment) bool { return segment.input == i })
		switch {
		case types.Identical(param.Type(), source.context):
			g.inputs = append(g.inputs, bindContext)
		case types.Identical(param.Type(), source.request):
			g.inputs = append(g.inputs, bindRequest)
		case segment >= 0 && segments[segment].remainder:
			g.inputs = append(g.inputs, bindRemainingPath)
		case segment >= 0:
			g.inputs = append(g.inputs, bindPathValue)
		default:
			callback, ok := param.Type().Underlying().(*types.Signature)
			if i != sig.Params().Len()-1 || !ok || g.value != nil || results.Len() != 1 || !types.Identical(results.At(0).Type(), errorType) {
				g.inputs = append(g.inputs, bindGetter)
				continue
			}
			if callback.Params().Len() != 1 || !matchesSignature(callback, []types.Type{callback.Params().At(0).Type()}, []types.Type{errorType}) {
				g.problem = "expected a final func(T) error callback and a single error result"
				continue
			}
			g.value = callback.Params().At(0).Type()
			g.callback = true
			g.inputs = append(g.inputs, bindCallback)
		}
	}
	if g.generic && (sig.TypeParams().Len() != 1 || g.value == nil || !types.Identical(g.value, sig.TypeParams().At(0))) {
		g.problem = "generic getter must deliver its single type parameter directly"
	}
	if pathErr != nil {
		g.problem = pathErr.Error()
	}
	return g
}

func chooseGetter(name string, typ types.Type, getters []getterPlan) (getterPlan, error) {
	var best []getterPlan
	priority := 0
	var rejected []string
	invalidCustom := false
	normalized := strcase.ToKebab(name)
	for _, g := range getters {
		if g.value == nil || (g.byName && g.name != normalized) {
			continue
		}
		if !g.generic && !types.Identical(g.value, typ) {
			continue
		}
		if g.problem != "" {
			rejected = append(rejected, fmt.Sprintf("%s: %s", g.Function, g.problem))
			invalidCustom = invalidCustom || !g.fallback
			continue
		}
		level := 1
		if g.generic {
			if g.byName {
				level = 2
			}
			if _, err := types.Instantiate(nil, g.Func.Type(), []types.Type{typ}, true); err != nil {
				rejected = append(rejected, fmt.Sprintf("%s: %v", g.Function, err))
				continue
			}
		} else if g.byName {
			level = 3
		}
		if !g.fallback {
			level += 3
		}
		if level > priority {
			best, priority = best[:0], level
		}
		if level == priority {
			best = append(best, g)
		}
	}
	if len(best) != 0 && best[0].fallback && invalidCustom {
		best = nil
	}
	switch len(best) {
	case 0:
		details := ""
		if len(rejected) != 0 {
			details = ": " + strings.Join(rejected, "; ")
		}
		return getterPlan{}, fmt.Errorf("no compatible getter for %s %s%s", name, typ, details)
	case 1:
		return best[0], nil
	default:
		var names []string
		for _, g := range best {
			names = append(names, g.Function.String())
		}
		return getterPlan{}, fmt.Errorf("ambiguous getters for %s %s: %s", name, typ, strings.Join(names, "; "))
	}
}

func planHandler(decl project.Function, method string, source routingTypes, getters []getterPlan, cfg Config, used map[string]bool) (handlerPlan, error) {
	handler := handlerPlan{Function: decl, method: method}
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
	var params []*types.Var
	if recv := sig.Recv(); recv != nil {
		handler.receiver = true
		params = append(params, recv)
	}
	for i := 0; i < sig.Params().Len(); i++ {
		params = append(params, sig.Params().At(i))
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
			query := cfg.QueryNames[name]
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
				argument, err = handler.resolveProvider(name, typ, source, getters, nil)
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

func (handler *handlerPlan) resolveProvider(name string, typ types.Type, source routingTypes, getters []getterPlan, active []argumentPlan) (argumentPlan, error) {
	arg := argumentPlan{name: name, typ: typ}
	// Instantiating a generic input can turn it into a request-supplied type.
	switch {
	case types.Identical(typ, source.context):
		arg.kind = bindContext
	case types.Identical(typ, source.request):
		arg.kind = bindRequest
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
		dependency, err := handler.resolveProvider(param.Name(), param.Type(), source, getters, append(active, arg))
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
