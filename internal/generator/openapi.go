package generator

import "github.com/generikvault/route/internal/openapi"

func (plan routingPlan) openAPIHandlers() []openapi.Handler {
	handlers := make([]openapi.Handler, 0, len(plan.handlers))
	for _, handler := range plan.handlers {
		documented := openapi.Handler{
			Function: handler.Function, Method: handler.method, Path: handler.path,
			Remainder: handler.remainder, Result: handler.result,
		}
		for _, param := range handler.pathParams {
			documented.PathParams = append(documented.PathParams, openapi.PathParameter{Name: param.name, Type: param.typ})
		}
		for _, argument := range handler.arguments {
			for _, field := range argument.query.fields {
				documented.Query = append(documented.Query, openapi.QueryParameter{
					Name: field.key, Kind: field.kind, Pointer: field.pointer, Slice: field.slice,
				})
			}
		}
		handlers = append(handlers, documented)
	}
	return handlers
}
