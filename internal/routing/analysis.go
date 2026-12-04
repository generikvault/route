package routing

import (
	"slices"

	"github.com/generikvault/route/internal/generator"
)

func (plan routingPlan) analysis() generator.Analysis {
	result := generator.Analysis{
		Routes:      make([]generator.Route, 0, len(plan.handlers)),
		ServeResult: plan.serveSource,
	}
	for _, handler := range plan.handlers {
		queryCount := 0
		for _, argument := range handler.arguments {
			queryCount += len(argument.query.fields)
		}
		route := generator.Route{
			Function: handler.Function, Method: handler.method,
			Path: slices.Clone(handler.path), Remainder: handler.remainder,
			Result:     handler.result,
			PathParams: make([]generator.PathParameter, 0, len(handler.pathParams)),
			Query:      make([]generator.QueryParameter, 0, queryCount),
		}
		for _, param := range handler.pathParams {
			route.PathParams = append(route.PathParams, generator.PathParameter{Name: param.name, Type: param.typ})
		}
		for _, argument := range handler.arguments {
			for _, field := range argument.query.fields {
				route.Query = append(route.Query, generator.QueryParameter{
					Name: field.key, Kind: field.kind, Pointer: field.pointer, Slice: field.slice,
				})
			}
		}
		result.Routes = append(result.Routes, route)
	}
	return result
}
