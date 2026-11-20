package route

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ettle/strcase"
	"golang.org/x/tools/go/packages"
)

type declaration struct {
	fn  *types.Func
	pos token.Position
	doc string
}

func (d declaration) String() string {
	return fmt.Sprintf("%s at %s", d.fn.FullName(), d.pos)
}

type bindingKind uint8

const (
	bindGetter bindingKind = iota
	bindContext
	bindRequest
	bindPathValue
	bindRemainder
	bindQuery
	bindCallback
)

type pathKind uint8

const (
	noPath pathKind = iota
	fixedPath
	namedFixedPath
	variablePath
)

type getterPlan struct {
	declaration
	name     string
	byName   bool
	path     pathKind
	segments []providerSegment
	value    types.Type
	inputs   []bindingKind
	callback bool
	hasError bool
	generic  bool
	problem  string
}

type argumentPlan struct {
	kind      bindingKind
	name      string
	typ       types.Type
	getter    getterPlan
	variables map[int]int
	query     queryPlan
}

type handlerPlan struct {
	declaration
	method     string
	path       []string
	pathParams []pathParameter
	remainder  bool
	receiver   bool
	arguments  []argumentPlan
	result     types.Type
	hasError   bool
}

type routingPlan struct {
	handlers   []handlerPlan
	encoder    *types.Func
	handleErr  *types.Func
	middleware []*types.Func
}

var (
	errorType  = types.Universe.Lookup("error").Type()
	anyType    = types.Universe.Lookup("any").Type()
	stringType = types.Typ[types.String]
)

func planRoutes(source routingSources, cfg generationConfig) (routingPlan, error) {
	var plan routingPlan
	var getters []getterPlan
	var encoder, handleErr declaration
	for _, pkg := range source.getters {
		for _, decl := range exportedFunctions(pkg, false) {
			switch decl.fn.Name() {
			case "ResponseEncoder":
				if encoder.fn != nil {
					return plan, fmt.Errorf("duplicate response encoders: %s and %s", encoder, decl)
				}
				if !matchesSignature(decl.fn.Type().(*types.Signature), []types.Type{source.context, source.writer, source.request, anyType}, []types.Type{errorType}) {
					return plan, fmt.Errorf("%s: expected func(context.Context, http.ResponseWriter, *http.Request, any) error", decl)
				}
				encoder = decl
			case "HandleError":
				if handleErr.fn != nil {
					return plan, fmt.Errorf("duplicate error handlers: %s and %s", handleErr, decl)
				}
				if !matchesSignature(decl.fn.Type().(*types.Signature), []types.Type{source.context, source.writer, errorType}, nil) {
					return plan, fmt.Errorf("%s: expected func(context.Context, http.ResponseWriter, error)", decl)
				}
				handleErr = decl
			default:
				getters = append(getters, classifyGetter(decl, source))
			}
		}
	}
	plan.encoder, plan.handleErr = encoder.fn, handleErr.fn
	paths := make(map[string]declaration)
	used := make(map[string]bool)
	for _, pkg := range source.handlers {
		for _, decl := range exportedFunctions(pkg, cfg.receivers) {
			method := httpMethod(decl.fn.Name())
			if method == "" {
				continue
			}
			handler, err := planHandler(decl, method, source, getters, cfg, used)
			if err != nil {
				return plan, err
			}
			if handler.result != nil && plan.encoder == nil {
				return plan, fmt.Errorf("%s: value-returning handler requires a ResponseEncoder in a binding package", decl)
			}
			key := fmt.Sprintf("%s %q %t", method, handler.path, handler.remainder)
			if existing, ok := paths[key]; ok {
				segments := slices.Clone(handler.path)
				for i, segment := range segments {
					if segment == "" {
						segments[i] = "<value>"
					}
				}
				if handler.remainder {
					segments = append(segments, "**")
				}
				return plan, fmt.Errorf("duplicate %s /%s: %s and %s", method, strings.Join(segments, "/"), existing, decl)
			}
			paths[key] = decl
			plan.handlers = append(plan.handlers, handler)
		}
	}
	if len(plan.handlers) == 0 {
		return plan, fmt.Errorf("no exported HTTP-prefixed handlers found in %q", cfg.handlers)
	}
	var unused []string
	for name := range cfg.bindings {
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

func exportedFunctions(pkg *packages.Package, receivers bool) []declaration {
	docs := make(map[*types.Func]string)
	for _, file := range pkg.Syntax {
		for _, node := range file.Decls {
			if decl, ok := node.(*ast.FuncDecl); ok && decl.Doc != nil {
				if fn, ok := pkg.TypesInfo.Defs[decl.Name].(*types.Func); ok {
					docs[fn] = decl.Doc.Text()
				}
			}
		}
	}
	var functions []declaration
	add := func(fn *types.Func) {
		if fn.Exported() {
			functions = append(functions, declaration{fn: fn, pos: pkg.Fset.Position(fn.Pos()), doc: docs[fn]})
		}
	}
	for _, name := range pkg.Types.Scope().Names() {
		switch obj := pkg.Types.Scope().Lookup(name).(type) {
		case *types.Func:
			add(obj)
		case *types.TypeName:
			if receivers && !obj.IsAlias() {
				named := obj.Type().(*types.Named)
				for i := 0; i < named.NumMethods(); i++ {
					add(named.Method(i))
				}
			}
		}
	}
	slices.SortFunc(functions, func(a, b declaration) int { return strings.Compare(a.fn.FullName(), b.fn.FullName()) })
	return functions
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

func classifyGetter(decl declaration, source routingSources) getterPlan {
	g := getterPlan{declaration: decl, name: decl.fn.Name()}
	base, suffix := getterSuffix(g.name)
	g.name = strcase.ToKebab(base)
	switch suffix {
	case "ByName":
		g.byName = true
	case "NamedPath":
		g.path = namedFixedPath
	case "Path":
		g.path = fixedPath
	}
	if _, nested := getterSuffix(base); nested != "" {
		g.problem = "combined getter suffixes are unsupported"
	}
	sig := decl.fn.Type().(*types.Signature)
	segments, pathErr := providerPath(decl.doc, sig.Params())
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
		switch {
		case types.Identical(param.Type(), source.context):
			g.inputs = append(g.inputs, bindContext)
		case types.Identical(param.Type(), source.request):
			g.inputs = append(g.inputs, bindRequest)
		case slices.ContainsFunc(segments, func(segment providerSegment) bool { return segment.input == i }):
			g.inputs = append(g.inputs, bindPathValue)
		case segments == nil && param.Name() == "namedPath" && types.Identical(param.Type(), stringType):
			if g.path == fixedPath || g.path == variablePath {
				g.problem = "namedPath conflicts with a fixed Path suffix or another namedPath input"
			}
			g.path = variablePath
			g.inputs = append(g.inputs, bindPathValue)
		default:
			callback, ok := param.Type().Underlying().(*types.Signature)
			if i != sig.Params().Len()-1 || !ok || callback.Params().Len() != 1 {
				g.problem = fmt.Sprintf("unsupported getter input %s %s", param.Name(), param.Type())
				continue
			}
			if g.value != nil || !matchesSignature(callback, []types.Type{callback.Params().At(0).Type()}, []types.Type{errorType}) ||
				results.Len() != 1 || !types.Identical(results.At(0).Type(), errorType) {
				g.problem = "expected a final func(T) error callback and a single error result"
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

func getterSuffix(name string) (base, suffix string) {
	for _, suffix := range []string{"NamedPath", "ByName", "Path"} {
		if base, found := strings.CutSuffix(name, suffix); found && base != "" {
			return base, suffix
		}
	}
	return name, ""
}

func chooseGetter(name string, typ types.Type, getters []getterPlan) (getterPlan, error) {
	var best []getterPlan
	priority := 0
	var rejected []string
	normalized := strcase.ToKebab(name)
	for _, g := range getters {
		if g.value == nil || (g.byName && g.name != normalized) {
			continue
		}
		if !g.generic && !types.Identical(g.value, typ) {
			continue
		}
		if g.problem != "" {
			rejected = append(rejected, fmt.Sprintf("%s: %s", g.declaration, g.problem))
			continue
		}
		level := 1
		if g.generic {
			if g.byName {
				level = 2
			}
			if _, err := types.Instantiate(nil, g.fn.Type(), []types.Type{typ}, true); err != nil {
				rejected = append(rejected, fmt.Sprintf("%s: %v", g.declaration, err))
				continue
			}
		} else if g.byName {
			level = 3
		}
		if level > priority {
			best, priority = best[:0], level
		}
		if level == priority {
			best = append(best, g)
		}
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
			names = append(names, g.declaration.String())
		}
		return getterPlan{}, fmt.Errorf("ambiguous getters for %s %s: %s", name, typ, strings.Join(names, "; "))
	}
}

func planHandler(decl declaration, method string, source routingSources, getters []getterPlan, cfg generationConfig, used map[string]bool) (handlerPlan, error) {
	handler := handlerPlan{declaration: decl, method: method}
	sig := decl.fn.Type().(*types.Signature)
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
			kind, configured := cfg.bindings[name]
			if handler.receiver && i == 0 {
				configured = false
				if name == "" || name == "_" {
					name = "receiver"
				}
			}
			if name == "" || name == "_" {
				return handler, fmt.Errorf("%s: argument %d (%s) must be named", decl, i+1, typ)
			}
			argument.name = name
			var err error
			switch {
			case configured && kind == bindRemainder:
				if !types.Identical(typ, types.NewSlice(stringType)) {
					return handler, fmt.Errorf("%s: RemainingPathByName(%q) requires []string, got %s", decl, name, typ)
				}
				if handler.remainder {
					return handler, fmt.Errorf("%s: multiple remaining-path arguments", decl)
				}
				used[name], handler.remainder, argument.kind = true, true, kind
			case configured && kind == bindQuery:
				argument.kind = kind
				argument.query, err = planQuery(typ)
				used[name] = true
			default:
				argument.getter, err = chooseGetter(name, typ, getters)
				if err == nil {
					err = handler.addProviderPath(&argument)
				}
			}
			if err != nil {
				return handler, fmt.Errorf("%s: argument %s: %w", decl, name, err)
			}
		}
		handler.arguments = append(handler.arguments, argument)
	}
	return handler, nil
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
