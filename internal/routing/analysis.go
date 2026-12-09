package routing

import (
	"slices"

	"github.com/generikvault/route/internal/generator"
)

func (plan routingPlan) analysis() generator.Analysis {
	result := generator.Analysis{
		Plan:        plan,
		Routes:      make([]generator.Route, 0, len(plan.handlers)),
		ServeResult: plan.serveResult,
	}
	for _, handler := range plan.handlers {
		route := generator.Route{
			Function: handler.Function, Method: handler.method,
			Path: handler.path, Remainder: handler.remainder,
			Result:     handler.result,
			PathParams: handler.pathParams,
		}
		for _, argument := range handler.arguments {
			for _, field := range argument.query.fields {
				route.Query = append(route.Query, generator.QueryParameter{
					Name: field.key, Kind: field.kind, Pointer: field.pointer, Slice: field.slice,
				})
			}
		}
		for _, binding := range handler.bindings {
			if binding.kind == bindGetter && slices.Contains(binding.getter.inputs, bindRequest) {
				route.Providers = append(route.Providers, generator.ProviderBinding{
					Function: binding.getter.Function, Type: binding.typ,
				})
			}
		}
		result.Routes = append(result.Routes, route)
	}
	return result
}
