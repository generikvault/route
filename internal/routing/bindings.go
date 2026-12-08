package routing

import (
	"fmt"
	"go/types"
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
	problem  string
}

type bindingPlan struct {
	getters     []getterPlan
	serveResult project.Function
}

func planBindings(declarations []project.Function, source routingTypes) (bindingPlan, error) {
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
		if decl.Func.Name() == "HandlerArgument" && decl.Func.Pkg().Path() == routePackage {
			continue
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
			getter := classifyGetter(decl, source)
			getter.fallback = decl.Func.Pkg().Path() == routePackage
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

func classifyGetter(decl project.Function, source routingTypes) getterPlan {
	g := getterPlan{Function: decl, name: decl.Func.Name()}
	if base, found := strings.CutSuffix(g.name, "ByName"); found && base != "" {
		g.name, g.byName = base, true
	}
	g.name = strcase.ToKebab(g.name)
	sig := decl.Func.Signature()
	g.inputs = make([]bindingKind, 0, sig.Params().Len())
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
		names := make([]string, 0, len(best))
		for _, g := range best {
			names = append(names, g.Function.String())
		}
		return getterPlan{}, fmt.Errorf("ambiguous getters for %s %s: %s", name, typ, strings.Join(names, "; "))
	}
}
