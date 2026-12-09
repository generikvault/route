package routing

import (
	"fmt"
	"go/types"
	"reflect"
	"slices"
	"strings"

	"github.com/ettle/strcase"
	"github.com/generikvault/route/internal/project"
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
}

type bindingPlan struct {
	getters     []getterPlan
	serveResult project.Function
}

func planBindings(declarations []project.Function, source routingTypes, handlerArguments []reflect.Type) (bindingPlan, error) {
	getters := make([]getterPlan, 0, len(declarations))
	var serveResult project.Function
	runResult := types.NewSignatureType(nil, nil, nil, nil, types.NewTuple(
		types.NewVar(0, nil, "", anyType),
		types.NewVar(0, nil, "", errorType),
	), false)
	for _, decl := range declarations {
		if !decl.Func.Exported() || decl.Func.Signature().Recv() != nil {
			continue
		}
		fallback := decl.Func.Pkg().Path() == routePackage
		if fallback {
			switch decl.Func.Name() {
			case "Bindings", "Handlers", "QueryByName", "HandlerArgument", "Generate":
				continue
			}
		}
		switch decl.Func.Name() {
		case "ServeResult":
			if serveResult.Func != nil {
				return bindingPlan{}, fmt.Errorf("duplicate ServeResult bindings: %s and %s", serveResult, decl)
			}
			if !matchesSignature(decl.Func.Signature(), []types.Type{source.writer, source.request, runResult}, nil) {
				return bindingPlan{}, fmt.Errorf("%s: expected func(http.ResponseWriter, *http.Request, func() (any, error))", decl)
			}
			serveResult = decl
		default:
			getter, err := classifyGetter(decl, source)
			if err != nil {
				return bindingPlan{}, fmt.Errorf("%s: %w", decl, err)
			}
			if getter.value == nil {
				continue
			}
			if !getter.generic {
				for _, typ := range handlerArguments {
					if matchesRuntimeType(getter.value, typ) {
						return bindingPlan{}, fmt.Errorf("%s: concrete provider conflicts with HandlerArgument for type %s", decl, typ)
					}
				}
			}
			getter.fallback = fallback
			getters = append(getters, getter)
		}
	}
	return bindingPlan{getters: getters, serveResult: serveResult}, nil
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

func classifyGetter(decl project.Function, source routingTypes) (getterPlan, error) {
	g := getterPlan{Function: decl, name: decl.Func.Name()}
	if base, found := strings.CutSuffix(g.name, "ByName"); found && base != "" {
		g.name, g.byName = base, true
	}
	g.name = strcase.ToKebab(g.name)
	sig := decl.Func.Signature()
	g.inputs = make([]bindingKind, 0, sig.Params().Len())
	segments, err := providerPath(decl.Doc, sig.Params())
	if err != nil {
		return getterPlan{}, err
	}
	g.segments = segments
	g.generic = sig.TypeParams().Len() != 0
	if sig.Variadic() {
		return getterPlan{}, fmt.Errorf("variadic getters are unsupported")
	}
	results := sig.Results()
	if results.Len() > 0 && !types.Identical(results.At(0).Type(), errorType) {
		g.value = results.At(0).Type()
		g.hasError = results.Len() == 2 && types.Identical(results.At(1).Type(), errorType)
		if results.Len() != 1 && !g.hasError {
			return getterPlan{}, fmt.Errorf("expected a single value with an optional error result")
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
				return getterPlan{}, fmt.Errorf("expected a final func(T) error callback and a single error result")
			}
			g.value = callback.Params().At(0).Type()
			g.callback = true
			g.inputs = append(g.inputs, bindCallback)
		}
	}
	if g.generic && (sig.TypeParams().Len() != 1 || g.value == nil || !types.Identical(g.value, sig.TypeParams().At(0))) {
		return getterPlan{}, fmt.Errorf("generic getter must deliver its single type parameter directly")
	}
	return g, nil
}

func chooseGetter(name string, typ types.Type, getters []getterPlan) (getterPlan, error) {
	var best []getterPlan
	priority := 0
	var rejected []string
	normalized := strcase.ToKebab(name)
	for _, g := range getters {
		if g.byName && g.name != normalized {
			continue
		}
		if !g.generic && !types.Identical(g.value, typ) {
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
		names := make([]string, 0, len(best))
		for _, g := range best {
			names = append(names, g.Function.String())
		}
		return getterPlan{}, fmt.Errorf("ambiguous getters for %s %s: %s", name, typ, strings.Join(names, "; "))
	}
}
